import type { Graph } from '@/features/graph/model/index.ts';
import type { CompileResult } from '@/features/graph/model/index.ts';
import { loadDocument, post, readJson, saveDocument } from '@/shared/api/client.ts';

/** Client for the graph side of the proxygen backend: the graph file in ~/.config/proxygen, compilation and writing files. */
export type FileLoad =
  | { kind: 'ok'; path: string; revision: string; graph: Graph }
  | { kind: 'invalid'; path: string; revision: string; error: string }
  | { kind: 'unavailable' };

export async function loadFile(): Promise<FileLoad> {
  const result = await loadDocument<Graph>('/api/state', 'graph file');
  return result.kind === 'ok' ? { kind: 'ok', path: result.path, revision: result.revision, graph: result.state } : result;
}

export type SaveResult = { kind: 'saved'; revision: string; writeError?: string } | { kind: 'conflict'; revision: string } | { kind: 'error'; error: string };

export async function saveFile(graph: Graph, baseRevision: string, allowEmpty = false): Promise<SaveResult> {
  const result = await saveDocument<{ revision?: string; error?: string; writeError?: string }>('/api/state', { state: graph, baseRevision, allowEmpty });
  return result.kind === 'saved' ? { kind: 'saved', revision: result.revision, writeError: result.body.writeError } : result;
}

/** Calls back with the file's new revision whenever it changes on disk (including our own writes). */
export function watchFile(onRevision: (revision: string) => void): () => void {
  const source = new EventSource('/api/events');
  source.onmessage = event => onRevision(String(event.data));
  return () => source.close();
}

/** Renders the graph being edited (saved or not): issues, generated files, deployment plans. */
export const compileGraph = (graph: Graph) => post<CompileResult>('/api/compile', graph);

/** Normalises a graph file the user picked: defaults filled, unknown fields dropped, or an error saying what is wrong. */
export const importGraph = (text: string) => post<Graph>('/api/parse', text);

export interface WriteOutcome { written: Array<{ nodeId: string; path: string }> }

/** Writes every generated file of the graph being edited (server configs and client subscriptions) to one directory; empty is ~/.config/proxygen/out. */
export const generateFiles = (graph: Graph, dir: string) => post<{ dir: string; written: string[] }>('/api/generate', { graph, dir });

/** Writes the files of the given output nodes (all with a directory when none are named) for the graph being edited. */
export async function writeFiles(graph: Graph, nodeIds: string[]): Promise<WriteOutcome> {
  const response = await fetch('/api/write', { method: 'POST', headers: { 'content-type': 'application/json' }, body: JSON.stringify({ graph, nodeIds }) });
  const body = await readJson<WriteOutcome & { error?: string; issues?: Array<{ message: string }> }>(response);
  if (!response.ok) throw new Error([body?.error ?? `HTTP ${response.status}`, ...(body?.issues ?? []).map(i => i.message)].join(': '));
  if (!body) throw new Error('Invalid JSON response');
  return body;
}

/** A random credential from the backend: a UUID (`uuid`), or a key for a shadowsocks cipher (the cipher's name). */
export async function secret(kind: string): Promise<string> {
  const response = await fetch(`/api/secret?kind=${encodeURIComponent(kind)}`);
  const body = await readJson<{ value?: string; error?: string }>(response);
  if (!response.ok || body?.value === undefined) throw new Error(body?.error ?? `HTTP ${response.status}`);
  return body.value;
}

export async function fetchSample(): Promise<Graph> {
  const response = await fetch('/api/sample');
  if (!response.ok) throw new Error(`HTTP ${response.status}`);
  const data = await readJson<Graph>(response);
  if (!data) throw new Error('Invalid JSON response');
  return data;
}
