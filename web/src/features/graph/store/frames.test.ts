import { describe, expect, it } from 'vitest';
import type { Graph } from '@/features/graph/model/index.ts';
import { GraphBuilder } from '@/features/graph/test-builder.ts';
import { detachFromFrame, fitFrames, frameCategory, framesForNode, groupNodes, moveIntoFrame, reparentOnDrop, toggleFrame, ungroupFrames } from './frames.ts';
import type { FlowNode } from './graph.ts';
import { fromGraph, layoutTargets, toGraph, useGraphStore } from './graph.ts';

const flow = (id: string, x: number, y: number, w = 100, h = 50, extra: Partial<FlowNode> = {}): FlowNode => ({ id, type: 'proxy', position: { x, y }, data: {}, measured: { width: w, height: h }, ...extra });
const pos = (nodes: FlowNode[], id: string) => nodes.find(n => n.id === id)!.position;

describe('frames (group)', () => {
  const nodes = [flow('a', 100, 100), flow('b', 300, 200), flow('c', 900, 900)];

  it('boxes the selected nodes with padding and a header, and puts the frame before its members', () => {
    const grouped = groupNodes(nodes, new Set(['a', 'b']), 'frame-1')!;
    const frame = grouped[0]!;
    expect(frame).toMatchObject({ id: 'frame-1', type: 'frame', position: { x: 68, y: 24 }, width: 364, height: 258 });
    expect(grouped.slice(1).map(n => [n.id, n.parentId])).toEqual([['a', 'frame-1'], ['b', 'frame-1'], ['c', undefined]]);
    // members keep their place on the canvas: relative position + frame origin = old position
    expect(pos(grouped, 'a')).toEqual({ x: 32, y: 76 });
    expect(pos(grouped, 'b')).toEqual({ x: 232, y: 176 });
  });

  it('takes a single node too, but never puts a frame in a frame', () => {
    const single = groupNodes(nodes, new Set(['a']), 'f')!;
    expect(single[0]).toMatchObject({ id: 'f', type: 'frame' });
    expect(single.find(n => n.id === 'a')!.parentId).toBe('f');
    expect(groupNodes(nodes, new Set(), 'f')).toBeUndefined();
    const grouped = groupNodes(nodes, new Set(['a', 'b']), 'f1')!;
    expect(groupNodes(grouped, new Set(['f1']), 'f2')).toBeUndefined();
  });

  it('only groups cards of the same category, and names the frame after it', () => {
    const mixed = [flow('p', 0, 0), flow('s', 200, 0, 100, 50, { type: 'server' }), flow('d', 400, 0, 100, 50, { type: 'deployHub' })];
    expect(groupNodes(mixed, new Set(['p', 's']), 'f')).toBeUndefined();
    const grouped = groupNodes(mixed, new Set(['p', 'd']), 'f')!; // a proxy and a deploy set are both "proxy" cards
    expect(grouped[0]!.data).toMatchObject({ title: 'Proxy' });
    expect(frameCategory(grouped, 'f')).toBe('proxy');
    expect(frameCategory(grouped, 'nope')).toBeUndefined();
    // an older file may hold mixed members: the frame is then neutral rather than any colour
    expect(frameCategory(grouped.map(n => (n.id === 'd' ? { ...n, type: 'server' } : n)), 'f')).toBeUndefined();
  });

  it('dissolves back to the original positions', () => {
    const grouped = groupNodes(nodes, new Set(['a', 'b']), 'f')!;
    const back = ungroupFrames(grouped, new Set(['f']));
    expect(back.map(n => n.id)).toEqual(['a', 'b', 'c']);
    expect(pos(back, 'a')).toEqual({ x: 100, y: 100 });
    expect(pos(back, 'b')).toEqual({ x: 300, y: 200 });
    expect(back.every(n => n.parentId === undefined)).toBe(true);
  });

  it('regroups members of an old frame into the new one without moving them', () => {
    const first = groupNodes(nodes, new Set(['a', 'b']), 'f1')!;
    const second = groupNodes(first, new Set(['a', 'c']), 'f2')!;
    const back = ungroupFrames(second, new Set(['f1', 'f2']));
    expect(pos(back, 'a')).toEqual({ x: 100, y: 100 });
    expect(pos(back, 'c')).toEqual({ x: 900, y: 900 });
  });

  it('folds only the members\' details: they stay visible, in place, and the frame keeps its size', () => {
    const grouped = groupNodes(nodes, new Set(['a', 'b']), 'f')!;
    const folded = toggleFrame(grouped, 'f');
    const frame = folded.find(n => n.id === 'f')!;
    expect(frame.data).toMatchObject({ collapsed: true, height: 258 });
    expect(frame.height).toBe(258);
    expect(folded.filter(n => n.parentId === 'f').some(n => n.hidden)).toBe(false);
    expect(pos(folded, 'a')).toEqual(pos(grouped, 'a'));
    expect(toggleFrame(folded, 'f').find(n => n.id === 'f')!.data).toMatchObject({ collapsed: false });
  });
});

