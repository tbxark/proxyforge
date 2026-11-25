import { applyEdgeChanges, applyNodeChanges } from '@xyflow/react';
import type { Connection, Edge, EdgeChange, Node, NodeChange } from '@xyflow/react';
import { create } from 'zustand';
import { toast } from 'sonner';
import { canConnect, handleTone, newId, newNode, splitModeOf, splitWireKept, wouldLoop } from '@/features/graph/model/index.ts';
import type { FrameData, Tone } from '@/features/graph/model/index.ts';
import { CATEGORY_LOOK } from '@/features/graph/nodes/categories.ts';
import { absolutePosition, detachFromFrame, fitFrames, framesIn, frameStyle, groupNodes, groupableCategories, moveIntoFrame, reparentOnDrop, toggleFrame, ungroupFrames } from './frames.ts';
import type { Graph, GraphNode, NodeKind } from '@/features/graph/model/index.ts';

export type FlowNode = Node<Record<string, unknown>>;

const DEFAULT_TONE: Tone = 'output';

/** The colour of the connection point a wire leaves from. A hand-edited file can name a handle that does not exist; such a wire is drawn in the default colour instead of breaking the canvas. */
function toneOf(kind: NodeKind | undefined, handle: string | null | undefined): Tone {
  if (!kind) return DEFAULT_TONE;
  try {
    return handleTone(kind, 'out', handle ?? '');
  } catch {
    return DEFAULT_TONE;
  }
}

/** A wire takes the colour of the connection points it joins; the ends always match (see handleTone). */
function styleEdge(edge: Edge, nodes: FlowNode[]): Edge {
  const tone = toneOf(nodes.find(n => n.id === edge.source)?.type as NodeKind | undefined, edge.sourceHandle);
  return { ...edge, type: 'default', animated: tone === 'exit', style: { stroke: CATEGORY_LOOK[tone].minimap } };
}

/** Adds one wire. A node leaves through one exit only, so a new exit wire replaces the old one. */
function connect(edges: Edge[], connection: Connection, nodes: FlowNode[]): Edge[] {
  const same = (e: Edge) => e.source === connection.source && e.sourceHandle === connection.sourceHandle && e.target === connection.target && e.targetHandle === connection.targetHandle;
  if (edges.some(same)) return edges;
  const source = nodes.find(n => n.id === connection.source);
  // A proxy has one exit, and an exit set hands that exit on to one place.
  const exclusive = connection.sourceHandle === 'egress' || (source?.type === 'exitHub' && connection.sourceHandle === 'out');
  const kept = exclusive ? edges.filter(e => !(e.source === connection.source && e.sourceHandle === connection.sourceHandle)) : edges;
  const edge = styleEdge({ id: `${connection.source}:${connection.sourceHandle}->${connection.target}:${connection.targetHandle}`, source: connection.source, target: connection.target, sourceHandle: connection.sourceHandle, targetHandle: connection.targetHandle }, nodes);
  return [...kept, edge];
}

/**
 * Wires must end at nodes that exist. A split's `exit:warp:<id>` / `exit:relay:<id>` outputs also disappear with their
 * exit node, and its `set:<id>` outputs with their deploy set, and a frame's exit wire disappears with the frame, so those wires must too.
 */
function pruneDangling(nodes: FlowNode[], edges: Edge[]): Edge[] {
  const ids = new Set(nodes.map(n => n.id));
  const kept = edges.filter((e) => {
    if (!ids.has(e.source) || !ids.has(e.target)) return false;
    const handle = e.sourceHandle ?? '';
    if (handle.startsWith('set:')) return handle === 'set:' || ids.has(handle.slice('set:'.length));
    if (!handle.startsWith('exit:')) return true;
    const exitNode = handle.split(':')[2];
    return exitNode === undefined || ids.has(exitNode);
  });
  return kept.length === edges.length ? edges : kept;
}

