import { addEdge, applyEdgeChanges, applyNodeChanges } from '@xyflow/react';
import type { Connection, Edge, EdgeChange, Node, NodeChange } from '@xyflow/react';
import { useEffect } from 'react';
import { toast } from 'sonner';
import { create } from 'zustand';
import { NODE_FEEDS, defaultData, newSlot, newTemplate } from '@/features/configs/model.ts';
import type { ConfigData, ConfigNodeKind, ConfigSet, ConfigsRender, FileNode, LinkData, RulesOptions, Slot, Template } from '@/features/configs/model.ts';
import { compileConfigs, loadConfigs, saveConfigs, watchConfigsFile, writeConfigs } from './api.ts';

export type CanvasNode = Node<Record<string, unknown>, ConfigNodeKind>;

type Status = 'loading' | 'offline' | 'invalid' | 'ready';

interface ConfigsState {
  status: Status;
  path: string;
  error: string;
  revision: string;
  conflict: boolean;
  dir: string;
  rules?: RulesOptions | undefined;
  snap: boolean;
  templates: Template[];
  nodes: CanvasNode[];
  edges: Edge[];
  /** The file as last saved, to tell whether there is anything to save. */
  saved: string;
  saving: boolean;
  saveError: string;
  preview: ConfigsRender | null;
  previewError: string;
  previewBusy: boolean;
  /** The template whose editor is open ("" when none): opened by double-clicking a config. */
  editingTemplate: string;
  /** Bumped when a whole file is loaded, so the canvas can frame it. */
  loadId: number;

  load: () => Promise<void>;
  save: (force?: boolean) => Promise<boolean>;
  refresh: (refresh?: boolean) => Promise<void>;
  write: () => Promise<void>;

  setDir: (dir: string) => void;
  setSnap: (snap: boolean) => void;
  importSet: (set: ConfigSet) => void;
  adoptHistory: (set: ConfigSet) => void;
  clear: () => void;
  onNodesChange: (changes: NodeChange<CanvasNode>[]) => void;
  onEdgesChange: (changes: EdgeChange[]) => void;
  onConnect: (connection: Connection) => void;
  isValidConnection: (connection: Connection | Edge) => boolean;
  addNode: (kind: ConfigNodeKind, position: { x: number; y: number }) => void;
  updateData: (id: string, patch: Record<string, unknown>) => void;
  removeNode: (id: string) => void;
  removeEdge: (id: string) => void;
  disconnectNode: (id: string) => void;
  duplicateNode: (id: string) => void;
  selectAll: () => void;
  selectOnly: (id: string) => void;
  selectKind: (kind: ConfigNodeKind) => void;
  deleteSelected: () => void;
  clearSelection: () => void;

  editTemplate: (name: string) => void;
  /** Gives a config a new template of its own and opens it. */
  newTemplateFor: (nodeId: string) => void;
  updateTemplate: (name: string, patch: Partial<Template>) => void;
  removeTemplate: (name: string) => void;
  addSlot: (template: string) => void;
  updateSlot: (template: string, slot: string, patch: Partial<Slot>) => void;
  removeSlot: (template: string, slot: string) => void;
}

const fromFile = (set: ConfigSet): { nodes: CanvasNode[]; edges: Edge[] } => ({
  nodes: set.nodes.map(n => ({ id: n.id, type: n.type, position: n.position, data: { ...n.data } })),
  edges: set.edges.map(e => ({ ...e })),
});

/** What goes to disk: no selection, sizes or other canvas state. */
export const toFile = (s: Pick<ConfigsState, 'dir' | 'rules' | 'templates' | 'nodes' | 'edges'>): ConfigSet => ({
  version: 1,
  dir: s.dir,
  ...(s.rules ? { rules: s.rules } : {}),
  templates: s.templates,
  nodes: s.nodes.map(n => ({ id: n.id, type: n.type, position: { x: n.position.x, y: n.position.y }, data: n.data as unknown as FileNode['data'] })),
  edges: s.edges.map(e => ({ id: e.id, source: e.source, sourceHandle: e.sourceHandle ?? 'out', target: e.target, targetHandle: e.targetHandle ?? '' })),
});