describe('frames wrap their members', () => {
  const abs = (nodes: FlowNode[], id: string) => {
    const n = nodes.find(x => x.id === id)!;
    const parent = nodes.find(x => x.id === n.parentId);
    return { x: n.position.x + (parent?.position.x ?? 0), y: n.position.y + (parent?.position.y ?? 0) };
  };
  const grouped = () => groupNodes([flow('a', 100, 100), flow('b', 300, 200), flow('c', 900, 900)], new Set(['a', 'b']), 'f')!;

  it('changes nothing when the frame already fits (and returns the same array)', () => {
    const nodes = grouped();
    expect(fitFrames(nodes)).toBe(nodes);
  });

  it('grows to a member that was dragged outside, without moving any member on the canvas', () => {
    const nodes = grouped().map(n => (n.id === 'b' ? { ...n, position: { x: 700, y: -150 } } : n)); // b ends up far right and above the frame
    const before = { a: abs(nodes, 'a'), b: abs(nodes, 'b') };
    const fitted = fitFrames(nodes);
    const frame = fitted.find(n => n.id === 'f')!;
    // wraps both members with the padding (32) and the header (44)
    expect(frame.position).toEqual({ x: before.a.x - 32, y: before.b.y - 32 - 44 });
    expect(frame.width).toBe(before.b.x + 100 - before.a.x + 64);
    expect(frame.height).toBe(before.a.y + 50 - before.b.y + 64 + 44);
    expect(frame.data).toMatchObject({ width: frame.width, height: frame.height });
    expect(abs(fitted, 'a')).toEqual(before.a);
    expect(abs(fitted, 'b')).toEqual(before.b);
    expect(fitFrames(fitted)).toBe(fitted); // stable: refitting does not drift
  });

  it('shrinks when a member is dragged closer, and follows a member that grows', () => {
    const shrunk = fitFrames(grouped().map(n => (n.id === 'b' ? { ...n, position: { x: 100, y: 100 } } : n)));
    expect(shrunk.find(n => n.id === 'f')!.width).toBe(232); // a at x 32, b at x 100: spans 32..200, plus 2 x 32 padding
    const grown = fitFrames(grouped().map(n => (n.id === 'a' ? { ...n, measured: { width: 500, height: 400 } } : n)));
    expect(grown.find(n => n.id === 'f')!.width).toBeGreaterThan(grouped()[0]!.width!);
  });

  it('waits until every member is measured', () => {
    const unmeasured = grouped().map(n => (n.id === 'a' ? { ...n, measured: undefined, position: { x: -500, y: 0 } } : n));
    expect(fitFrames(unmeasured)).toBe(unmeasured);
  });

  it('shrinks around members that got smaller when folded', () => {
    const folded = toggleFrame(grouped(), 'f').map(n => (n.parentId === 'f' ? { ...n, measured: { width: 100, height: 20 } } : n));
    const fitted = fitFrames(folded);
    expect(fitted.find(n => n.id === 'f')!.height).toBeLessThan(grouped()[0]!.height!);
  });

  it('refits through the store after a member is dropped inside, but not while it is still being dragged', () => {
    useGraphStore.setState({ nodes: grouped(), edges: [] });
    const move = (dragging: boolean) => useGraphStore.getState().onNodesChange([{ id: 'b', type: 'position', position: { x: 300, y: 40 }, dragging }]);
    const width = () => useGraphStore.getState().nodes.find(n => n.id === 'f')!.width!;
    const start = width();
    move(true);
    expect(width()).toBe(start);
    move(false);
    expect(width()).toBeGreaterThan(start);
  });
});

