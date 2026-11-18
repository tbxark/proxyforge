import { useReactFlow } from '@xyflow/react';
import { AlertTriangle, CheckCircle2, Copy, Download, HardDriveDownload, Info, Rss, Server, ShieldCheck } from 'lucide-react';
import { useMemo, useState } from 'react';
import { useShallow } from 'zustand/react/shallow';
import { toast } from 'sonner';
import { Button } from '@/shared/ui/button';
import { Field } from '@/shared/ui/fields';
import { Input } from '@/shared/ui/input';
import { downloadBlob } from '@/shared/lib/files.ts';
import { createZip } from '@/shared/lib/zip.ts';
import { useResultStore } from '@/features/graph/store/result.ts';
import { NODE_META } from '@/features/graph/nodes/nodes.tsx';
import type { NodeKind } from '@/features/graph/model/index.ts';
import { toGraph, useGraphStore } from '@/features/graph/store/graph.ts';
import { useUiStore } from '@/features/graph/store/ui.ts';
import { generateFiles, writeFiles } from '@/features/graph/api.ts';
import { describeFiles } from '@/features/graph/files-view.ts';
import type { FilesView } from '@/features/graph/files-view.ts';
import { cn } from '@/shared/lib/utils';
import { motionMs } from '@/shared/lib/motion';

/** The generated files, what they are for, and where each one also goes on disk. */
export function FilesPanel() {
  const result = useResultStore(s => s.result);
  const serverNames = useGraphStore(useShallow(s => s.nodes.filter(n => n.type === 'server').map(n => (n.data as { name?: string }).name ?? '')));
  const showTab = useUiStore(s => s.showTab);
  const [selected, setSelected] = useState('');
  // One directory for everything; remembered by the browser, so it does not have to be typed on every node.
  const [outDir, setOutDirState] = useState(() => localStorage.getItem('proxygen.outDir') ?? '');
  const setOutDir = (dir: string) => {
    setOutDirState(dir);
    localStorage.setItem('proxygen.outDir', dir);
  };
  const writeEverything = async () => {
    try {
      const { nodes, edges } = useGraphStore.getState();
      const { dir, written } = await generateFiles(toGraph(nodes, edges), outDir.trim());
      toast.success(`Wrote ${written.length} file${written.length === 1 ? '' : 's'}`, { description: dir });
    } catch (error) {
      toast.error(`Write failed: ${error instanceof Error ? error.message : String(error)}`);
    }
  };
  const file = result.files.find(f => f.path === selected) ?? result.files[0];
  const errors = result.issues.filter(i => i.level === 'error');
  const view = useMemo(() => describeFiles(result, serverNames), [result, serverNames]);
  const writeAll = async () => {
    try {
      const { nodes, edges } = useGraphStore.getState();
      const { written } = await writeFiles(toGraph(nodes, edges), []);
      toast.success(`Wrote ${written.length} file${written.length === 1 ? '' : 's'}`, { description: written[0]?.path.replace(/\/[^/]*$/, '') });
    } catch (error) {
      toast.error(`Write failed: ${error instanceof Error ? error.message : String(error)}`);
    }
  };

  return (
    <div className="flex min-h-0 flex-1 flex-col gap-2.5 overflow-y-auto p-4">
      {errors.length > 0 && (
        <p className="flex flex-wrap items-center gap-2 rounded-lg bg-red-500/10 px-3 py-2 text-xs text-red-300">
          There are errors, so no files were generated.
          <Button size="xs" variant="outline" onClick={() => showTab('issues')}>View issues</Button>
        </p>
      )}
      {result.files.length === 0 && errors.length === 0 && <p className="text-xs text-muted-foreground">Connect proxy nodes to a server (servers generate their own sing-box config by default), then connect the server to a “Client subscription” to generate client files.</p>}
      {file && (
        <>
          <FileList view={view} current={file.path} onPick={setSelected} />
          <div className="flex items-center gap-2">
            <span className="min-w-0 flex-1 truncate font-mono text-[11px] text-muted-foreground" title={file.path}>{file.path}</span>
            <Button variant="outline" size="icon-sm" title="Copy" onClick={() => { void navigator.clipboard.writeText(file.content); toast.success('Copied'); }}><Copy /></Button>
            <Button variant="outline" size="icon-sm" title="Download this file" onClick={() => downloadBlob(file.path.split('/').pop() ?? 'file', file.content)}><Download /></Button>
          </div>
          <pre className="max-h-[50vh] min-h-40 overflow-auto rounded-lg border bg-card p-3 font-mono text-[11px] leading-relaxed">{file.content}</pre>
          <div className="flex items-end gap-2">
            <Field className="min-w-0 flex-1" label="Output directory" hint="Blank uses ~/.config/proxygen/out. ~ is your home; relative paths start there.">
              <Input className="font-mono" value={outDir} spellCheck={false} placeholder="~/.config/proxygen/out" onChange={e => setOutDir(e.target.value)} />
            </Field>
            <Button size="sm" onClick={() => void writeEverything()} title="Write all files above (server configs, client subscriptions and proxies) to this directory. The files contain passwords."><HardDriveDownload />Write all ({result.files.length})</Button>
          </div>
          <div className="flex flex-wrap items-center gap-2">
            {result.writes.length > 0 && (
              <Button size="sm" variant="outline" onClick={() => void writeAll()} title={`Write to each node's output directory (${result.writes.length} files)`}><HardDriveDownload />Write to node directories ({result.writes.length})</Button>
            )}
            <Button variant="secondary" size="sm" onClick={() => downloadBlob('proxy-config.zip', createZip(result.files), 'application/zip')}>
              <Download />Download all (zip)
            </Button>
            {result.writes.length === 0 && <span className="text-[11px] text-muted-foreground">To write to different directories per node, set “Output directory” on a server, subscription or proxy node.</span>}
          </div>
          <p className="text-[11px] text-muted-foreground">Deploy from the Deploy tab: each server has its own button. Use “Preview” first to see differences from the live config.</p>
        </>
      )}
    </div>
  );
}

