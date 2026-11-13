import type { Graph } from '@/core/index.ts';
import type { CompileResult } from '@/core/index.ts';
import type { ConfigSet, ConfigsRender } from '@/core/configs.ts';

/** Client for the proxygen backend (the Go program): the graph file in ~/.config/proxygen, compilation, jobs. */
export type FileLoad =
  | { kind: 'ok'; path: string; revision: string; graph: Graph }
  | { kind: 'invalid'; path: string; revision: string; error: string }
  | { kind: 'unavailable' };

export async function loadFile(): Promise<FileLoad> {
  try {
    const response = await fetch('/api/state', { cache: 'no-store' });
    if (!response.headers.get('content-type')?.includes('application/json')) return { kind: 'unavailable' };
    const body = await response.json() as { path: string; revision: string; state?: Graph; error?: string };
    if (response.status === 422) return { kind: 'invalid', path: body.path, revision: body.revision, error: body.error ?? 'invalid graph file' };
    if (!response.ok || !body.state) return { kind: 'unavailable' };
    return { kind: 'ok', path: body.path, revision: body.revision, graph: body.state };
  } catch {
    return { kind: 'unavailable' };
  }
}

export type SaveResult = { kind: 'saved'; revision: string; writeError?: string } | { kind: 'conflict'; revision: string } | { kind: 'error'; error: string };

export async function saveFile(graph: Graph, baseRevision: string, allowEmpty = false): Promise<SaveResult> {
  try {
    const response = await fetch('/api/state', {
      method: 'PUT',
      headers: { 'content-type': 'application/json' },
      body: JSON.stringify({ state: graph, baseRevision, allowEmpty }),
    });
    const body = await response.json() as { revision?: string; error?: string; writeError?: string };
    if (response.status === 409) return { kind: 'conflict', revision: body.revision ?? '' };
    if (!response.ok) return { kind: 'error', error: body.error ?? `HTTP ${response.status}` };
    return { kind: 'saved', revision: body.revision ?? '', writeError: body.writeError };
  } catch (error) {
    return { kind: 'error', error: error instanceof Error ? error.message : String(error) };
  }
}

/** Calls back with the file's new revision whenever it changes on disk (including our own writes). */
export function watchFile(onRevision: (revision: string) => void): () => void {
  const source = new EventSource('/api/events');
  source.onmessage = event => onRevision(String(event.data));
  return () => source.close();
}

async function post<T>(path: string, body: unknown): Promise<T> {
  const response = await fetch(path, { method: 'POST', headers: { 'content-type': 'application/json' }, body: typeof body === 'string' ? body : JSON.stringify(body) });
  const data = await response.json() as T & { error?: string };
  if (!response.ok) throw new Error(data.error ?? `HTTP ${response.status}`);
  return data;
}

/** Renders the graph being edited (saved or not): issues, generated files, deployment plans. */
export const compileGraph = (graph: Graph) => post<CompileResult>('/api/compile', graph);

/** Normalises a graph file the user picked: defaults filled, old shapes migrated, or an error saying what is wrong. */
export const importGraph = (text: string) => post<Graph>('/api/parse', text);

export interface WriteOutcome { written: Array<{ nodeId: string; path: string }> }

/** Writes the files of the given output nodes (all with a directory when none are named) for the graph being edited. */
/** Writes every generated file of the graph being edited (server configs and client subscriptions) to one directory; empty is ~/.config/proxygen/out. */
export const generateFiles = (graph: Graph, dir: string) => post<{ dir: string; written: string[] }>('/api/generate', { graph, dir });

export async function writeFiles(graph: Graph, nodeIds: string[]): Promise<WriteOutcome> {
  const response = await fetch('/api/write', { method: 'POST', headers: { 'content-type': 'application/json' }, body: JSON.stringify({ graph, nodeIds }) });
  const body = await response.json() as WriteOutcome & { error?: string; issues?: Array<{ message: string }> };
  if (!response.ok) throw new Error([body.error ?? `HTTP ${response.status}`, ...(body.issues ?? []).map(i => i.message)].join(': '));
  return body;
}

export async function fetchSample(): Promise<Graph> {
  const response = await fetch('/api/sample');
  if (!response.ok) throw new Error(`HTTP ${response.status}`);
  return await response.json() as Graph;
}

export type ConfigsLoad =
  | { kind: 'ok'; path: string; revision: string; set: ConfigSet }
  | { kind: 'invalid'; path: string; revision: string; error: string }
  | { kind: 'unavailable' };

export async function loadConfigs(): Promise<ConfigsLoad> {
  try {
    const response = await fetch('/api/configs', { cache: 'no-store' });
    if (!response.headers.get('content-type')?.includes('application/json')) return { kind: 'unavailable' };
    const body = await response.json() as { path: string; revision: string; state?: ConfigSet; error?: string };
    if (response.status === 422) return { kind: 'invalid', path: body.path, revision: body.revision, error: body.error ?? 'invalid configs file' };
    if (!response.ok || !body.state) return { kind: 'unavailable' };
    return { kind: 'ok', path: body.path, revision: body.revision, set: body.state };
  } catch {
    return { kind: 'unavailable' };
  }
}

export type ConfigsSave = { kind: 'saved'; revision: string } | { kind: 'conflict'; revision: string } | { kind: 'error'; error: string };

export async function saveConfigs(set: ConfigSet, baseRevision: string): Promise<ConfigsSave> {
  try {
    const response = await fetch('/api/configs', {
      method: 'PUT',
      headers: { 'content-type': 'application/json' },
      body: JSON.stringify({ state: set, baseRevision }),
    });
    const body = await response.json() as { revision?: string; error?: string };
    if (response.status === 409) return { kind: 'conflict', revision: body.revision ?? '' };
    if (!response.ok) return { kind: 'error', error: body.error ?? `HTTP ${response.status}` };
    return { kind: 'saved', revision: body.revision ?? '' };
  } catch (error) {
    return { kind: 'error', error: error instanceof Error ? error.message : String(error) };
  }
}

/** Renders the configs as edited (saved or not). `refresh` fetches the links again instead of using what was kept. */
export const compileConfigs = (set: ConfigSet, refresh = false) => post<ConfigsRender>('/api/configs/compile', { state: set, refresh });

/** Renders one template with its defaults, before anything is wired. */
export const previewTemplate = (set: ConfigSet, template: string, refresh = false) => post<ConfigsRender>('/api/configs/preview', { state: set, template, refresh });

/** Renders the configs and writes them to the output directory. */
export const writeConfigs = (set: ConfigSet, refresh = false) => post<{ written: string[] }>('/api/configs/write', { state: set, refresh });