describe('frames take members in and out', () => {
  const grouped = () => groupNodes([flow('a', 100, 100), flow('b', 300, 200), flow('c', 900, 900)], new Set(['a', 'b']), 'f')!;
  const abs = (nodes: FlowNode[], id: string) => {
    const n = nodes.find(x => x.id === id)!;
    const parent = nodes.find(x => x.id === n.parentId);
    return { x: n.position.x + (parent?.position.x ?? 0), y: n.position.y + (parent?.position.y ?? 0) };
  };

  it('joins the frame under a dropped card, and refuses another category', () => {
    const inside = grouped().map(n => (n.id === 'c' ? { ...n, position: { x: 120, y: 100 } } : n));
    const joined = reparentOnDrop(inside, 'c');
    expect(joined.find(n => n.id === 'c')).toMatchObject({ parentId: 'f', position: { x: 52, y: 76 } });
    expect(abs(joined, 'c')).toEqual({ x: 120, y: 100 });
    const asServer = inside.map(n => (n.id === 'c' ? { ...n, type: 'server' } : n));
    expect(reparentOnDrop(asServer, 'c')).toBe(asServer);
  });

  it('leaves the frame when dropped outside, keeping its place on the canvas', () => {
    const out = grouped().map(n => (n.id === 'b' ? { ...n, position: { x: -400, y: 500 } } : n));
    const left = reparentOnDrop(out, 'b').find(n => n.id === 'b')!;
    expect(left.parentId).toBeUndefined();
    expect(left.position).toEqual({ x: -332, y: 524 });
    const inside = grouped();
    expect(reparentOnDrop(inside, 'b')).toBe(inside); // a drop inside its own frame changes nothing
  });

  it('moves a member straight from one frame to another', () => {
    const nodes = groupNodes(groupNodes([flow('a', 100, 100), flow('b', 300, 200), flow('d', 900, 900)], new Set(['a', 'b']), 'f')!, new Set(['d']), 'g')!;
    const f = nodes.find(n => n.id === 'f')!;
    const g = nodes.find(n => n.id === 'g')!;
    const target = { x: g.position.x + 40, y: g.position.y + 60 };
    const dragged = nodes.map(n => (n.id === 'b' ? { ...n, position: { x: target.x - f.position.x, y: target.y - f.position.y } } : n));
    const moved = reparentOnDrop(dragged, 'b').find(n => n.id === 'b')!;
    expect(moved.parentId).toBe('g');
    expect(abs([...dragged.filter(n => n.id !== 'b'), moved], 'b')).toEqual(target);
  });

  it('lists the frames a card may join', () => {
    const nodes = grouped();
    const c = nodes.find(n => n.id === 'c')!;
    expect(framesForNode(nodes, c).map(f => f.id)).toEqual(['f']);
    expect(framesForNode(nodes, nodes.find(n => n.id === 'a')!)).toEqual([]); // its own frame
    expect(framesForNode(nodes, { ...c, type: 'server' })).toEqual([]);
  });

  it('moves cards into a frame below the members already there', () => {
    const nodes = grouped();
    const moved = moveIntoFrame(nodes, 'f', new Set(['c']))!;
    expect(moved.find(n => n.id === 'c')).toMatchObject({ parentId: 'f', position: { x: 32, y: 250 } });
    expect(abs(moved, 'c')).toEqual({ x: 100, y: 274 });
    expect(moveIntoFrame(nodes, 'f', new Set(['a']))).toBe(nodes); // already a member: nothing to do
    expect(moveIntoFrame(nodes.map(n => (n.id === 'c' ? { ...n, type: 'server' } : n)), 'f', new Set(['c']))).toBeUndefined();
  });

  it('detaches a card without moving it', () => {
    const nodes = grouped();
    const left = detachFromFrame(nodes, 'b').find(n => n.id === 'b')!;
    expect(left.parentId).toBeUndefined();
    expect(left.position).toEqual({ x: 300, y: 200 });
    expect(detachFromFrame(nodes, 'c')).toBe(nodes);
  });
});

