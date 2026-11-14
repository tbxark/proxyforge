import { describe, expect, it } from 'vitest';
import { GraphBuilder } from '@/features/graph/test-builder.ts';
import { fromGraph } from './graph.ts';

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