/** Every problem in the graph; clicking one centres the canvas on its node. */
export function IssuesPanel() {
  const result = useResultStore(s => s.result);
  const nodes = useGraphStore(s => s.nodes);
  const { fitView } = useReactFlow();

  const nodeTitle = (id?: string) => {
    const node = nodes.find(n => n.id === id);
    if (!node) return '';
    const label = NODE_META[node.type as NodeKind]?.label ?? node.type;
    const data = node.data as { name?: string; group?: string; title?: string; protocol?: string; ports?: string };
    const detail = data.name || data.group || data.title || (node.type === 'proxy' && data.protocol ? `${data.protocol}${data.ports ? ` :${data.ports}` : ''}` : '');
    return `${label}${detail ? ` · ${detail}` : ''}`;
  };

  return (
    <div className="min-h-0 flex-1 overflow-y-auto p-4">
      {result.issues.length === 0
        ? <p className="flex items-center gap-1.5 text-xs text-emerald-400"><CheckCircle2 className="size-4" />No issues</p>
        : (
            <ul className="flex flex-col gap-1.5">
              {result.issues.map((issue, index) => (
                <li key={index}>
                  <button
                    type="button"
                    disabled={!issue.nodeId}
                    onClick={() => {
                      if (!issue.nodeId) return;
                      useGraphStore.getState().selectOnly(issue.nodeId);
                      void fitView({ nodes: [{ id: issue.nodeId }], duration: motionMs(400), maxZoom: 1, padding: 0.6 });
                    }}
                    className="flex w-full cursor-pointer items-start gap-2 rounded-lg border bg-card px-3 py-2 text-left text-xs transition-colors hover:bg-accent disabled:cursor-default"
                  >
                    {issue.level === 'error' ? <AlertTriangle className="mt-0.5 size-3.5 shrink-0 text-red-400" /> : <Info className="mt-0.5 size-3.5 shrink-0 text-amber-400" />}
                    <span className="min-w-0">
                      <span className="block text-foreground">{issue.message}</span>
                      {issue.nodeId && <span className="block text-[11px] text-muted-foreground">{nodeTitle(issue.nodeId)}</span>}
                    </span>
                  </button>
                </li>
              ))}
            </ul>
          )}
    </div>
  );
}

/** The generated files, grouped by what they are for: servers, subscriptions and proxies, with where each is also written on disk. */
function FileList({ view, current, onPick }: { view: FilesView; current: string; onPick: (path: string) => void }) {
  const row = (label: string, files: FilesView['servers'][number]['files'], icon: React.ReactNode) => (
    <li key={label} className="flex flex-col gap-1 px-2.5 py-1.5">
      <div className="flex items-center gap-1.5 text-xs font-medium">{icon}{label}</div>
      <div className="flex flex-wrap gap-1.5 pl-5">
        {files.map(f => (
          <button
            key={f.path}
            type="button"
            onClick={() => onPick(f.path)}
            title={f.dest ? `Also written to ${f.dest}` : f.path}
            className={cn('cursor-pointer rounded-md border px-2 py-0.5 font-mono text-[11px] transition-colors', f.path === current ? 'border-primary/60 bg-primary/15 text-foreground' : 'border-input text-muted-foreground hover:bg-accent')}
          >
            {f.format}{f.dest && <span className="ml-1 text-emerald-400">↳</span>}
          </button>
        ))}
      </div>
    </li>
  );
  return (
    <ul className="max-h-44 shrink-0 divide-y divide-border/50 overflow-auto rounded-lg border bg-card">
      {view.servers.map(g => row(g.label, g.files, <Server className="size-3.5 text-violet-300" />))}
      {view.subscriptions.map(g => row(g.label, g.files, <Rss className="size-3.5 text-emerald-300" />))}
      {view.proxies.map(g => row(g.label, g.files, <ShieldCheck className="size-3.5 text-sky-300" />))}
      {view.other.length > 0 && row('Other', view.other, null)}
    </ul>
  );
}