export function fromGraph(graph: Graph): { nodes: FlowNode[]; edges: Edge[] } {
  const toFlow = (n: Graph['nodes'][number]): FlowNode => {
    const base: FlowNode = { id: n.id, type: n.type, position: n.position, data: n.data as unknown as Record<string, unknown> };
    if (n.type === 'frame') {
      const f = n.data as unknown as FrameData;
      return { ...base, width: f.width, height: f.height, dragHandle: '.frame-drag-handle', style: frameStyle(f.width, f.height) };
    }
    if (n.parentId) return { ...base, parentId: n.parentId };
    return base;
  };
  // React Flow wants a parent to come before its members.
  const ordered = [...graph.nodes.filter(n => n.type === 'frame'), ...graph.nodes.filter(n => n.type !== 'frame')];
  const nodes = ordered.map(toFlow);
  return {
    nodes,
    edges: graph.edges.map(e => styleEdge({ id: e.id, source: e.source, target: e.target, sourceHandle: e.sourceHandle, targetHandle: e.targetHandle }, nodes)),
  };
}

export function toGraph(nodes: FlowNode[], edges: Edge[]): Graph {
  const toSaved = (n: FlowNode): GraphNode => {
    const saved = { id: n.id, type: n.type as NodeKind, position: { x: Math.round(n.position.x), y: Math.round(n.position.y) }, data: n.data } as unknown as GraphNode;
    if (n.type === 'frame') {
      const f = n.data as unknown as FrameData;
      const width = Math.round(n.width ?? n.measured?.width ?? f.width);
      const height = Math.round(n.height ?? n.measured?.height ?? f.height);
      saved.data = { ...f, width, height } as never;
    } else if (n.parentId) saved.parentId = n.parentId;
    return saved;
  };
  return {
    version: 2,
    nodes: nodes.map(toSaved),
    edges: edges.map(e => ({ id: e.id, source: e.source, sourceHandle: e.sourceHandle ?? '', target: e.target, targetHandle: e.targetHandle ?? '' })),
  };
}

export type AlignMode = 'left' | 'centerX' | 'right' | 'top' | 'centerY' | 'bottom' | 'distributeX' | 'distributeY' | 'row' | 'column';

const GAP = 24;
const sizeOf = (n: FlowNode) => ({ w: n.measured?.width ?? n.width ?? 320, h: n.measured?.height ?? n.height ?? 300 });

/** New positions for the selected nodes; everything else stays put. Pure, so it is easy to test. */
export function alignPositions(selected: FlowNode[], mode: AlignMode): Map<string, { x: number; y: number }> {
  const out = new Map<string, { x: number; y: number }>();
  if (selected.length < 2) return out;
  const boxes = selected.map(n => ({ id: n.id, x: n.position.x, y: n.position.y, ...sizeOf(n) }));
  const minX = Math.min(...boxes.map(b => b.x));
  const maxX = Math.max(...boxes.map(b => b.x + b.w));
  const minY = Math.min(...boxes.map(b => b.y));
  const maxY = Math.max(...boxes.map(b => b.y + b.h));
  const place = (b: { id: string; x: number; y: number }, x: number, y: number) => out.set(b.id, { x: Math.round(x), y: Math.round(y) });

  if (mode === 'left') boxes.forEach(b => place(b, minX, b.y));
  else if (mode === 'right') boxes.forEach(b => place(b, maxX - b.w, b.y));
  else if (mode === 'centerX') boxes.forEach(b => place(b, (minX + maxX) / 2 - b.w / 2, b.y));
  else if (mode === 'top') boxes.forEach(b => place(b, b.x, minY));
  else if (mode === 'bottom') boxes.forEach(b => place(b, b.x, maxY - b.h));
  else if (mode === 'centerY') boxes.forEach(b => place(b, b.x, (minY + maxY) / 2 - b.h / 2));
  else if (mode === 'distributeX' || mode === 'row') {
    const sorted = [...boxes].sort((a, b) => a.x - b.x);
    // distribute keeps the outer two nodes and equalises the gaps; row packs them left to right at the top node's height.
    const gap = mode === 'row' ? GAP : (maxX - minX - sorted.reduce((sum, b) => sum + b.w, 0)) / (sorted.length - 1);
    let x = minX;
    sorted.forEach((b) => { place(b, x, mode === 'row' ? minY : b.y); x += b.w + gap; });
  } else {
    const sorted = [...boxes].sort((a, b) => a.y - b.y);
    const gap = mode === 'column' ? GAP : (maxY - minY - sorted.reduce((sum, b) => sum + b.h, 0)) / (sorted.length - 1);
    let y = minY;
    sorted.forEach((b) => { place(b, mode === 'column' ? minX : b.x, y); y += b.h + gap; });
  }
  return out;
}