describe('graph store: frames take members in and out', () => {
  const grouped = () => groupNodes([flow('a', 100, 100), flow('b', 300, 200), flow('c', 900, 900)], new Set(['a', 'b']), 'f')!;
  const at = (id: string) => useGraphStore.getState().nodes.find(n => n.id === id)!;
  const drop = (id: string, position: { x: number; y: number }) => useGraphStore.getState().onNodesChange([{ id, type: 'position', position, dragging: false }]);

  it('joins on drop, and leaves again when dropped outside', () => {
    useGraphStore.setState({ nodes: grouped(), edges: [] });
    drop('c', { x: 120, y: 100 });
    expect(at('c')).toMatchObject({ parentId: 'f', position: { x: 52, y: 76 } });
    drop('c', { x: -400, y: 500 });
    expect(at('c').parentId).toBeUndefined();
    expect(at('c').position).toEqual({ x: -332, y: 524 });
  });

  it('removes one member from the menu and keeps the rest wrapped', () => {
    useGraphStore.setState({ nodes: grouped(), edges: [] });
    useGraphStore.getState().removeFromFrame('b');
    expect(at('b').parentId).toBeUndefined();
    expect(at('b').position).toEqual({ x: 300, y: 200 });
    expect(at('f').width).toBe(164); // a alone, plus padding
  });

  it('adds the selection to an existing frame with group()', () => {
    useGraphStore.setState({ nodes: grouped().map(n => ({ ...n, selected: n.id === 'f' || n.id === 'c' })), edges: [] });
    useGraphStore.getState().group();
    expect(at('c').parentId).toBe('f');
    expect(useGraphStore.getState().nodes.filter(n => n.type === 'frame')).toHaveLength(1);
  });

  it('adds the selected cards with addToFrame() from the menu', () => {
    useGraphStore.setState({ nodes: grouped().map(n => ({ ...n, selected: n.id === 'c' })), edges: [] });
    useGraphStore.getState().addToFrame('f');
    expect(at('c')).toMatchObject({ parentId: 'f', position: { x: 32, y: 250 } });
  });
});

describe('frames in the saved graph', () => {
  function sample(): Graph {
    const b = new GraphBuilder();
    const frame = b.add('frame', { title: 'Fleet', width: 500, height: 300 });
    const proxy = b.add('proxy', { password: 'pw' });
    proxy.position = { x: 40, y: 80 };
    const server = b.add('server', { name: 'A', domain: 'a.example.com' });
    const graph = b.graph();
    graph.nodes.find(n => n.id === proxy.id)!.parentId = frame.id;
    void server;
    return graph;
  }

  it('keeps members relative to their frame through a save and a load', () => {
    const graph = sample();
    const loaded: Graph = JSON.parse(JSON.stringify(graph));
    expect(loaded.nodes.find(n => n.type === 'proxy')!.parentId).toBe(graph.nodes.find(n => n.type === 'frame')!.id);
    const state = fromGraph(loaded);
    expect(state.nodes[0]!.type).toBe('frame'); // parents come first for React Flow
    expect(toGraph(state.nodes, state.edges).nodes.find(n => n.type === 'proxy')!.parentId).toBe(loaded.nodes.find(n => n.type === 'frame')!.id);
    expect(toGraph(state.nodes, state.edges).nodes.find(n => n.type === 'frame')!.data).toMatchObject({ title: 'Fleet', width: 500, height: 300 });
  });
});

