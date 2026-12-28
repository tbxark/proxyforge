import { Background, BackgroundVariant, Controls, MiniMap, ReactFlow, ReactFlowProvider, SelectionMode, useReactFlow } from '@xyflow/react';
import { ChevronDown, Copy, Download, Ellipsis, Eye, FileCog, Grid3x3, HardDriveDownload, Loader2, Plus, Redo2, RefreshCw, RotateCcw, Trash2, Undo2, Upload } from 'lucide-react';
import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { useShallow } from 'zustand/react/shallow';
import { toast } from 'sonner';
import { AppHeader } from '@/shared/layout/AppHeader.tsx';
import type { InspectorTabDef } from '@/shared/layout/AppHeader.tsx';
import { Inspector } from '@/shared/layout/Inspector.tsx';
import { ADD_MENU, CONFIG_NODE_TYPES, KIND_COLOR } from '@/features/configs/ConfigNodes.tsx';
import { ConfigsStatus } from '@/features/configs/StatusBadge.tsx';
import { TemplateDialog } from '@/features/configs/TemplateDialog.tsx';
import { Badge } from '@/shared/ui/badge';
import { Button } from '@/shared/ui/button';
import { ConfirmDialog } from '@/shared/ui/confirm-dialog.tsx';
import { ContextMenu } from '@/shared/ui/context-menu.tsx';
import type { MenuState } from '@/shared/ui/context-menu.tsx';
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuLabel, DropdownMenuSeparator, DropdownMenuTrigger } from '@/shared/ui/dropdown-menu';
import { Input } from '@/shared/ui/input';
import { Field } from '@/shared/ui/fields.tsx';
import { NODE_FEEDS } from '@/features/configs/model.ts';
import type { ConfigNodeKind } from '@/features/configs/model.ts';
import { parseImportedConfigs } from '@/features/configs/api.ts';
import { redoConfigs, undoConfigs, useConfigsHistoryStore } from '@/features/configs/history.ts';
import { configsEdgeMenu, configsNodeMenu, configsPaneMenu } from '@/features/configs/menus.tsx';
import { toFile, useConfigsStore } from '@/features/configs/store.ts';
import { exportDocument, pickDocument } from '@/shared/lib/files.ts';
import { motionMs } from '@/shared/lib/motion';
import { MOD, SHIFT_KEY, SHIFT_MOD } from '@/shared/lib/shortcuts.ts';

const MINIMAP: Record<string, string> = { link: '#34d399', rules: '#fbbf24', text: '#38bdf8', config: '#a78bfa' };

