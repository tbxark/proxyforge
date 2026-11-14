import type { CompileResult } from '@/features/graph/model/index.ts';
import { slug } from '@/features/graph/model/index.ts';

export interface FileRef {
  path: string;
  /** `sing-box`, `Clash`, `Surge` for subscriptions; the config's file name for servers. */
  format: string;
  /** Where the file is also written on disk (the directory as typed + the name), if its node has a directory. */
  dest?: string;
}

export interface FileGroup {
  label: string;
  files: FileRef[];
}

export interface FilesView {
  servers: FileGroup[];
  subscriptions: FileGroup[];
  /** One group per proxy node that writes its client nodes (`proxy/<format>/<name>`). */
  proxies: FileGroup[];
  other: FileRef[];
}

const FORMATS: Record<string, string> = { 'sing-box': 'sing-box', clash: 'Clash', surge: 'Surge' };

/** Groups the generated files by what they are for: one group per server, one per subscription and one per proxy (each with a file per format). */
export function describeFiles(result: CompileResult, serverNames: string[]): FilesView {
  const dest = (path: string) => {
    const write = result.writes.find(w => w.source === path);
    return write ? `${write.dir.replace(/\/$/, '')}/${write.name}` : undefined;
  };
  const view: FilesView = { servers: [], subscriptions: [], proxies: [], other: [] };
  const group = (list: FileGroup[], label: string) => {
    let found = list.find(g => g.label === label);
    if (!found) list.push(found = { label, files: [] });
    return found;
  };
  for (const file of result.files) {
    const parts = file.path.split('/');
    if (parts[0] === 'server' && parts.length >= 3) {
      const name = serverNames.find(n => slug(n) === parts[1]) ?? parts[1]!;
      group(view.servers, name).files.push({ path: file.path, format: parts.at(-1)!, dest: dest(file.path) });
    } else if (parts[0] === 'client' && parts.length === 3) {
      const label = parts[2]!.replace(/\.[^.]+$/, '');
      group(view.subscriptions, label).files.push({ path: file.path, format: FORMATS[parts[1]!] ?? parts[1]!, dest: dest(file.path) });
    } else if (parts[0] === 'proxy' && parts.length === 3) {
      const label = parts[2]!.replace(/\.[^.]+$/, '');
      group(view.proxies, label).files.push({ path: file.path, format: FORMATS[parts[1]!] ?? parts[1]!, dest: dest(file.path) });
    } else view.other.push({ path: file.path, format: file.path, dest: dest(file.path) });
  }
  return view;
}