/**
 * What the layout tools (align, distribute, pack) act on.
 *  - A single frame selected on its own: its members, so a whole group can be tidied in one go. The frame re-wraps them.
 *  - Anything else: every selected frame is ONE object (the box, its members come along unchanged), next to the other
 *    selected nodes. A member whose frame is selected too is part of that frame, not a separate object.
 */
export function layoutTargets(nodes: FlowNode[]): FlowNode[] {
  const frames = nodes.filter(n => n.type === 'frame' && n.selected);
  const frameIds = new Set(frames.map(f => f.id));
  const others = nodes.filter(n => n.type !== 'frame' && n.selected && !(n.parentId && frameIds.has(n.parentId)));
  if (frames.length === 1 && others.length === 0) {
    return nodes.filter(n => n.parentId === frames[0]!.id);
  }
  return [...frames, ...others];
}

interface GraphState {
  nodes: FlowNode[];
  edges: Edge[];
  /** Snap dragged nodes to a grid. */
  snap: boolean;
  setSnap: (snap: boolean) => void;
  align: (mode: AlignMode) => void;
  selectAll: () => void;
  /** Select exactly this node. */
  selectOnly: (id: string) => void;
  /** Select every node of a kind. */
  selectKind: (kind: string) => void;
  /** Remove every wire of a node. */
  disconnect: (id: string) => void;
  removeEdge: (id: string) => void;
  /** Delete the selected nodes (selected frames are dissolved, their members stay). */
  deleteSelected: () => void;
  clearSelection: () => void;
  /** Put the selected nodes in a new frame (编组), or into the selected frame when exactly one is selected. */
  group: () => void;
  /** Put the selected cards into an existing frame. */
  addToFrame: (frameId: string) => void;
  /** Take one card out of its frame; it keeps its place on the canvas. */
  removeFromFrame: (id: string) => void;
  /** Dissolve the selected frames (or the frames of the selected members). */
  ungroup: () => void;
  toggleFrame: (id: string) => void;
  /** React Flow's delete hook: deleting a frame dissolves it instead of deleting its members. */
  beforeDelete: (change: { nodes: FlowNode[]; edges: Edge[] }) => Promise<{ nodes: FlowNode[]; edges: Edge[] }>;
  onNodesChange: (changes: NodeChange<FlowNode>[]) => void;
  onEdgesChange: (changes: EdgeChange[]) => void;
  onConnect: (connection: Connection) => void;
  isValidConnection: (connection: Connection | Edge) => boolean;
  setGraph: (graph: Graph) => void;
  addNode: (kind: NodeKind, position: { x: number; y: number }) => string;
  updateData: (id: string, patch: Record<string, unknown>) => void;
  removeNode: (id: string) => void;
  duplicateNode: (id: string) => void;
}

