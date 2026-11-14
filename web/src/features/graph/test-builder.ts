// A small helper for building graphs in tests.
import type { Graph, GraphEdge, GraphNode, NodeDataMap, NodeKind } from '@/features/graph/model/index.ts';
import { defaultData } from '@/features/graph/model/index.ts';

export class GraphBuilder {
  nodes: GraphNode[] = [];
  edges: GraphEdge[] = [];

  add<K extends NodeKind>(kind: K, data: Partial<NodeDataMap[K]> = {}, id?: string): GraphNode<K> {
    const node = { id: id ?? `${kind}-${this.nodes.length + 1}`, type: kind, position: { x: 0, y: 0 }, data: { ...defaultData(kind), ...data } } as GraphNode<K>;
    this.nodes.push(node);
    return node;
  }

  link(source: GraphNode, sourceHandle: string, target: GraphNode, targetHandle: string): this {
    this.edges.push({ id: `${source.id}:${sourceHandle}->${target.id}:${targetHandle}`, source: source.id, sourceHandle, target: target.id, targetHandle });
    return this;
  }

  graph(): Graph {
    return { version: 2, nodes: this.nodes, edges: this.edges };
  }
}
