import { describe, expect, it } from 'vitest';
import type { FlowNode } from './graph.ts';
import { alignPositions } from './graph.ts';

const node = (id: string, x: number, y: number, w = 100, h = 50): FlowNode => ({ id, position: { x, y }, data: {}, measured: { width: w, height: h } });
const at = (map: Map<string, { x: number; y: number }>, id: string) => map.get(id);

describe('alignPositions', () => {
  const nodes = [node('a', 0, 0, 100, 50), node('b', 200, 40, 60, 80), node('c', 500, 300, 100, 50)];

  it('aligns to the left, right and horizontal centre of the selection', () => {
    expect([...alignPositions(nodes, 'left').values()].map(p => p.x)).toEqual([0, 0, 0]);
    // right edge of the widest extent is 600
    expect(nodes.map(n => at(alignPositions(nodes, 'right'), n.id)!.x + (n.measured!.width as number))).toEqual([600, 600, 600]);
    expect(nodes.map(n => at(alignPositions(nodes, 'centerX'), n.id)!.x + (n.measured!.width as number) / 2)).toEqual([300, 300, 300]);
  });

  it('aligns to the top, bottom and vertical centre', () => {
    expect([...alignPositions(nodes, 'top').values()].map(p => p.y)).toEqual([0, 0, 0]);
    expect(nodes.map(n => at(alignPositions(nodes, 'bottom'), n.id)!.y + (n.measured!.height as number))).toEqual([350, 350, 350]);
    expect(nodes.map(n => at(alignPositions(nodes, 'centerY'), n.id)!.y + (n.measured!.height as number) / 2)).toEqual([175, 175, 175]);
  });

  it('only moves along the alignment axis', () => {
    const moved = alignPositions(nodes, 'left');
    expect(nodes.map(n => at(moved, n.id)!.y)).toEqual(nodes.map(n => n.position.y));
  });

  it('distributes with equal gaps and keeps the outer nodes in place', () => {
    const moved = alignPositions(nodes, 'distributeX');
    const a = at(moved, 'a')!;
    const b = at(moved, 'b')!;
    const c = at(moved, 'c')!;
    expect([a.x, c.x]).toEqual([0, 500]);
    // total 600 - widths 260 = 340 of gap, split in two
    expect(b.x - (a.x + 100)).toBe(170);
    expect(c.x - (b.x + 60)).toBe(170);
  });

  it('packs nodes in a row or column with a fixed gap, sorted by position', () => {
    const row = alignPositions([node('b', 300, 200), node('a', 0, 100)], 'row');
    expect(at(row, 'a')).toEqual({ x: 0, y: 100 });
    expect(at(row, 'b')).toEqual({ x: 124, y: 100 });
    const column = alignPositions([node('b', 300, 200), node('a', 0, 100)], 'column');
    expect(at(column, 'a')).toEqual({ x: 0, y: 100 });
    expect(at(column, 'b')).toEqual({ x: 0, y: 174 });
  });

  it('does nothing for fewer than two nodes', () => {
    expect(alignPositions([node('a', 5, 5)], 'left').size).toBe(0);
  });
});

describe('graph store: wires of a group follow its exits', () => {
  it('drops a group output wire when the exit node it stood for is deleted', async () => {
    const { GraphBuilder } = await import('@/features/graph/test-builder.ts');
    const { useGraphStore } = await import('./graph.ts');
    const b = new GraphBuilder();
    const server = b.add('server', { name: 'A', domain: 'a.example.com' });
    const relay = b.add('relay', { name: 'x-out' });
    const group = b.add('split');
    const sub = b.add('subscription', { group: 's' });
    b.link(server, 'nodes', group, 'in').link(group, 'exit:direct', sub, 'in').link(group, `exit:relay:${relay.id}`, sub, 'in');
    const store = useGraphStore.getState();
    store.setGraph(b.graph());
    expect(useGraphStore.getState().edges.length).toBe(3);
    useGraphStore.getState().removeNode(relay.id);
    expect(useGraphStore.getState().edges.map(e => e.sourceHandle)).toEqual(['nodes', 'exit:direct']);
  });

  it('drops a split-by-set output wire when its deploy set is deleted', async () => {
    const { GraphBuilder } = await import('@/features/graph/test-builder.ts');
    const { useGraphStore } = await import('./graph.ts');
    const b = new GraphBuilder();
    const server = b.add('server', { name: 'A', domain: 'a.example.com' });
    const hub = b.add('deployHub');
    const split = b.add('split', { mode: 'set' });
    const sub = b.add('subscription', { group: 's' });
    b.link(server, 'nodes', split, 'in').link(split, 'set:', sub, 'in').link(split, `set:${hub.id}`, sub, 'in');
    useGraphStore.getState().setGraph(b.graph());
    expect(useGraphStore.getState().edges.length).toBe(3);
    useGraphStore.getState().removeNode(hub.id);
    expect(useGraphStore.getState().edges.map(e => e.sourceHandle)).toEqual(['nodes', 'set:']);
  });
});