export const useGraphStore = create<GraphState>((set, get) => ({
  nodes: [],
  edges: [],
  snap: false,
  setSnap: snap => set({ snap }),
  align: mode => set((state) => {
    // Work in canvas coordinates (members sit relative to their frame); a selected frame stands for its members.
    const targets = layoutTargets(state.nodes);
    const placed = alignPositions(targets.map(n => ({ ...n, position: absolutePosition(n, state.nodes) })), mode);
    if (placed.size === 0) return state;
    const origin = (n: FlowNode) => (n.parentId ? absolutePosition({ ...n, position: { x: 0, y: 0 } }, state.nodes) : { x: 0, y: 0 });
    const nodes = state.nodes.map((n) => {
      const target = placed.get(n.id);
      if (!target) return n;
      const base = origin(n);
      return { ...n, position: { x: target.x - base.x, y: target.y - base.y } };
    });
    return { nodes: fitFrames(nodes) }; // frames re-wrap their moved members
  }),
  group: () => set((state) => {
    const ids = new Set(state.nodes.filter(n => n.selected && n.type !== 'frame').map(n => n.id));
    const frame = state.nodes.find(n => n.type === 'frame' && n.selected);
    if (frame) {
      if (ids.size === 0) return state;
      const nodes = moveIntoFrame(state.nodes, frame.id, ids);
      if (!nodes) {
        toast.error('Only cards of the same type can be grouped', { description: 'The selected cards are of different types (Proxy / Server / Exit / Output).' });
        return state;
      }
      return nodes === state.nodes ? state : { nodes };
    }
    if (groupableCategories(state.nodes, ids).size > 1) {
      toast.error('Only cards of the same type can be grouped', { description: 'The selected cards are of different types (Proxy / Server / Exit / Output).' });
      return state;
    }
    const nodes = groupNodes(state.nodes, ids, newId('frame', state.nodes.map(n => n.id)));
    return nodes ? { nodes } : state;
  }),
  addToFrame: frameId => set((state) => {
    const ids = new Set(state.nodes.filter(n => n.selected && n.type !== 'frame').map(n => n.id));
    if (ids.size === 0) return state;
    const nodes = moveIntoFrame(state.nodes, frameId, ids);
    if (!nodes) {
      toast.error('Only cards of the same type can join this group', { description: 'The selected cards are of different types (Proxy / Server / Exit / Output).' });
      return state;
    }
    return nodes === state.nodes ? state : { nodes };
  }),
  removeFromFrame: id => set((state) => {
    const nodes = detachFromFrame(state.nodes, id);
    return nodes === state.nodes ? state : { nodes: fitFrames(nodes) };
  }),
  ungroup: () => set((state) => {
    const selected = new Set(state.nodes.filter(n => n.selected).map(n => n.id));
    const frames = framesIn(state.nodes, [...selected, ...state.nodes.filter(n => selected.has(n.id) && n.parentId).map(n => n.parentId!)]);
    if (frames.size === 0) return state;
    const nodes = ungroupFrames(state.nodes, frames);
    return { nodes, edges: pruneDangling(nodes, state.edges) };
  }),
  toggleFrame: id => set(state => ({ nodes: toggleFrame(state.nodes, id) })),
  beforeDelete: async ({ nodes: doomed, edges }) => {
    const frames = new Set(doomed.filter(n => n.type === 'frame').map(n => n.id));
    if (frames.size === 0) return { nodes: doomed, edges };
    // Members were only swept in because their frame is going; they stay unless they were selected themselves.
    const explicit = new Set(get().nodes.filter(n => n.selected).map(n => n.id));
    set((state) => {
      const nodes = ungroupFrames(state.nodes, frames);
      return { nodes, edges: pruneDangling(nodes, state.edges) };
    });
    return { nodes: doomed.filter(n => !frames.has(n.id) && explicit.has(n.id)), edges: edges.filter(e => !frames.has(e.source) && !frames.has(e.target)) };
  },
  selectOnly: id => set(state => ({ nodes: state.nodes.map(n => (n.selected === (n.id === id) ? n : { ...n, selected: n.id === id })) })),
  selectKind: kind => set(state => ({ nodes: state.nodes.map(n => ({ ...n, selected: n.type === kind })) })),
  disconnect: id => set(state => ({ edges: state.edges.filter(e => e.source !== id && e.target !== id) })),
  removeEdge: id => set(state => ({ edges: state.edges.filter(e => e.id !== id) })),
  deleteSelected: () => {
    const ids = get().nodes.filter(n => n.selected).map(n => n.id);
    for (const id of ids) get().removeNode(id);
  },
  selectAll: () => set(state => ({ nodes: state.nodes.map(n => ({ ...n, selected: true })) })),
  clearSelection: () => set(state => ({ nodes: state.nodes.map(n => (n.selected ? { ...n, selected: false } : n)), edges: state.edges.map(e => (e.selected ? { ...e, selected: false } : e)) })),
  onNodesChange: changes => set((state) => {
    let nodes = applyNodeChanges(changes, state.nodes);
    // A drop also decides the frame a card belongs to: landed inside a frame it joins it, dragged out it leaves.
    const dropped: string[] = [];
    for (const change of changes) if (change.type === 'position' && change.dragging === false) dropped.push(change.id);
    for (const id of dropped) nodes = reparentOnDrop(nodes, id);
    // Frames wrap their members: refit once a node was measured, added, removed or dropped (not on every step of a drag).
    if (dropped.length > 0 || changes.some(c => c.type === 'dimensions' || c.type === 'add' || c.type === 'remove')) nodes = fitFrames(nodes);
    return { nodes, edges: pruneDangling(nodes, state.edges) };
  }),
  onEdgesChange: changes => set(state => ({ edges: applyEdgeChanges(changes, state.edges) })),
  isValidConnection: (connection) => {
    const { nodes } = get();
    const source = nodes.find(n => n.id === connection.source);
    const target = nodes.find(n => n.id === connection.target);
    if (!source || !target || source.id === target.id) return false;
    // Deploy sets, exit sets and splits chain without limit, but never into a circle.
    if (wouldLoop(get().edges, source.id, target.id)) return false;
    return canConnect(
      { type: source.type as NodeKind, data: source.data as never },
      connection.sourceHandle ?? '',
      { type: target.type as NodeKind },
      connection.targetHandle ?? '',
    );
  },
  onConnect: (connection) => {
    if (!get().isValidConnection(connection)) return;
    set((state) => {
      // Dragging from one of several selected nodes of the same kind connects all of them the same way.
      const origin = state.nodes.find(n => n.id === connection.source);
      const batch = origin?.selected ? state.nodes.filter(n => n.selected && n.type === origin.type).map(n => n.id) : [];
      const sources = batch.length > 1 ? batch : [connection.source];
      let edges = state.edges;
      for (const source of sources) {
        const wire = { ...connection, source };
        if (get().isValidConnection(wire)) edges = connect(edges, wire, state.nodes);
      }
      return edges === state.edges ? state : { edges };
    });
  },
  setGraph: graph => set(fromGraph(graph)),
  addNode: (kind, position) => {
    const node = newNode(kind, position, get().nodes.map(n => n.id));
    set(state => ({ nodes: [...state.nodes, { id: node.id, type: kind, position, data: node.data as unknown as Record<string, unknown> }] }));
    return node.id;
  },
  updateData: (id, patch) => set((state) => {
    const node = state.nodes.find(n => n.id === id);
    const nextData = node ? { ...node.data, ...patch } : patch;
    let edges = state.edges;
    if (node?.type === 'split') {
      // Outputs are named for the mode, so a different mode leaves every wire pointing at nothing.
      if ('mode' in patch && patch.mode !== splitModeOf(node.data)) edges = edges.filter(e => e.source !== id);
      // A removed port or name rule is no longer an output.
      else if ('rules' in patch) edges = edges.filter(e => e.source !== id || splitWireKept(nextData, e.sourceHandle ?? ''));
    }
    return {
      nodes: state.nodes.map(n => (n.id === id ? { ...n, data: nextData } : n)),
      edges,
    };
  }),
  removeNode: id => set((state) => {
    // Deleting a frame (its trash button) dissolves it; the members stay where they are.
    if (state.nodes.find(n => n.id === id)?.type === 'frame') {
      const nodes = ungroupFrames(state.nodes, new Set([id]));
      return { nodes, edges: pruneDangling(nodes, state.edges) };
    }
    const nodes = state.nodes.filter(n => n.id !== id);
    return { nodes, edges: pruneDangling(nodes, state.edges.filter(e => e.source !== id && e.target !== id)) };
  }),
  duplicateNode: (id) => {
    const source = get().nodes.find(n => n.id === id);
    if (!source) return;
    if (source.type === 'frame') return;
    const copy = newNode(source.type as NodeKind, { x: source.position.x + 40, y: source.position.y + 40 }, get().nodes.map(n => n.id));
    set(state => ({ nodes: [...state.nodes, { id: copy.id, type: source.type, position: copy.position, data: structuredClone(source.data), ...(source.parentId ? { parentId: source.parentId } : {}) }] }));
  },
}));
