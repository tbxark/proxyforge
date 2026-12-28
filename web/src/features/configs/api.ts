import { importDocument } from '@/shared/lib/files.ts';
import type { ConfigSet, ConfigsRender } from '@/features/configs/model.ts';
import { loadDocument, post, saveDocument } from '@/shared/api/client.ts';

/** Client for the configs side of the proxygen backend: the configs file (templates and canvas), rendering and writing. */
export type ConfigsLoad =
  | { kind: 'ok'; path: string; revision: string; set: ConfigSet }
  | { kind: 'invalid'; path: string; revision: string; error: string }
  | { kind: 'unavailable' };

export async function loadConfigs(): Promise<ConfigsLoad> {
  const result = await loadDocument<ConfigSet>('/api/configs', 'configs file');
  return result.kind === 'ok' ? { kind: 'ok', path: result.path, revision: result.revision, set: result.state } : result;
}

export type ConfigsSave = { kind: 'saved'; revision: string } | { kind: 'conflict'; revision: string } | { kind: 'error'; error: string };

export async function saveConfigs(set: ConfigSet, baseRevision: string, allowEmpty = false): Promise<ConfigsSave> {
  const result = await saveDocument<{ revision?: string; error?: string }>('/api/configs', { state: set, baseRevision, allowEmpty });
  return result.kind === 'saved' ? { kind: 'saved', revision: result.revision } : result;
}

/** Renders the configs as edited (saved or not). `refresh` fetches the links again instead of using what was kept. */
export const compileConfigs = (set: ConfigSet, refresh = false) => post<ConfigsRender>('/api/configs/compile', { state: set, refresh });

/** Normalises a configs file the user picked: defaults filled, unknown fields dropped, or an error saying what is wrong. */
export const parseImportedConfigs = (file: File) => importDocument<ConfigSet>('/api/configs/parse', file);

/** Renders one template with its defaults, before anything is wired. */
export const previewTemplate = (set: ConfigSet, template: string, refresh = false) => post<ConfigsRender>('/api/configs/preview', { state: set, template, refresh });

/** Renders the configs and writes them to the output directory. */
export const writeConfigs = (set: ConfigSet, refresh = false) => post<{ written: string[] }>('/api/configs/write', { state: set, refresh });

/** Calls back with the configs file's new revision whenever it changes on disk. */
export function watchConfigsFile(onRevision: (revision: string) => void): () => void {
  const source = new EventSource('/api/configs/events');
  source.onmessage = event => onRevision(String(event.data));
  return () => source.close();
}