describe('graph store: frames never touch the wires', () => {
  function setup() {
    const b = new GraphBuilder();
    const p1 = b.add('proxy', { password: 'a' });
    const p2 = b.add('proxy', { password: 'b' });
    const server = b.add('server', { name: 'A', domain: 'a.example.com' });
    const warp = b.add('warp');
    b.link(p1, 'deploy', server, 'in').link(p2, 'deploy', server, 'in').link(p1, 'egress', warp, 'in');
    useGraphStore.getState().setGraph(b.graph());
    useGraphStore.setState(s => ({ nodes: s.nodes.map(n => (n.id === p1.id || n.id === p2.id ? { ...n, selected: true, measured: { width: 300, height: 200 } } : n)) }));
    return b.graph().edges.map(e => e.id).sort();
  }
  const wires = () => useGraphStore.getState().edges.map(e => e.id).sort();

  it('keeps every wire through group, fold, unfold and ungroup', () => {
    const before = setup();
    useGraphStore.getState().group();
    expect(wires()).toEqual(before);
    const frame = useGraphStore.getState().nodes.find(n => n.type === 'frame')!;
    useGraphStore.getState().toggleFrame(frame.id);
    expect(wires()).toEqual(before);
    useGraphStore.getState().toggleFrame(frame.id);
    useGraphStore.getState().removeNode(frame.id);
    expect(wires()).toEqual(before);
    expect(useGraphStore.getState().nodes.some(n => n.type === 'frame')).toBe(false);
  });

  it('refuses to connect a frame to anything', () => {
    setup();
    useGraphStore.getState().group();
    const frame = useGraphStore.getState().nodes.find(n => n.type === 'frame')!;
    const warp = useGraphStore.getState().nodes.find(n => n.type === 'warp')!;
    expect(useGraphStore.getState().isValidConnection({ source: frame.id, sourceHandle: 'egress', target: warp.id, targetHandle: 'in' })).toBe(false);
  });
});

describe('graph store: grouping from the canvas', () => {
  it('groups the selection, moves it as one, and a deleted frame leaves its members', async () => {
    const b = new GraphBuilder();
    const p1 = b.add('proxy', { password: 'a' });
    const p2 = b.add('proxy', { password: 'b' });
    const server = b.add('server', { name: 'A', domain: 'a.example.com' });
    b.link(p1, 'deploy', server, 'in');
    const graph = b.graph();
    graph.nodes.find(n => n.id === p1.id)!.position = { x: 100, y: 100 };
    graph.nodes.find(n => n.id === p2.id)!.position = { x: 100, y: 500 };
    const store = useGraphStore.getState();
    store.setGraph(graph);
    useGraphStore.setState(s => ({ nodes: s.nodes.map(n => (n.id === p1.id || n.id === p2.id ? { ...n, selected: true, measured: { width: 300, height: 200 } } : n)) }));
    useGraphStore.getState().group();
    const grouped = useGraphStore.getState().nodes;
    const frame = grouped.find(n => n.type === 'frame')!;
    expect(grouped[0]).toBe(frame);
    expect(grouped.filter(n => n.parentId === frame.id).map(n => n.id).sort()).toEqual([p1.id, p2.id].sort());
    expect(useGraphStore.getState().edges.length).toBe(1); // wires are untouched

    // deleting the frame (Delete key or its trash button) keeps the nodes, still on the same spot
    const result = await useGraphStore.getState().beforeDelete({ nodes: [frame, ...grouped.filter(n => n.parentId === frame.id)], edges: [] });
    expect(result.nodes.map(n => n.id)).toEqual([]);
    const after = useGraphStore.getState().nodes;
    expect(after.some(n => n.type === 'frame')).toBe(false);
    expect(after.find(n => n.id === p1.id)).toMatchObject({ position: { x: 100, y: 100 } });
    expect(after.every(n => n.parentId === undefined)).toBe(true);
  });
});

