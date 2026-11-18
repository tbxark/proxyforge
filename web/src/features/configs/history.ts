// Undo / redo for the configs canvas. Records the saved ConfigSet (dir, rules, templates, nodes, edges),
// ignoring canvas selection and preview state.
import { create } from 'zustand';
import type { ConfigSet } from '@/features/configs/model.ts';
import { setConfigsHistoryReset, toFile, useConfigsStore } from './store.ts';

const MAX = 100;
/** Changes closer together than this (typing, a drag) count as one step. */
const BURST_MS = 600;

interface Entry {
  key: string;
  set: ConfigSet;
}

/** The part of configs.json that counts as an edit: coordinates rounded, no transient UI state. */
export function configsHistoryKey(set: ConfigSet): string {
  return JSON.stringify([
    set.dir,
    set.rules ?? null,
    set.templates,
    set.nodes.map(n => [n.id, n.type, Math.round(n.position.x), Math.round(n.position.y), n.data]),
    set.edges.map(e => [e.source, e.sourceHandle, e.target, e.targetHandle]),
  ]);
}

interface HistoryState {
  canUndo: boolean;
  canRedo: boolean;
}

export const useConfigsHistoryStore = create<HistoryState>(() => ({ canUndo: false, canRedo: false }));

let undoStack: Entry[] = [];
let redoStack: Entry[] = [];
let current: Entry | undefined;
let lastChange = 0;
let restoring = false;

const snapshot = (): Entry => {
  const set = toFile(useConfigsStore.getState());
  return { key: configsHistoryKey(set), set };
};
const publish = () => useConfigsHistoryStore.setState({ canUndo: undoStack.length > 0, canRedo: redoStack.length > 0 });

/** Forget all history and take the current configs state as the starting point (e.g. after loading from disk). */
export function resetConfigsHistory(): void {
  undoStack = [];
  redoStack = [];
  current = useConfigsStore.getState().status === 'ready' ? snapshot() : undefined;
  lastChange = 0;
  publish();
}

useConfigsStore.subscribe((state, previous) => {
  if (restoring || state.status !== 'ready') return;
  if (previous.status !== 'ready') {
    current = snapshot();
    lastChange = 0;
    return;
  }
  if (
    state.dir === previous.dir
    && state.rules === previous.rules
    && state.templates === previous.templates
    && state.nodes === previous.nodes
    && state.edges === previous.edges
  ) {
    return;
  }
  const next = snapshot();
  if (!current) {
    current = next;
    return;
  }
  if (next.key === current.key) {
    current = next;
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
    useConfigsStore.getState().adoptHistory(entry.set);
  } finally {
    restoring = false;
  }
  current = { key: entry.key, set: entry.set };
  lastChange = 0;
}

export function undoConfigs(): void {
  const entry = undoStack.pop();
  if (!entry) return;
  redoStack.push(snapshot());
  restore(entry);
  publish();
}

export function redoConfigs(): void {
  const entry = redoStack.pop();
  if (!entry) return;
  undoStack.push(snapshot());
  restore(entry);
  publish();
}

setConfigsHistoryReset(resetConfigsHistory);
if (useConfigsStore.getState().status === 'ready') resetConfigsHistory();
