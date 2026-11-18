import { useEffect, useMemo, useRef, useState } from 'react';
import { toast } from 'sonner';
import { loadFile, saveFile, watchFile } from '@/features/graph/api.ts';
import type { SaveResult } from '@/features/graph/api.ts';
import { emptyGraph } from '@/features/graph/model/index.ts';
import type { Graph } from '@/features/graph/model/index.ts';
import { toGraph, useGraphStore } from './graph.ts';
import { resetHistory } from './history.ts';

export type Backend = { kind: 'loading' } | { kind: 'offline' } | { kind: 'file'; path: string };
export type SyncState = 'saved' | 'saving' | 'conflict' | 'invalid' | 'error';

const snapshot = () => {
  const { nodes, edges } = useGraphStore.getState();
  return JSON.stringify(toGraph(nodes, edges));
};

/**
 * Keeps the canvas and the graph file (~/.config/proxygen/graph.json, owned by the Go backend) in step, and reflects
 * edits made elsewhere (an editor, git, the CLI). Without the backend there is nothing to save to: `offline`.
 */
export function useSync() {
  const [backend, setBackend] = useState<Backend>({ kind: 'loading' });
  const [sync, setSync] = useState<SyncState>('saved');
  const [detail, setDetail] = useState('');
  /** Bumped whenever a whole graph is loaded, so the canvas can re-fit its view. */
  const [loadId, setLoadId] = useState(0);
  const [attempt, setAttempt] = useState(0);
  const revision = useRef('missing');
  const synced = useRef('');
  const emptyOnPurpose = useRef(false);
  const nodes = useGraphStore(s => s.nodes);
  const edges = useGraphStore(s => s.edges);
  const json = useMemo(() => JSON.stringify(toGraph(nodes, edges)), [nodes, edges]);

  const adopt = (graph: Graph, newRevision: string) => {
    useGraphStore.getState().setGraph(graph);
    resetHistory(); // what is on disk is the new starting point; undo must not step back into a different file
    revision.current = newRevision;
    synced.current = snapshot();
    setSync('saved');
    setDetail('');
    setLoadId(n => n + 1);
  };

  useEffect(() => {
    let cancelled = false;
    loadFile().then((result) => {
      if (cancelled) return;
      if (result.kind === 'ok') {
        adopt(result.graph, result.revision);
        setBackend({ kind: 'file', path: result.path });
      } else if (result.kind === 'invalid') {
        revision.current = result.revision;
        synced.current = snapshot(); // nothing edited yet, so a later fix on disk reloads cleanly
        setBackend({ kind: 'file', path: result.path });
        setSync('invalid');
        setDetail(result.error);
      } else {
        setBackend({ kind: 'offline' });
      }
    });
    return () => { cancelled = true; };
  }, [attempt]);

  // While the backend is unreachable (it was not started yet, or restarted), keep trying.
  useEffect(() => {
    if (backend.kind !== 'offline') return;
    const timer = setTimeout(() => setAttempt(n => n + 1), 2000);
    return () => clearTimeout(timer);
  }, [backend, attempt]);

  const reloadFromDisk = async () => {
    const result = await loadFile();
    if (result.kind === 'ok') adopt(result.graph, result.revision);
    else if (result.kind === 'invalid') {
      revision.current = result.revision;
      setSync('invalid');
      setDetail(result.error);
    }
  };

  // Pick up edits made outside the UI (an editor, git, the CLI) unless there are unsaved changes here.
  const latest = useRef({ reloadFromDisk });
  latest.current = { reloadFromDisk };
  useEffect(() => {
    if (backend.kind !== 'file') return;
    return watchFile((newRevision) => {
      if (newRevision === revision.current) return; // our own write
      if (snapshot() !== synced.current) {
        setSync('conflict');
        return;
      }
      void latest.current.reloadFromDisk();
    });
  }, [backend.kind]);

  // Writing is serialised: a second save started while one is in flight would carry the old revision and be refused as a
  // conflict, so it waits and then saves whatever the canvas holds by then.
  const inflight = useRef(false);
  const blocked = backend.kind !== 'file' || sync === 'invalid' || sync === 'conflict';
  const persist = async (): Promise<SaveResult | undefined> => {
    const text = snapshot();
    if (text === synced.current) return { kind: 'saved', revision: revision.current };
    if (inflight.current) return undefined; // the follow-up below picks up whatever the canvas holds once this write ends
    inflight.current = true;
    setSync('saving');
    const result = await saveFile(JSON.parse(text) as Graph, revision.current, emptyOnPurpose.current);
    inflight.current = false;
    emptyOnPurpose.current = false;
    if (result.kind === 'saved') {
      revision.current = result.revision;
      synced.current = text;
      if (result.writeError) toast.error(`Failed to write files: ${result.writeError}`);
      // The canvas moved on during the write. The edit effect may not re-run for that (e.g. it was reverted to the
      // previously saved state mid-flight), so follow up here rather than waiting on it, or "Saving…" would stick.
      if (snapshot() === text) setSync('saved');
      else void persist();
    } else if (result.kind === 'conflict') setSync('conflict');
    else {
      setSync('error');
      setDetail(result.error);
    }
    return result;
  };
  const latestPersist = useRef(persist);
  latestPersist.current = persist;

  // File mode: write through to disk after a short pause, but never over a file that is invalid or was changed underneath us.
  useEffect(() => {
    if (blocked) return;
    if (json === synced.current) {
      // Edited and then reverted before the write started: nothing is pending any more.
      if (!inflight.current) setSync('saved');
      return;
    }
    setSync('saving');
    const timer = setTimeout(() => void latestPersist.current(), 400);
    return () => clearTimeout(timer);
  }, [json, blocked]);

  return {
    backend,
    sync,
    detail,
    loadId,
    reloadFromDisk,
    /** Ctrl/Cmd+S: save right now instead of waiting for the pause, and say how it went. */
    saveNow: async () => {
      if (backend.kind !== 'file') return void toast.error('Not connected to the backend; cannot save');
      if (sync === 'invalid') return void toast.error('The graph file on disk cannot be parsed; saving is paused. Resolve the banner at the top first.');
      if (sync === 'conflict') return void toast.error('The graph file changed on disk: choose which version to keep at the top first.');
      const result = await latestPersist.current();
      if (result === undefined || result.kind === 'saved') toast.success('Saved');
      else if (result.kind === 'conflict') toast.error('Save rejected: the file changed on disk');
      else toast.error(`Save failed: ${result.error}`);
    },
    /** Keep the UI's version and write it over whatever is on disk. */
    overwrite: async () => {
      const current = await loadFile();
      if (current.kind !== 'unavailable') revision.current = current.revision;
      synced.current = '';
      if (useGraphStore.getState().nodes.length === 0) emptyOnPurpose.current = true;
      setSync('saved');
      await latestPersist.current();
    },
    /** Replace the whole canvas (import, example, clear). Saved by the normal autosave. */
    replaceGraph: (graph: Graph) => {
      useGraphStore.getState().setGraph(graph);
      setLoadId(n => n + 1);
    },
    clear: () => {
      emptyOnPurpose.current = true; // the one case where an empty graph may replace a non-empty file
      useGraphStore.getState().setGraph(emptyGraph());
      setLoadId(n => n + 1);
    },
  };
}