const snapshot = (s: Pick<ConfigsState, 'dir' | 'rules' | 'templates' | 'nodes' | 'edges'>) => JSON.stringify(toFile(s));

export const isDirty = (s: ConfigsState) => s.status === 'ready' && snapshot(s) !== s.saved;

/** What the rendered files depend on: not where the nodes are on the canvas. */
const renderKey = (s: Pick<ConfigsState, 'dir' | 'rules' | 'templates' | 'nodes' | 'edges'>) => JSON.stringify(toFile({ ...s, nodes: s.nodes.map(n => ({ ...n, position: { x: 0, y: 0 } })) }));

let nextId = 0;
const newId = (kind: string) => `${kind}-${Date.now().toString(36)}${(nextId++).toString(36)}`;

/** What a wire into a config node's slot has to be: the slot's kind (and, for a link, its format). */
function acceptable(state: ConfigsState, c: { source: string; target: string; targetHandle?: string | null }, ignoreEdgeId?: string): boolean {
  const source = state.nodes.find(n => n.id === c.source);
  const target = state.nodes.find(n => n.id === c.target);
  if (!source || !target || target.type !== 'config' || !c.targetHandle) return false;
  const template = state.templates.find(t => t.name === (target.data as unknown as ConfigData).template);
  const slot = template?.slots.find(s => s.name === c.targetHandle);
  if (!slot || NODE_FEEDS[source.type!] !== slot.kind) return false;
  if (slot.kind === 'link' && (source.data as unknown as LinkData).format !== slot.format) return false;
  // One wire per slot.
  return !state.edges.some(e => e.id !== ignoreEdgeId && e.target === c.target && e.targetHandle === c.targetHandle);
}

let allowEmptySave = false;
let inflightSave: Promise<boolean> | null = null;
let onConfigsReset: (() => void) | null = null;

/** Registers a reset callback called whenever configs.json is loaded fresh from disk (avoids a circular import with history.ts). */
export function setConfigsHistoryReset(fn: (() => void) | null): void {
  onConfigsReset = fn;
}

