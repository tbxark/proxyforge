// Undo / redo for the canvas. It records the saved graph (what ends up in graph.json), not the view: selection, which
// node is being dragged, measured sizes and the geometry of frames (which is derived from their members) are not history.
import { create } from 'zustand';
import type { Graph } from '@/features/graph/model/index.ts';
import { toGraph, useGraphStore } from './graph.ts';

const MAX = 100;
/** Changes closer together than this (typing, a drag) are one step. */
const BURST_MS = 600;

interface Entry {
  key: string;
  graph: Graph;
}

/** The part of a graph that counts as an edit: the same graph, minus anything the canvas derives. */
export function historyKey(graph: Graph): string {
  const frames = new Map(graph.nodes.filter(n => n.type === 'frame').map(n => [n.id, n.position]));
  return JSON.stringify([
    graph.nodes.map((n) => {
      if (n.type === 'frame') {
        const { width: _w, height: _h, ...data } = n.data as unknown as Record<string, unknown>;
        return [n.id, n.type, data];
      }
      const origin = n.parentId ? frames.get(n.parentId) : undefined;
      return [n.id, n.type, n.position.x + (origin?.x ?? 0), n.position.y + (origin?.y ?? 0), n.parentId ?? null, n.data];
    }),
    graph.edges.map(e => [e.source, e.sourceHandle, e.target, e.targetHandle]),
  ]);
}

interface HistoryState {
  canUndo: boolean;
  canRedo: boolean;
}

export const useHistoryStore = create<HistoryState>(() => ({ canUndo: false, canRedo: false }));

let undoStack: Entry[] = [];
let redoStack: Entry[] = [];
let current: Entry | undefined;
let lastChange = 0;
let restoring = false;

const snapshot = (): Entry => {
  const { nodes, edges } = useGraphStore.getState();
  const graph = toGraph(nodes, edges);
  return { key: historyKey(graph), graph };
};
const publish = () => useHistoryStore.setState({ canUndo: undoStack.length > 0, canRedo: redoStack.length > 0 });

/** Forget all history and take the canvas as it is now as the starting point (a graph was loaded from disk). */
export function resetHistory(): void {
  undoStack = [];
  redoStack = [];
  current = snapshot();
  lastChange = 0;
  publish();
}

useGraphStore.subscribe((state, previous) => {
  if (restoring || (state.nodes === previous.nodes && state.edges === previous.edges)) return;
  const next = snapshot();
  if (!current) {
    current = next;
    return;
  }
  if (next.key === current.key) {
    current = next; // selection, sizes, frame geometry: keep the latest graph, but it is not a step
    return;
  }
  const now = Date.now();
  if (undoStack.length === 0 || now - lastChange > BURST_MS) {
    undoStack.push(current);
    if (undoStack.length > MAX) undoStack.shift();
  }
  redoStack = [];
  current = next;
  lastChange = now;
  publish();
});

function restore(entry: Entry): void {
  restoring = true;
  try {
    useGraphStore.getState().setGraph(entry.graph);
  } finally {
    restoring = false;
  }
  current = { key: entry.key, graph: entry.graph };
  lastChange = 0;
}

export function undo(): void {
  const entry = undoStack.pop();
  if (!entry) return;
  redoStack.push(snapshot());
  restore(entry);
  publish();
}

export function redo(): void {
  const entry = redoStack.pop();
  if (!entry) return;
  undoStack.push(snapshot());
  restore(entry);
  publish();
}