describe('graph store: connecting from a selection', () => {
  function setup() {
    const b = new GraphBuilder();
    const proxies = [b.add('proxy', { password: 'a', ports: '8401' }), b.add('proxy', { password: 'b', ports: '8402' }), b.add('proxy', { password: 'c', ports: '8403' })];
    const server = b.add('server', { name: 'A', domain: 'a.example.com' });
    const warp = b.add('warp');
    const direct = b.add('direct');
    useGraphStore.getState().setGraph(b.graph());
    return { proxies, server, warp, direct };
  }
  const select = (ids: string[]) => useGraphStore.setState(s => ({ nodes: s.nodes.map(n => ({ ...n, selected: ids.includes(n.id) })) }));
  const wires = () => useGraphStore.getState().edges.map(e => `${e.source}.${e.sourceHandle}->${e.target}`).sort();

  it('connects every selected node of the same kind when dragging from one of them', () => {
    const { proxies, server } = setup();
    select([proxies[0]!.id, proxies[1]!.id]);
    useGraphStore.getState().onConnect({ source: proxies[0]!.id, sourceHandle: 'deploy', target: server.id, targetHandle: 'in' });
    expect(wires()).toEqual([`${proxies[0]!.id}.deploy->${server.id}`, `${proxies[1]!.id}.deploy->${server.id}`]);
  });

  it('connects only the dragged node when it is not part of the selection', () => {
    const { proxies, server } = setup();
    select([proxies[0]!.id, proxies[1]!.id]);
    useGraphStore.getState().onConnect({ source: proxies[2]!.id, sourceHandle: 'deploy', target: server.id, targetHandle: 'in' });
    expect(wires()).toEqual([`${proxies[2]!.id}.deploy->${server.id}`]);
  });

  it('still replaces a node\'s exit rather than adding a second one', () => {
    const { proxies, warp, direct } = setup();
    select([proxies[0]!.id, proxies[1]!.id]);
    useGraphStore.getState().onConnect({ source: proxies[0]!.id, sourceHandle: 'egress', target: warp.id, targetHandle: 'in' });
    useGraphStore.getState().onConnect({ source: proxies[1]!.id, sourceHandle: 'egress', target: direct.id, targetHandle: 'in' });
    expect(wires()).toEqual([`${proxies[0]!.id}.egress->${direct.id}`, `${proxies[1]!.id}.egress->${direct.id}`]);
  });
});