function Canvas() {
  const { nodes, edges, onNodesChange, onEdgesChange, onConnect, isValidConnection, snap, loadId } = useConfigsStore(useShallow(s => ({ nodes: s.nodes, edges: s.edges, onNodesChange: s.onNodesChange, onEdgesChange: s.onEdgesChange, onConnect: s.onConnect, isValidConnection: s.isValidConnection, snap: s.snap, loadId: s.loadId })));
  const { fitView, screenToFlowPosition } = useReactFlow();
  const [menu, setMenu] = useState<MenuState | null>(null);
  const closeMenu = useCallback(() => setMenu(null), []);
  // Frame the canvas after a whole file was loaded, not on every edit.
  useEffect(() => {
    const timer = setTimeout(() => void fitView({ padding: 0.2, maxZoom: 1, duration: motionMs(300) }), 120);
    return () => clearTimeout(timer);
  }, [loadId, fitView]);
  // Shift+F10 (or the Menu key) opens the selected node's menu from the keyboard.
  useEffect(() => {
    const onKey = (event: KeyboardEvent) => {
      if (!(event.key === 'ContextMenu' || (event.shiftKey && event.key === 'F10'))) return;
      if (document.querySelector('[role="dialog"]')) return;
      const target = event.target as HTMLElement | null;
      if (target && (target.tagName === 'INPUT' || target.tagName === 'TEXTAREA' || target.isContentEditable)) return;
      const first = useConfigsStore.getState().nodes.find(n => n.selected);
      if (!first) return;
      event.preventDefault();
      const box = document.querySelector<HTMLElement>(`.react-flow__node[data-id="${CSS.escape(first.id)}"]`)?.getBoundingClientRect();
      setMenu(configsNodeMenu(box ? box.left + 24 : 24, box ? box.top + 24 : 24, first.id) ?? null);
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, []);
  // A wire takes the colour of what it carries.
  const colored = useMemo(() => edges.map((e) => {
    const kind = NODE_FEEDS[nodes.find(n => n.id === e.source)?.type as ConfigNodeKind];
    return { ...e, style: { stroke: kind ? KIND_COLOR[kind].stroke : '#71717a', strokeWidth: 2 } };
  }), [edges, nodes]);
  return (
    <>
    <ReactFlow
      nodes={nodes}
      edges={colored}
      nodeTypes={CONFIG_NODE_TYPES}
      onNodesChange={onNodesChange}
      onEdgesChange={onEdgesChange}
      onConnect={onConnect}
      isValidConnection={isValidConnection}
      deleteKeyCode={['Backspace', 'Delete']}
      zoomOnDoubleClick={false}
      onPaneContextMenu={(event) => {
        event.preventDefault();
        const e = event as MouseEvent;
        setMenu(configsPaneMenu(e.clientX, e.clientY, { flowPosition: screenToFlowPosition({ x: e.clientX, y: e.clientY }), fitView: () => void fitView({ duration: motionMs(300) }) }));
      }}
      onNodeDoubleClick={(event, node) => {
        // Double-clicking a field (to select a word) is not asking for the editor.
        if (node.type !== 'config' || (event.target as HTMLElement).closest('input, textarea, button, select, [role=combobox]')) return;
        const { editTemplate, newTemplateFor } = useConfigsStore.getState();
        const template = (node.data as { template?: string }).template;
        if (template && useConfigsStore.getState().templates.some(t => t.name === template)) editTemplate(template);
        else newTemplateFor(node.id);
      }}
      onNodeContextMenu={(event, node) => {
        event.preventDefault();
        if (!node.selected) useConfigsStore.getState().selectOnly(node.id);
        setMenu(configsNodeMenu(event.clientX, event.clientY, node.id) ?? null);
      }}
      onSelectionContextMenu={(event, selected) => {
        event.preventDefault();
        setMenu(selected[0] ? configsNodeMenu(event.clientX, event.clientY, selected[0].id) ?? null : null);
      }}
      onEdgeContextMenu={(event, edge) => {
        event.preventDefault();
        setMenu(configsEdgeMenu(event.clientX, event.clientY, edge.id));
      }}
      selectionOnDrag
      selectionMode={SelectionMode.Partial}
      multiSelectionKeyCode={['Shift', 'Meta', 'Control']}
      panOnDrag={[1]}
      panOnScroll
      panActivationKeyCode="Space"
      snapToGrid={snap}
      snapGrid={[20, 20]}
      minZoom={0.1}
      maxZoom={1.6}
      proOptions={{ hideAttribution: true }}
      colorMode="dark"
      className="size-full"
      connectionLineStyle={{ stroke: '#71717a', strokeWidth: 2 }}
    >
      <Background variant={BackgroundVariant.Dots} gap={snap ? 20 : 24} size={snap ? 1.5 : 1} color="#52525b" className={snap ? 'opacity-60' : 'opacity-30'} />
      <Controls showInteractive={false} position="bottom-left" />
      <MiniMap pannable zoomable position="bottom-right" nodeColor={n => MINIMAP[n.type ?? ''] ?? '#71717a'} maskColor="rgba(0,0,0,0.6)" />
    </ReactFlow>
    {menu && <ContextMenu menu={menu} onClose={closeMenu} />}
    </>
  );
}

function AddMenu() {
  const addNode = useConfigsStore(s => s.addNode);
  const { screenToFlowPosition } = useReactFlow();
  const add = (kind: ConfigNodeKind) => {
    const count = useConfigsStore.getState().nodes.length % 6;
    addNode(kind, screenToFlowPosition({ x: window.innerWidth / 2 - 330 + count * 24, y: window.innerHeight / 2 - 160 + count * 24 }));
  };
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild><Button size="sm"><Plus />Add node<ChevronDown className="opacity-70" /></Button></DropdownMenuTrigger>
      <DropdownMenuContent align="end" className="w-64">
        {ADD_MENU.map(item => (
          <DropdownMenuItem key={item.kind} onSelect={() => add(item.kind)}>
            <item.icon /><span className="flex-1">{item.label}</span><span className="text-[11px] text-muted-foreground">{item.hint}</span>
          </DropdownMenuItem>
        ))}
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

/** The result of the selected config (or the only one), its problems, and where each link came from. */
function PreviewBody() {
  const { nodes, preview, previewError, previewBusy } = useConfigsStore(useShallow(s => ({ nodes: s.nodes, preview: s.preview, previewError: s.previewError, previewBusy: s.previewBusy })));
  const configs = nodes.filter(n => n.type === 'config');
  const node = configs.find(n => n.selected) ?? configs[0];
  const output = preview?.outputs.find(o => o.nodeId === node?.id);
  const general = preview?.issues.filter(i => !i.nodeId) ?? [];
  const outputPath = output?.path && preview ? `${preview.dir}/${output.path}` : undefined;
  return (
    <div className="flex min-h-0 flex-1 flex-col gap-2 overflow-y-auto p-4">
      <div className="flex items-center gap-2">
        {previewBusy && <Loader2 className="size-3 animate-spin text-sky-400" />}
        <span className="min-w-0 flex-1 truncate font-mono text-[11px] text-muted-foreground" title={outputPath}>{outputPath ?? ''}</span>
        {output?.content && <Button variant="outline" size="icon-sm" title="Copy" onClick={() => { void navigator.clipboard.writeText(output.content); toast.success('Copied'); }}><Copy /></Button>}
      </div>
      {previewError && <p className="rounded-lg bg-red-500/10 px-3 py-2 text-xs whitespace-pre-wrap text-red-300 animate-in fade-in-0 duration-150 ease-out">{previewError}</p>}
      {general.map((issue, index) => <p key={index} className="rounded-lg bg-red-500/10 px-3 py-2 text-xs text-red-300 animate-in fade-in-0 duration-150 ease-out">{issue.message}</p>)}
      {preview && preview.fetched.length > 0 && (
        <ul className="flex flex-col gap-1">
          {preview.fetched.map(f => (
            <li key={f.url} className="flex items-center gap-2 text-[11px]">
              <Badge variant={f.error ? 'destructive' : 'secondary'}>{f.error ? 'Failed' : f.source === 'cache' ? 'Cached' : 'Fetched'}</Badge>
              <span className="min-w-0 flex-1 truncate font-mono text-muted-foreground" title={f.error ?? f.url}>{f.error ? `${f.url} — ${f.error}` : f.url}</span>
            </li>
          ))}
        </ul>
      )}
      {!node && <p className="text-xs text-muted-foreground">Add a Config node, pick a template (or double-click it to create one), and wire links, rules or text into its slots to see the output here.</p>}
      {output?.error && <p className="rounded-lg bg-red-500/10 px-3 py-2 font-mono text-xs whitespace-pre-wrap text-red-300">{output.error}</p>}
      {output?.content && <pre className="max-h-[60vh] min-h-40 overflow-auto rounded-lg border bg-card p-3 font-mono text-[11px] leading-relaxed">{output.content}</pre>}
    </div>
  );
}

/** Where the files go, and writing them now: the same place the graph page's Output tab keeps its directory. */
function OutputBody() {
  const { status, dir, setDir, write } = useConfigsStore(useShallow(s => ({ status: s.status, dir: s.dir, setDir: s.setDir, write: s.write })));
  const hasConfigs = useConfigsStore(s => s.nodes.some(n => n.type === 'config'));
  return (
    <div className="flex min-h-0 flex-1 flex-col gap-3 overflow-y-auto p-4">
      {status === 'ready' && (
        <>
          <Field label="Output directory" hint={<>Written files go here; <code>~</code> is your home, relative paths start from <code>~/.config/proxygen</code></>}>
            <Input className="font-mono" value={dir} spellCheck={false} placeholder="Blank: ~/.config/proxygen/out/configs" title="Where written files go; ~ is your home, relative paths resolve against ~/.config/proxygen" onChange={e => setDir(e.target.value)} />
          </Field>
          <Button size="sm" className="self-start" disabled={!hasConfigs} onClick={() => void write()}><HardDriveDownload />Write to disk</Button>
          <p className="text-[11px] leading-snug text-muted-foreground">Saves the canvas first, then writes every config node’s file. Nothing is written when a config fails to render.</p>
        </>
      )}
    </div>
  );
}

// “Write” rather than “Output”: this tab writes the files to disk, the graph page's “Output” tab lists generated files.
const TABS: InspectorTabDef[] = [
  { id: 'preview', label: 'Preview', icon: Eye },
  { id: 'output', label: 'Write', icon: HardDriveDownload },
];

/** The gestures the config canvas answers to, listed in the menu rather than drawn over the canvas. */
const SHORTCUTS: Array<[keys: string, action: string]> = [
  ['Drag', 'Box-select'],
  [`${SHIFT_KEY} / ${MOD} click`, 'Multi-select'],
  [`${MOD}A`, 'Select all'],
  [`${MOD}Z / ${SHIFT_MOD}Z`, 'Undo / redo'],
  [`${MOD}S`, 'Save to disk'],
  ['Delete / ⌫', 'Remove node or wire'],
  ['Double-click', 'Edit the template'],
  ['Space / middle drag', 'Pan'],
  [`${SHIFT_KEY}F10`, 'Menu for selected node'],
  ['Esc', 'Clear selection'],
];

/** The page's document menu, next to the mark: the same place and trigger as the graph page's. */
function PageMenu() {
  const { load, importSet, clear } = useConfigsStore(useShallow(s => ({ load: s.load, importSet: s.importSet, clear: s.clear })));
  const [confirmClear, setConfirmClear] = useState(false);
  const exportConfigs = (format: 'json' | 'yaml') => {
    void exportDocument('configs', toFile(useConfigsStore.getState()), format);
  };
  const importConfigs = async () => {
    const file = await pickDocument();
    if (file === null) return;
    try {
      importSet(await parseImportedConfigs(file));
      toast.success('Imported configs');
    } catch (e) {
      toast.error(`Import failed: ${e instanceof Error ? e.message : String(e)}`);
    }
  };
  return (
    <>
      <DropdownMenu>
        <DropdownMenuTrigger asChild>
          <Button variant="ghost" size="icon-sm" title="More actions" aria-label="More actions"><Ellipsis /></Button>
        </DropdownMenuTrigger>
        <DropdownMenuContent align="start" className="w-64">
          <DropdownMenuItem onSelect={() => void importConfigs()}><Upload />Import JSON or YAML</DropdownMenuItem>
          <DropdownMenuItem onSelect={() => exportConfigs('json')}><Download />Export JSON</DropdownMenuItem>
          <DropdownMenuItem onSelect={() => exportConfigs('yaml')}><Download />Export YAML</DropdownMenuItem>
          <DropdownMenuItem onSelect={() => void load()}><RotateCcw />Reload from disk</DropdownMenuItem>
          <DropdownMenuSeparator />
          <DropdownMenuLabel>Canvas shortcuts</DropdownMenuLabel>
          {SHORTCUTS.map(([keys, action]) => (
            <div key={keys} className="flex items-center justify-between gap-4 px-2 py-1 text-xs text-muted-foreground">
              <span>{action}</span>
              <kbd className="font-mono text-[11px] text-foreground/80">{keys}</kbd>
            </div>
          ))}
          <DropdownMenuSeparator />
          <DropdownMenuItem className="text-red-400" onSelect={() => setConfirmClear(true)}>
            <Trash2 />Clear canvas
          </DropdownMenuItem>
        </DropdownMenuContent>
      </DropdownMenu>
      <ConfirmDialog
        open={confirmClear}
        onOpenChange={setConfirmClear}
        title="Clear configs canvas?"
        description="This removes every node and template and overwrites the configs file on disk."
        confirmLabel="Clear canvas"
        danger
        onConfirm={clear}
      />
    </>
  );
}

function Page() {
  const { status, error, refresh, previewBusy, load, save } = useConfigsStore(useShallow(s => ({ status: s.status, error: s.error, refresh: s.refresh, previewBusy: s.previewBusy, load: s.load, save: s.save })));
  const canUndo = useConfigsHistoryStore(s => s.canUndo);
  const canRedo = useConfigsHistoryStore(s => s.canRedo);
  const snap = useConfigsStore(s => s.snap);
  const setSnap = useConfigsStore(s => s.setSnap);
  const empty = useConfigsStore(s => s.nodes.length === 0);
  const hasConfigs = useConfigsStore(s => s.nodes.some(n => n.type === 'config'));
  // The page's one panel, like the graph page's: opening a tab replaces the one shown. It starts closed, so the empty
  // state is not crowded by a panel with nothing to preview; the first config opens it once.
  const [tab, setTab] = useState<string | null>(null);
  const openedOnce = useRef(false);
  useEffect(() => {
    if (openedOnce.current || status !== 'ready' || !hasConfigs) return;
    openedOnce.current = true;
    setTab('preview');
  }, [status, hasConfigs]);
  useEffect(() => {
    const onKeyDown = (e: KeyboardEvent) => {
      if ((e.metaKey || e.ctrlKey) && !e.shiftKey && e.key.toLowerCase() === 's') {
        e.preventDefault();
        if (useConfigsStore.getState().status !== 'ready') return;
        void save().then(ok => {
          if (ok) toast.success('Saved');
          else {
            const { conflict, saveError } = useConfigsStore.getState();
            if (conflict) toast.error('Save rejected: the file changed on disk');
            else if (saveError) toast.error(`Save failed: ${saveError}`);
          }
        });
        return;
      }
      if (useConfigsStore.getState().status !== 'ready') return;
      const target = e.target as HTMLElement | null;
      if (target && (target.tagName === 'INPUT' || target.tagName === 'TEXTAREA' || target.isContentEditable)) return;
      if (document.querySelector('[role="dialog"]')) return;
      if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 'a') {
        e.preventDefault();
        useConfigsStore.getState().selectAll();
      } else if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 'z') {
        e.preventDefault();
        if (e.shiftKey) redoConfigs();
        else undoConfigs();
      } else if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 'y') {
        e.preventDefault();
        redoConfigs();
      } else if (e.key === 'Escape') {
        if (document.querySelector('[role="menu"]')) return;
        useConfigsStore.getState().clearSelection();
      }
    };
    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, [save]);
  const toggle = (id: string) => setTab(current => (current === id ? null : id));
  return (
    <div className="flex h-full w-full flex-col">
      <AppHeader
        status={<ConfigsStatus />}
        actions={status === 'ready' ? (
          <>
            <AddMenu />
            <div className="flex items-center gap-0.5 rounded-lg border bg-background p-0.5 shadow-xs">
              <Button variant="ghost" size="icon-xs" title={`Undo (${MOD}Z)`} aria-label="Undo" disabled={!canUndo} onClick={undoConfigs}><Undo2 /></Button>
              <Button variant="ghost" size="icon-xs" title={`Redo (${SHIFT_MOD}Z)`} aria-label="Redo" disabled={!canRedo} onClick={redoConfigs}><Redo2 /></Button>
              <span className="mx-0.5 h-4 w-px bg-border" aria-hidden />
              <Button
                variant="ghost"
                size="icon-xs"
                title={snap ? 'Snap to a 20px grid: on' : 'Snap nodes to a 20px grid while dragging'}
                aria-label="Snap to grid"
                aria-pressed={snap}
                onClick={() => setSnap(!snap)}
                className={snap ? 'bg-accent text-primary hover:text-primary' : 'text-muted-foreground'}
              >
                <Grid3x3 />
              </Button>
            </div>
            <Button size="sm" variant="outline" disabled={previewBusy} onClick={() => void refresh(true)} title="Re-fetch all subscription links"><RefreshCw className={previewBusy ? 'animate-spin' : ''} />Refresh subs</Button>
          </>
        ) : null}
        tabs={TABS}
        active={tab}
        onSelect={toggle}
        menu={<PageMenu />}
      />
      {status === 'loading' && <div className="flex flex-1 items-center justify-center gap-2 text-sm text-muted-foreground"><Loader2 className="size-4 animate-spin" />Loading configs…</div>}
      {status === 'offline' && (
        <div className="flex flex-1 flex-col items-center justify-center gap-2 text-center text-sm">
          <p className="font-medium">Cannot connect to the proxygen backend</p>
          <p className="max-w-md text-xs leading-relaxed text-muted-foreground">
            Config rendering is handled by the Go backend. Run <code className="text-foreground">make dev</code> (development) or <code className="text-foreground">proxygen serve</code> (production); this page reconnects automatically.
          </p>
        </div>
      )}
      {status === 'invalid' && (
        <div className="flex flex-1 flex-col items-center justify-center gap-2 px-6 text-center text-xs">
          <p className="text-sm font-medium">The config file on disk cannot be parsed</p>
          <p className="max-w-xl whitespace-pre-wrap text-muted-foreground">{error}</p>
          <Button size="sm" variant="outline" onClick={() => void load()}>Reload</Button>
        </div>
      )}
      {status === 'ready' && (
        <div className="relative flex min-h-0 flex-1">
          <div className="relative min-w-0 flex-1">
            <div className="absolute inset-0">
              <Canvas />
            </div>
            {empty && (
              <div className="pointer-events-none absolute inset-0 z-10 flex items-center justify-center">
                <div className="pointer-events-auto flex max-w-sm flex-col items-center gap-2 rounded-2xl border bg-card/90 p-8 text-center shadow-2xl backdrop-blur animate-in fade-in-0 zoom-in-95 duration-200 ease-out">
                  <div className="flex size-10 items-center justify-center rounded-xl bg-violet-500/15 text-violet-300"><FileCog className="size-5" /></div>
                  <h2 className="text-sm font-semibold">No configs yet</h2>
                  <p className="text-xs leading-relaxed text-muted-foreground">
                    Add a Config node and pick a template. Wire subscription links, rules or text into its slots, and the rendered file shows in Preview.
                  </p>
                  <div className="mt-2"><AddMenu /></div>
                </div>
              </div>
            )}
          </div>
          {tab && (
            <Inspector title={TABS.find(t => t.id === tab)?.label ?? ''} onClose={() => setTab(null)}>
              {tab === 'preview' ? <PreviewBody /> : <OutputBody />}
            </Inspector>
          )}
        </div>
      )}
      <TemplateDialog />
    </div>
  );
}

export function ConfigsPage() {
  return (
    <ReactFlowProvider>
      <Page />
    </ReactFlowProvider>
  );
}