export const useConfigsStore = create<ConfigsState>((set, get) => {
  /** Applies a template change and keeps the wires into its slots in step: renamed slots keep their wires, removed ones lose them. */
  const withTemplates = (change: (templates: Template[]) => Template[], renames: Record<string, Record<string, string | null>> = {}) => {
    set((s) => {
      const templates = change(s.templates);
      const edges: Edge[] = [];
      for (const e of s.edges) {
        const target = s.nodes.find(n => n.id === e.target);
        const rename = target?.type === 'config' ? renames[(target.data as unknown as ConfigData).template]?.[e.targetHandle ?? ''] : undefined;
        if (rename === null) continue;
        edges.push(rename ? { ...e, targetHandle: rename } : e);
      }
      return { templates, edges };
    });
  };

  return {
    status: 'loading',
    path: '',
    error: '',
    revision: 'missing',
    conflict: false,
    dir: '',
    rules: undefined,
    snap: false,
    templates: [],
    nodes: [],
    edges: [],
    saved: snapshot({ dir: '', rules: undefined, templates: [], nodes: [], edges: [] }),
    saving: false,
    saveError: '',
    preview: null,
    previewError: '',
    previewBusy: false,
    editingTemplate: '',
    loadId: 0,

    load: async () => {
      const result = await loadConfigs();
      if (result.kind === 'unavailable') return set({ status: 'offline' });
      if (result.kind === 'invalid') return set({ status: 'invalid', path: result.path, revision: result.revision, error: result.error });
      allowEmptySave = false;
      const state = { dir: result.set.dir, rules: result.set.rules, templates: result.set.templates, ...fromFile(result.set) };
      set(s => ({ ...state, status: 'ready', path: result.path, revision: result.revision, error: '', conflict: false, saveError: '', saved: snapshot(state), loadId: s.loadId + 1 }));
      onConfigsReset?.();
    },

    save: async (force = false) => {
      while (inflightSave) {
        const prev = await inflightSave;
        if (!force && !prev) return false;
      }
      const state = get();
      if (state.status !== 'ready') return false;
      if (!force && state.conflict) return false;
      const text = snapshot(state);
      if (!force && text === state.saved) return true;
      const run = (async () => {
        set({ saving: true });
        try {
          // `force` is "overwrite what is on disk": take its current revision first.
          let base = get().revision;
          if (force) {
            const current = await loadConfigs();
            if (current.kind !== 'unavailable') base = current.revision;
          }
          const allowEmpty = force || allowEmptySave;
          const result = await saveConfigs(JSON.parse(text) as ConfigSet, base, allowEmpty);
          if (result.kind === 'saved') {
            allowEmptySave = false;
            set({ revision: result.revision, saved: text, conflict: false, saveError: '' });
            return true;
          }
          if (result.kind === 'conflict') set({ conflict: true });
          else set({ saveError: result.error });
          return false;
        } finally {
          inflightSave = null;
          set({ saving: false });
        }
      })();
      inflightSave = run;
      return run;
    },

    refresh: async (refresh = false) => {
      const state = get();
      if (state.status !== 'ready') return;
      set({ previewBusy: true });
      try {
        const preview = await compileConfigs(toFile(state), refresh);
        // Only the newest answer counts: the canvas may have changed while this was running.
        if (renderKey(get()) === renderKey(state)) set({ preview, previewError: '' });
      } catch (error) {
        set({ previewError: error instanceof Error ? error.message : String(error) });
      }
      set({ previewBusy: false });
    },

    write: async () => {
      // What gets written is what is on screen; keep the file in step so the command line renders the same thing.
      if (snapshot(get()) !== get().saved && !(await get().save())) return;
      try {
        const { written } = await writeConfigs(toFile(get()));
        toast.success(`Wrote ${written.length} file${written.length === 1 ? '' : 's'}`);
      } catch (error) {
        toast.error(`Write failed: ${error instanceof Error ? error.message : String(error)}`);
      }
    },

    setDir: dir => set({ dir }),
    setSnap: snap => set({ snap }),
    importSet: (loaded) => {
      allowEmptySave = loaded.templates.length === 0 && loaded.nodes.length === 0;
      const next = { dir: loaded.dir ?? '', rules: loaded.rules, templates: loaded.templates, ...fromFile(loaded) };
      set(s => ({ ...next, editingTemplate: '', preview: null, loadId: s.loadId + 1 }));
    },
    adoptHistory: (loaded) => {
      allowEmptySave = loaded.templates.length === 0 && loaded.nodes.length === 0;
      const next = { dir: loaded.dir ?? '', rules: loaded.rules, templates: loaded.templates, ...fromFile(loaded) };
      set(s => ({
        ...next,
        editingTemplate: next.templates.some(t => t.name === s.editingTemplate) ? s.editingTemplate : '',
      }));
    },
    clear: () => {
      allowEmptySave = true;
      set(s => ({ dir: '', rules: undefined, templates: [], nodes: [], edges: [], editingTemplate: '', preview: null, loadId: s.loadId + 1 }));
    },
    onNodesChange: changes => set((s) => {
      const nodes = applyNodeChanges(changes, s.nodes);
      if (changes.some(c => c.type === 'remove') && nodes.length === 0 && s.templates.length === 0) allowEmptySave = true;
      return { nodes };
    }),
    onEdgesChange: changes => set(s => ({ edges: applyEdgeChanges(changes, s.edges) })),
    onConnect: (connection) => {
      if (!acceptable(get(), connection)) return;
      set(s => ({ edges: addEdge({ ...connection, id: newId('e') }, s.edges) }));
    },
    isValidConnection: connection => acceptable(get(), connection),

    addNode: (kind, position) => set(s => ({ nodes: [...s.nodes.map(n => ({ ...n, selected: false })), { id: newId(kind), type: kind, position, data: defaultData(kind) as unknown as Record<string, unknown>, selected: true }] })),
    updateData: (id, patch) => set((s) => {
      const nodes = s.nodes.map(n => (n.id === id ? { ...n, data: { ...n.data, ...patch } } : n));
      if (!('format' in patch) && !('template' in patch)) return { nodes };
      const next = { ...s, nodes };
      // A link's format or a config's template determines what wires its slots accept, so a change drops incompatible wires.
      return { nodes, edges: s.edges.filter(e => (e.source !== id && e.target !== id) || acceptable(next, e, e.id)) };
    }),
    removeNode: id => set((s) => {
      const nodes = s.nodes.filter(n => n.id !== id);
      if (nodes.length === 0 && s.templates.length === 0) allowEmptySave = true;
      return { nodes, edges: s.edges.filter(e => e.source !== id && e.target !== id) };
    }),
    removeEdge: id => set(s => ({ edges: s.edges.filter(e => e.id !== id) })),
    disconnectNode: id => set(s => ({ edges: s.edges.filter(e => e.source !== id && e.target !== id) })),
    duplicateNode: (id) => {
      const source = get().nodes.find(n => n.id === id);
      if (!source || !source.type) return;
      const copy: CanvasNode = {
        id: newId(source.type),
        type: source.type,
        position: { x: source.position.x + 40, y: source.position.y + 40 },
        data: structuredClone(source.data),
        selected: true,
      };
      set(s => ({
        nodes: [...s.nodes.map(n => (n.selected ? { ...n, selected: false } : n)), copy],
      }));
    },
    selectAll: () => set(s => ({ nodes: s.nodes.map(n => (n.selected ? n : { ...n, selected: true })) })),
    selectOnly: id => set(s => ({ nodes: s.nodes.map(n => (n.selected === (n.id === id) ? n : { ...n, selected: n.id === id })) })),
    selectKind: kind => set(s => ({ nodes: s.nodes.map(n => ({ ...n, selected: n.type === kind })) })),
    deleteSelected: () => set((s) => {
      const doomed = new Set(s.nodes.filter(n => n.selected).map(n => n.id));
      const doomedEdges = new Set(s.edges.filter(e => e.selected).map(e => e.id));
      if (doomed.size === 0 && doomedEdges.size === 0) return {};
      const nodes = s.nodes.filter(n => !doomed.has(n.id));
      if (nodes.length === 0 && s.templates.length === 0) allowEmptySave = true;
      return {
        nodes,
        edges: s.edges.filter(e => !doomedEdges.has(e.id) && !doomed.has(e.source) && !doomed.has(e.target)),
      };
    }),
    clearSelection: () => set(s => ({
      nodes: s.nodes.map(n => (n.selected ? { ...n, selected: false } : n)),
      edges: s.edges.map(e => (e.selected ? { ...e, selected: false } : e)),
    })),

    editTemplate: name => set({ editingTemplate: name }),
    newTemplateFor: (nodeId) => {
      const template = newTemplate(get().templates);
      set(s => ({
        templates: [...s.templates, template],
        editingTemplate: template.name,
        nodes: s.nodes.map(n => (n.id === nodeId ? { ...n, data: { ...n.data, template: template.name } } : n)),
        edges: s.edges.filter(e => e.target !== nodeId),
      }));
    },
    updateTemplate: (name, patch) => {
      const renamed = patch.name !== undefined && patch.name !== name;
      set(s => ({
        templates: s.templates.map(t => (t.name === name ? { ...t, ...patch } : t)),
        // Config nodes (and the open editor) follow a renamed template.
        editingTemplate: renamed && s.editingTemplate === name ? patch.name! : s.editingTemplate,
        nodes: renamed
          ? s.nodes.map(n => (n.type === 'config' && (n.data as unknown as ConfigData).template === name ? { ...n, data: { ...n.data, template: patch.name } } : n))
          : s.nodes,
      }));
    },
    removeTemplate: (name) => {
      set((s) => {
        const templates = s.templates.filter(t => t.name !== name);
        const affected = new Set(s.nodes.filter(n => n.type === 'config' && (n.data as unknown as ConfigData).template === name).map(n => n.id));
        // The configs that used it keep their node (and name) but lose their wires: they say "choose a template".
        const nodes = s.nodes.map(n => (affected.has(n.id) ? { ...n, data: { ...n.data, template: '' } } : n));
        if (templates.length === 0 && nodes.length === 0) allowEmptySave = true;
        return {
          editingTemplate: s.editingTemplate === name ? '' : s.editingTemplate,
          templates,
          nodes,
          edges: s.edges.filter(e => !affected.has(e.target)),
        };
      });
    },
    addSlot: template => withTemplates(templates => templates.map(t => (t.name === template ? { ...t, slots: [...t.slots, newSlot(t.slots)] } : t))),
    updateSlot: (template, slot, patch) => {
      const current = get().templates.find(t => t.name === template)?.slots.find(sl => sl.name === slot);
      if (!current) return;
      if ((Object.keys(patch) as Array<keyof Slot>).every(k => current[k] === patch[k])) return;
      const renames = patch.name !== undefined && patch.name !== slot ? { [template]: { [slot]: patch.name } } : {};
      // Only a kind or format change breaks existing wires into this slot.
      const lost = (patch.kind !== undefined && patch.kind !== current.kind) || (patch.format !== undefined && patch.format !== current.format) ? { [template]: { [slot]: null } } : {};
      withTemplates(templates => templates.map(t => (t.name === template ? { ...t, slots: t.slots.map(s => (s.name === slot ? { ...s, ...patch } : s)) } : t)), { ...renames, ...lost });
    },
    removeSlot: (template, slot) => withTemplates(templates => templates.map(t => (t.name === template ? { ...t, slots: t.slots.filter(s => s.name !== slot) } : t)), { [template]: { [slot]: null } }),
  };
});