describe('layout tools work on whole groups', () => {
  const setup = () => {
    const b = new GraphBuilder();
    const [a, c, d] = [b.add('proxy', { password: 'a' }), b.add('proxy', { password: 'b' }), b.add('proxy', { password: 'c' })];
    const free = b.add('server', { name: 'A', domain: 'a.example.com' });
    useGraphStore.getState().setGraph(b.graph());
    useGraphStore.setState(s => ({
      nodes: s.nodes.map((n, i) => ({ ...n, measured: { width: 100, height: 50 }, position: { x: [0, 300, 650, 2000][i]!, y: [0, 120, 400, 30][i]! } })),
    }));
    useGraphStore.setState(s => ({ nodes: groupNodes(s.nodes, new Set([a.id, c.id, d.id]), 'frame-1')! }));
    return { ids: [a.id, c.id, d.id], free: free.id };
  };
  const select = (ids: string[]) => useGraphStore.setState(s => ({ nodes: s.nodes.map(n => ({ ...n, selected: ids.includes(n.id) })) }));
  const abs = (id: string) => {
    const nodes = useGraphStore.getState().nodes;
    const n = nodes.find(x => x.id === id)!;
    const parent = nodes.find(x => x.id === n.parentId);
    return { x: n.position.x + (parent?.position.x ?? 0), y: n.position.y + (parent?.position.y ?? 0) };
  };

  const targetIds = () => layoutTargets(useGraphStore.getState().nodes).map(n => n.id).sort();

  it('treats a frame selected on its own as its members', () => {
    const { ids } = setup();
    select(['frame-1']);
    expect(targetIds()).toEqual([...ids].sort());
    select([ids[0]!]);
    expect(targetIds()).toEqual([ids[0]]);
  });

  it('treats a frame as one object when it is selected together with other nodes', () => {
    const { ids, free } = setup();
    select(['frame-1', free]);
    expect(targetIds()).toEqual(['frame-1', free].sort()); // not the three members
    select(['frame-1', ids[0]!]); // the frame plus only its own members is still "the group": tidy its members
    expect(targetIds()).toEqual([...ids].sort());
    select(['frame-1', ids[0]!, free]);
    expect(targetIds()).toEqual(['frame-1', free].sort());
  });

  it('aligns a frame and a free node as two boxes, and the members come along unchanged', () => {
    const { ids, free } = setup();
    const inside = ids.map(id => ({ id, p: useGraphStore.getState().nodes.find(n => n.id === id)!.position }));
    select(['frame-1', free]);
    const frameBefore = useGraphStore.getState().nodes.find(n => n.id === 'frame-1')!;
    const freeBefore = abs(free);
    useGraphStore.getState().align('top');
    const frame = useGraphStore.getState().nodes.find(n => n.id === 'frame-1')!;
    expect(Math.round(abs(free).y)).toBe(Math.round(frame.position.y)); // the free node meets the frame's top edge
    expect(frame.position.y).toBe(Math.min(frameBefore.position.y, freeBefore.y));
    for (const { id, p } of inside) expect(useGraphStore.getState().nodes.find(n => n.id === id)!.position).toEqual(p); // relative positions untouched
  });

  it('aligns every member when only the frame is selected, then re-wraps them', () => {
    const { ids } = setup();
    const before = useGraphStore.getState().nodes.find(n => n.id === 'frame-1')!;
    select(['frame-1']);
    useGraphStore.getState().align('left');
    const xs = ids.map(id => abs(id).x);
    expect(new Set(xs).size).toBe(1); // all on one left edge
    const after = useGraphStore.getState().nodes.find(n => n.id === 'frame-1')!;
    expect(after.width).toBeLessThan(before.width!); // the frame shrank to the aligned members
    expect(fitFramesUnchanged()).toBe(true);
  });

  it('packs a group in a column and leaves nodes outside it where they were', () => {
    const { ids, free } = setup();
    const outside = abs(free);
    select(['frame-1']);
    useGraphStore.getState().align('column');
    const ys = ids.map(id => abs(id).y).sort((p, q) => p - q);
    expect(ys[1]! - ys[0]!).toBe(50 + 24); // height + gap
    expect(abs(free)).toEqual(outside);
  });

  function fitFramesUnchanged() {
    const nodes = useGraphStore.getState().nodes;
    return fitFrames(nodes) === nodes;
  }
});

describe('graph store: menu actions', () => {
  function setup() {
    const b = new GraphBuilder();
    const p1 = b.add('proxy', { password: 'a' });
    const p2 = b.add('proxy', { password: 'b' });
    const s = b.add('server', { name: 'A', domain: 'a.example.com' });
    b.link(p1, 'deploy', s, 'in').link(p2, 'deploy', s, 'in');
    useGraphStore.getState().setGraph(b.graph());
    return { p1, p2, s };
  }

  it('selects only one node, or every node of a kind', () => {
    const { p1, p2, s } = setup();
    useGraphStore.getState().selectOnly(p1.id);
    expect(useGraphStore.getState().nodes.filter(n => n.selected).map(n => n.id)).toEqual([p1.id]);
    useGraphStore.getState().selectKind('proxy');
    expect(useGraphStore.getState().nodes.filter(n => n.selected).map(n => n.id)).toEqual([p1.id, p2.id]);
    expect(useGraphStore.getState().nodes.find(n => n.id === s.id)!.selected).toBe(false);
  });

  it('disconnects a node, removes one wire, and deletes the selection', () => {
    const { p1, p2, s } = setup();
    useGraphStore.getState().removeEdge(`${p1.id}:deploy->${s.id}:in`);
    expect(useGraphStore.getState().edges.map(e => e.source)).toEqual([p2.id]);
    useGraphStore.getState().disconnect(s.id);
    expect(useGraphStore.getState().edges).toEqual([]);
    useGraphStore.getState().selectKind('proxy');
    useGraphStore.getState().deleteSelected();
    expect(useGraphStore.getState().nodes.map(n => n.id)).toEqual([s.id]);
  });
});
