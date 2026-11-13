import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { GraphBuilder } from './builder.ts';
import { groupNodes } from '../src/store/frames.ts';
import { useGraphStore } from '../src/store/graph.ts';
import { redo, resetHistory, undo, useHistoryStore } from '../src/store/history.ts';

const store = () => useGraphStore.getState();
const password = (id: string) => (store().nodes.find(n => n.id === id)!.data as { password: string }).password;
const can = () => [useHistoryStore.getState().canUndo, useHistoryStore.getState().canRedo];

function load() {
  const b = new GraphBuilder();
  const a = b.add('proxy', { password: 'one', ports: '8401' });
  const c = b.add('proxy', { password: 'two', ports: '8402' });
  const s = b.add('server', { name: 'A', domain: 'a.example.com' });
  store().setGraph(b.graph());
  resetHistory();
  return { a, c, s };
}

beforeEach(() => vi.useFakeTimers({ toFake: ['Date'] }));
afterEach(() => vi.useRealTimers());

describe('undo / redo', () => {
  it('starts empty and undoes an edit, then redoes it', () => {
    const { a } = load();
    expect(can()).toEqual([false, false]);
    store().updateData(a.id, { password: 'changed' });
    expect(can()).toEqual([true, false]);
    undo();
    expect(password(a.id)).toBe('one');
    expect(can()).toEqual([false, true]);
    redo();
    expect(password(a.id)).toBe('changed');
    expect(can()).toEqual([true, false]);
  });

  it('treats a burst of changes (typing) as one step, and a pause as a new one', () => {
    const { a } = load();
    for (const text of ['c', 'ch', 'cha']) {
      store().updateData(a.id, { password: text });
      vi.advanceTimersByTime(100);
    }
    vi.advanceTimersByTime(1000);
    store().updateData(a.id, { password: 'later' });
    undo();
    expect(password(a.id)).toBe('cha'); // only the last step is undone
    undo();
    expect(password(a.id)).toBe('one'); // the whole burst at once
    expect(can()).toEqual([false, true]);
  });

  it('does not count selection, or what the canvas measures, as edits', () => {
    const { a, c } = load();
    store().selectOnly(a.id);
    store().selectAll();
    store().onNodesChange([{ id: c.id, type: 'dimensions', dimensions: { width: 300, height: 200 } }]);
    expect(can()).toEqual([false, false]);
  });

  it('records moving, adding, wiring and deleting, and a new edit clears redo', () => {
    const { a, c, s } = load();
    const step = (fn: () => void) => { vi.advanceTimersByTime(1000); fn(); };
    step(() => store().onNodesChange([{ id: a.id, type: 'position', position: { x: 500, y: 500 }, dragging: false }]));
    step(() => store().onConnect({ source: a.id, sourceHandle: 'deploy', target: s.id, targetHandle: 'in' }));
    step(() => store().removeNode(c.id));
    expect(store().nodes.length).toBe(2);
    undo();
    expect(store().nodes.length).toBe(3);
    undo();
    expect(store().edges.length).toBe(0);
    undo();
    expect(store().nodes.find(n => n.id === a.id)!.position).toEqual({ x: 0, y: 0 });
    expect(can()).toEqual([false, true]);
    redo();
    step(() => store().updateData(a.id, { password: 'branch' })); // a new edit after undoing: the old future is gone
    expect(can()).toEqual([true, false]);
  });

  it('ignores a frame fitting itself, but undoes grouping', () => {
    const { a, c } = load();
    vi.advanceTimersByTime(1000);
    const nodes = groupNodes(store().nodes.map(n => ({ ...n, measured: { width: 100, height: 50 } })), new Set([a.id, c.id]), 'frame-x')!;
    useGraphStore.setState({ nodes });
    expect(can()).toEqual([true, false]);
    vi.advanceTimersByTime(1000);
    // the frame re-fits after a member was measured differently: derived geometry, not an edit
    store().onNodesChange([{ id: a.id, type: 'dimensions', dimensions: { width: 400, height: 300 } }]);
    undo();
    expect(store().nodes.some(n => n.type === 'frame')).toBe(false);
    expect(can()).toEqual([false, true]);
  });

  it('forgets everything when a graph is loaded from disk', () => {
    const { a } = load();
    store().updateData(a.id, { password: 'changed' });
    expect(can()[0]).toBe(true);
    resetHistory();
    expect(can()).toEqual([false, false]);
    undo();
    expect(password(a.id)).toBe('changed');
  });
});