/** Keeps the store and the configs file in step (load at start, autosave after a pause) and the preview current. Mounted once, for every page that shows configs. */
export function useConfigsSync() {
  // Selected one by one (strings and functions), so a page that only mounts this hook does not render on every edit.
  const status = useConfigsStore(s => s.status);
  const load = useConfigsStore(s => s.load);
  const save = useConfigsStore(s => s.save);
  const refresh = useConfigsStore(s => s.refresh);
  const conflict = useConfigsStore(s => s.conflict);
  const text = useConfigsStore(s => (s.status === 'ready' ? snapshot(s) : ''));
  const key = useConfigsStore(s => (s.status === 'ready' ? renderKey(s) : ''));
  const saved = useConfigsStore(s => s.saved);
  const dirty = text !== '' && text !== saved;

  useEffect(() => { void load(); }, [load]);

  // While the backend is unreachable (it was not started yet, or restarted), keep trying.
  useEffect(() => {
    if (status !== 'offline') return;
    const timer = setTimeout(() => void load(), 2000);
    return () => clearTimeout(timer);
  }, [status, load]);

  // Pick up edits made outside the UI (an editor, git, the CLI) unless there are unsaved changes here.
  useEffect(() => {
    if (status !== 'ready' && status !== 'invalid') return;
    return watchConfigsFile((newRevision) => {
      const current = useConfigsStore.getState();
      if (current.saving || newRevision === current.revision) return;
      if (isDirty(current)) {
        useConfigsStore.setState({ conflict: true });
        return;
      }
      void current.load();
    });
  }, [status]);

  // Write through to disk after a short pause, but never over a file that was changed underneath us.
  useEffect(() => {
    if (!dirty || conflict) return;
    const timer = setTimeout(() => void save(), 600);
    return () => clearTimeout(timer);
  }, [text, dirty, conflict, save]);

  useEffect(() => {
    if (status !== 'ready') return;
    const timer = setTimeout(() => void refresh(), 400);
    return () => clearTimeout(timer);
  }, [key, status, refresh]);
}
