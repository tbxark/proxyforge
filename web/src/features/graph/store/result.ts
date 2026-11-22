import { create } from 'zustand';
import type { CompileResult, Graph, Issue } from '@/features/graph/model/index.ts';
import { compileGraph } from '@/features/graph/api.ts';

interface ResultState {
  result: CompileResult;
  /** Issues grouped by canvas node, for highlighting. */
  byNode: Map<string, Issue[]>;
  /** The backend could not be reached, so `result` may be out of date. */
  stale: boolean;
  update: (graph: Graph) => void;
}

const EMPTY: CompileResult = { issues: [], files: [], nodes: [], deployments: [], publicPorts: [], relays: [], hubs: [], splits: [], writes: [] };

let latest = 0;

/** The backend compiles (the generation logic lives in Go); only the newest answer is kept, so a slow reply never overwrites a newer one. */
export const useResultStore = create<ResultState>(set => ({
  result: EMPTY,
  byNode: new Map(),
  stale: false,
  update: (graph) => {
    const ticket = ++latest;
    compileGraph(graph).then((result) => {
      if (ticket !== latest) return;
      const byNode = new Map<string, Issue[]>();
      for (const issue of result.issues) {
        if (!issue.nodeId) continue;
        byNode.set(issue.nodeId, [...(byNode.get(issue.nodeId) ?? []), issue]);
      }
      set({ result, byNode, stale: false });
    }, () => {
      if (ticket === latest) set({ stale: true });
    });
  },
}));
