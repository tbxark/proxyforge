import { describe, expect, it } from 'vitest';
import { GraphBuilder } from '@/features/graph/test-builder.ts';
import { fromGraph, useGraphStore } from './graph.ts';

describe('loading a graph file', () => {
  it('draws a wire that names a connection point that does not exist, instead of failing', () => {
    const b = new GraphBuilder();
    const proxy = b.add('proxy', { password: 'x' });
    const server = b.add('server', { name: 'A', domain: 'a.example.com' });
    const graph = b.graph();
    graph.edges.push({ id: 'typo', source: proxy.id, sourceHandle: 'deploi', target: server.id, targetHandle: 'in' });
    graph.edges.push({ id: 'blank', source: proxy.id, sourceHandle: '', target: server.id, targetHandle: 'in' });
    const { edges } = fromGraph(graph);
    expect(edges.map(e => e.id)).toEqual(['typo', 'blank']);
  });
});

describe('editing a split', () => {
  it('keeps its wires when a rule changes, and drops them when the mode changes', () => {
    const b = new GraphBuilder();
    const split = b.add('split', { mode: 'port', rules: ['443'] });
    const sub = b.add('subscription', { group: 'a' });
    b.link(split, 'port:443', sub, 'in');
    useGraphStore.getState().setGraph(b.graph());

    useGraphStore.getState().updateData(split.id, { rules: ['443', '8000-8999'] });
    expect(useGraphStore.getState().edges.map(e => e.sourceHandle)).toEqual(['port:443']);

    useGraphStore.getState().updateData(split.id, { rules: ['8000-8999'] });
    expect(useGraphStore.getState().edges).toEqual([]);

    useGraphStore.getState().updateData(split.id, { mode: 'protocol' });
    expect(useGraphStore.getState().edges).toEqual([]);
  });
});
