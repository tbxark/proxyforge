import { useReactFlow } from '@xyflow/react';
import { AlertTriangle, CheckCircle2, ChevronRight, Circle, FileDiff, Loader2, MinusCircle, Rocket, Shield, Undo2, XCircle } from 'lucide-react';
import { useEffect, useMemo, useState } from 'react';
import { Badge } from '@/shared/ui/badge';
import { Button } from '@/shared/ui/button';
import { Input } from '@/shared/ui/input';
import { Switch } from '@/shared/ui/switch';
import { summarizeJob } from '@/features/deploy/job-view.ts';
import type { ServerView, Status, StepView } from '@/features/deploy/job-view.ts';
import type { ProbeSummary } from '@/features/deploy/types.ts';
import { cn } from '@/shared/lib/utils';
import { motionMs } from '@/shared/lib/motion';
import { useGraphStore } from '@/features/graph/store/graph.ts';
import { useJobStore } from '@/features/deploy/store.ts';
import { useResultStore } from '@/features/graph/store/result.ts';
import { useUiStore } from '@/features/graph/store/ui.ts';

const STEP_LABEL: Record<string, string> = {
  preflight: 'Preflight',
  diff: 'Diff vs live config',
  'firewall-plan': 'Firewall changes',
  'firewall-open': 'Open ports (ufw)',
  upload: 'Upload config',
  check: 'Validate config',
  apply: 'Apply and restart',
  health: 'Health check',
  version: 'Version',
  rollback: 'Rollback',
  'firewall-prune': 'Prune ports (ufw)',
  error: 'Error',
};

const JOB_TITLE: Record<string, string> = { deploy: 'Deploy progress', rollback: 'Rollback progress', firewall: 'Firewall', plan: 'Change preview (read-only, no servers changed)' };

function StatusIcon({ status, className }: { status: Status; className?: string }) {
  const cls = cn('size-3.5 shrink-0', className);
  if (status === 'running') return <Loader2 className={cn(cls, 'animate-spin text-sky-400')} />;
  if (status === 'ok') return <CheckCircle2 className={cn(cls, 'text-emerald-400')} />;
  if (status === 'failed') return <XCircle className={cn(cls, 'text-red-400')} />;
  if (status === 'skipped') return <MinusCircle className={cn(cls, 'text-muted-foreground/70')} />;
  return <Circle className={cn(cls, 'text-muted-foreground/50')} />;
}

/** A unified diff with the added and removed lines coloured. */
function DiffView({ text }: { text: string }) {
  return (
    <pre className="max-h-64 overflow-auto rounded-md border bg-card p-2 font-mono text-[11px] leading-relaxed">
      {text.split('\n').map((line, index) => (
        <div key={index} className={cn('whitespace-pre-wrap', line.startsWith('+') && 'bg-emerald-500/10 text-emerald-300', line.startsWith('-') && 'bg-red-500/10 text-red-300', line.startsWith('@@') && 'text-sky-300')}>{line || ' '}</div>
      ))}
    </pre>
  );
}

function Step({ step }: { step: StepView }) {
  const lines = (step.detail ?? '').split('\n');
  const long = lines.length > 1 || (step.detail?.length ?? 0) > 70;
  const isDiff = step.step === 'diff';
  const open = step.status === 'failed' || (isDiff && lines.length > 1);
  return (
    <li className="flex flex-col gap-1 py-1 animate-in fade-in-0 duration-150 ease-out">
      <div className="flex items-start gap-2 text-xs">
        <StatusIcon status={step.status} className="mt-0.5" />
        <span className={cn('shrink-0', step.status === 'pending' && 'text-muted-foreground')}>
          {step.target && <span className="text-muted-foreground">{step.target} · </span>}
          {STEP_LABEL[step.step] ?? step.step}
        </span>
        {step.detail && !long && <span className="min-w-0 truncate font-mono text-[11px] text-muted-foreground" title={step.detail}>{step.detail}</span>}
      </div>
      {step.detail && long && (
        <details open={open} className="ml-[22px]">
          <summary className="cursor-pointer truncate text-[11px] text-muted-foreground select-none">{lines[0]}</summary>
          {isDiff
            ? <DiffView text={lines.slice(1).join('\n')} />
            : <pre className={cn('mt-1 max-h-52 overflow-auto rounded-md border p-2 font-mono text-[11px] leading-relaxed whitespace-pre-wrap', open ? 'border-red-500/30 bg-red-500/5 text-red-200' : 'bg-card')}>{step.detail}</pre>}
        </details>
      )}
    </li>
  );
}

function ServerCard({ server }: { server: ServerView }) {
  return (
    <div className={cn('rounded-xl border bg-card animate-in fade-in-0 duration-200 ease-out', server.status === 'failed' && 'border-red-500/40', server.status === 'ok' && 'border-emerald-500/30')}>
      <div className="flex items-center gap-2 border-b px-3 py-2">
        <StatusIcon status={server.status} className="size-4" />
        <span className="text-sm font-semibold">{server.server}</span>
        <Badge variant="outline" className="font-mono">ssh {server.ssh}</Badge>
      </div>
      <ul className="divide-y divide-border/50 px-3 py-1">
        {server.steps.length === 0 && <li className="py-2 text-xs text-muted-foreground">{server.status === 'pending' ? 'Waiting…' : '…'}</li>}
        {server.steps.map(step => <Step key={step.key} step={step} />)}
      </ul>
    </div>
  );
}

function Option({ label, hint, checked, onChange, warn }: { label: string; hint?: string; checked: boolean; onChange: (value: boolean) => void; warn?: boolean }) {
  return (
    <label className="flex items-start justify-between gap-3">
      <span className="flex flex-col gap-0.5">
        <span className={cn('text-xs', warn && checked && 'text-amber-300')}>{label}</span>
        {hint && <span className="text-[11px] leading-snug text-muted-foreground">{hint}</span>}
      </span>
      <Switch checked={checked} onCheckedChange={onChange} className="mt-0.5" />
    </label>
  );
}

type Action = 'deploy' | 'rollback' | 'firewall';

export function DeployPanel({ canDeploy, reason }: { canDeploy: boolean; reason: string }) {
  const result = useResultStore(s => s.result);
  const { events, running, error, kind, start, clear } = useJobStore();
  const request = useUiStore(s => s.request);
  const consumeRequest = useUiStore(s => s.consumeRequest);
  const showTab = useUiStore(s => s.showTab);
  const { fitView } = useReactFlow();
  const view = useMemo(() => summarizeJob(events), [events]);
  const errors = result.issues.filter(i => i.level === 'error');
  const deployable = result.deployments;
  // Servers that are generated but have no ssh alias: they can be copied by hand, not deployed from here.
  const manual = result.publicPorts.filter(p => !deployable.some(d => d.server === p.server));

  const [checked, setChecked] = useState<string[]>([]);
  const [pending, setPending] = useState<{ kind: Action; servers: string[] } | null>(null);
  const [firewall, setFirewall] = useState(true);
  const [prune, setPrune] = useState(false);
  const [test, setTest] = useState(true);
  const [notice, setNotice] = useState('');
  // Held in this component's state only: never saved to the graph or local storage, gone on reload.
  const [sudoPassword, setSudoPassword] = useState('');
  const sudoServers = deployable.filter(d => d.sudo).map(d => d.server);

  const known = (names: string[]) => names.filter(n => deployable.some(d => d.server === n));
  const selected = known(checked);
  const blocked = !canDeploy ? reason : errors.length > 0 ? `Graph has ${errors.length} error(s); fix them before deploying` : '';
  const busy = running || blocked !== '';

  // Something elsewhere (a server node, the canvas menu) asked to deploy particular servers: show it for confirmation.
  useEffect(() => {
    if (!request) return;
    const servers = known(request.servers);
    if (servers.length === 0) {
      setNotice(`${request.servers.join(', ')} cannot be deployed right now: set an SSH alias and turn on “Generate server config”.`);
    } else {
      setNotice('');
      setChecked(servers);
      setPending({ kind: request.kind, servers });
    }
    consumeRequest();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [request]);

  const options = { firewall, pruneUnmanaged: prune, test };
  const run = (action: Action | 'plan', servers: string[], extra?: { dryRun?: boolean }) => {
    setPending(null);
    setNotice('');
    void start(action, { ...options, ...extra, servers }, sudoPassword);
  };
  const toggle = (name: string) => setChecked(current => (current.includes(name) ? current.filter(n => n !== name) : [...current, name]));
  const focus = (name: string) => {
    const node = useGraphStore.getState().nodes.find(n => n.type === 'server' && (n.data as { name?: string }).name === name);
    if (node) void fitView({ nodes: [{ id: node.id }], duration: motionMs(400), maxZoom: 1, padding: 0.6 });
  };
  const statusOf = (name: string): Status | undefined => (view.servers.length > 0 ? view.servers.find(s => s.server === name)?.status : undefined);
  const hasJob = view.servers.length > 0 || error !== '';

  return (
    <div className="flex min-h-0 flex-1 flex-col gap-3 overflow-auto px-4 py-4">
      {blocked && (
        <p className="flex flex-wrap items-center gap-2 rounded-lg border border-amber-500/30 bg-amber-500/10 px-3 py-2 text-xs text-amber-200">
          {blocked}
          {canDeploy && errors.length > 0 && <Button size="xs" variant="outline" onClick={() => showTab('issues')}>View issues</Button>}
        </p>
      )}
      {notice && <p className="rounded-lg border border-amber-500/30 bg-amber-500/10 px-3 py-2 text-xs text-amber-200">{notice}</p>}

      <div className="rounded-xl border bg-card">
        <div className="flex items-start justify-between gap-2 border-b px-3 py-2">
          <div className="flex min-w-0 flex-col gap-0.5">
            <span className="text-xs font-semibold">Servers · {deployable.length}</span>
            <span className="text-[11px] leading-snug text-muted-foreground">Check rows to act on several at once.</span>
          </div>
          {deployable.length > 1 && (
            <button type="button" className="shrink-0 cursor-pointer text-[11px] text-muted-foreground underline-offset-2 hover:text-foreground hover:underline" onClick={() => setChecked(selected.length === deployable.length ? [] : deployable.map(d => d.server))}>
              {selected.length === deployable.length ? 'Clear' : 'Select all'}
            </button>
          )}
        </div>
        {sudoServers.length > 0 && (
          <label className="flex flex-col gap-1 border-b bg-muted/20 px-3 py-2">
            <span className="text-xs font-semibold">sudo password</span>
            <Input type="password" autoComplete="off" spellCheck={false} className="font-mono" value={sudoPassword} placeholder="Leave empty if sudo needs no password" onChange={e => setSudoPassword(e.target.value)} />
            <span className="text-[11px] leading-snug text-muted-foreground">For {sudoServers.join(', ')}. Sent only when you start a job, kept in memory by the backend for that job; never saved to the graph or any file, and cleared when this page reloads.</span>
          </label>
        )}
        {deployable.length === 0 && <p className="px-3 py-3 text-xs text-muted-foreground">No deployable servers. Set an SSH alias on a server and turn on its “Generate server config”.</p>}
        <ul className="divide-y divide-border/50">
          {deployable.map((d) => {
            const status = statusOf(d.server);
            return (
              <li key={d.server} className={cn('flex flex-col gap-1.5 px-3 py-2', pending?.servers.includes(d.server) && 'bg-amber-500/5')}>
                <div className="flex items-center gap-2">
                  <input type="checkbox" className="accent-[hsl(var(--primary))]" checked={selected.includes(d.server)} onChange={() => toggle(d.server)} aria-label={`Select ${d.server}`} />
                  <button type="button" onClick={() => focus(d.server)} title="Locate on canvas" className="cursor-pointer text-xs font-semibold hover:underline">{d.server}</button>
                  <span className="min-w-0 truncate font-mono text-[11px] text-muted-foreground">ssh {d.ssh}</span>
                  {status && <StatusIcon status={status} />}
                </div>
                <div className="flex flex-wrap gap-1 pl-6">
                  {d.ports.map(p => (
                    <span key={p} className="rounded-md border border-input px-1.5 py-px font-mono text-[11px] text-muted-foreground">{p}</span>
                  ))}
                </div>
                {/* Actions sit on their own line, in the same place in every row, so rows stay aligned */}
                <div className="flex flex-wrap items-center gap-1.5 pl-6">
                  <Button size="xs" variant="ghost" disabled={busy} onClick={() => run('plan', [d.server])} title="Read-only: compare with the config on the server and see which ufw ports would be added or removed"><FileDiff />Preview</Button>
                  <Button size="xs" variant="outline" disabled={busy} onClick={() => setPending({ kind: 'deploy', servers: [d.server] })}><Rocket />Deploy</Button>
                  <Button size="xs" variant="ghost" disabled={busy} onClick={() => setPending({ kind: 'firewall', servers: [d.server] })} title="Sync only ufw ports without touching sing-box or restarting containers"><Shield />Firewall</Button>
                  <Button size="xs" variant="ghost" disabled={busy} onClick={() => setPending({ kind: 'rollback', servers: [d.server] })} title="Restore the previous config on this server"><Undo2 />Rollback</Button>
                </div>
              </li>
            );
          })}
        </ul>
        {manual.length > 0 && (
          <p className="border-t px-3 py-2 text-[11px] leading-relaxed text-muted-foreground">
            Generate only, cannot deploy here (no SSH alias): {manual.map(m => m.server).join(', ')}
          </p>
        )}
        {selected.length > 0 && (
          <div className="flex flex-wrap items-center gap-2 border-t bg-muted/30 px-3 py-2">
            <span className="text-[11px] text-muted-foreground">{selected.length} selected</span>
            <span className="flex-1" />
            <Button size="xs" variant="ghost" disabled={busy} onClick={() => run('plan', selected)}><FileDiff />Preview selected</Button>
            <Button size="xs" disabled={busy} onClick={() => setPending({ kind: 'deploy', servers: selected })}><Rocket />Deploy selected</Button>
            <Button size="xs" variant="ghost" disabled={busy} onClick={() => setPending({ kind: 'firewall', servers: selected })}><Shield />Firewall selected</Button>
            <Button size="xs" variant="ghost" disabled={busy} onClick={() => setPending({ kind: 'rollback', servers: selected })}><Undo2 />Rollback selected</Button>
          </div>
        )}
      </div>

      {pending && (
        <div className="flex flex-col gap-2 rounded-xl border border-amber-500/40 bg-amber-500/10 p-3 animate-in fade-in-0 zoom-in-95 duration-150 ease-out">
          <p className="flex items-start gap-2 text-xs leading-relaxed text-amber-100">
            <AlertTriangle className="mt-0.5 size-4 shrink-0 text-amber-300" />
            {pending.kind === 'deploy' && (
              <span>This will overwrite the sing-box config on <b>{pending.servers.join(', ')}</b> and <b>restart the container</b>{firewall ? ', syncing ufw rules' : ''}. An unhealthy new config rolls back automatically. Other servers are not affected.</span>
            )}
            {pending.kind === 'firewall' && (
              <span>This will sync ufw rules on <b>{pending.servers.join(', ')}</b> to match the graph ports{prune ? ' (including pruning unmanaged single-port rules)' : ''}. Containers will not be restarted, and 22/80/443 are untouched.</span>
            )}
            {pending.kind === 'rollback' && (
              <span>This will restore the previous config (<code>.bak</code>) on <b>{pending.servers.join(', ')}</b> and restart the container. Other servers are not affected.</span>
            )}
          </p>
          <div className="flex flex-wrap gap-2">
            <Button variant={pending.kind === 'firewall' ? 'default' : 'destructive'} size="sm" disabled={busy} onClick={() => run(pending.kind, pending.servers)}>
              {pending.kind === 'deploy'
                ? `Confirm deploy (${pending.servers.length})`
                : pending.kind === 'firewall'
                  ? `Confirm firewall sync (${pending.servers.length})`
                  : `Confirm rollback (${pending.servers.length})`}
            </Button>
            {pending.kind === 'deploy' && <Button variant="outline" size="sm" disabled={busy} onClick={() => run('plan', pending.servers)}>Preview changes first</Button>}
            {pending.kind === 'firewall' && <Button variant="outline" size="sm" disabled={busy} onClick={() => run('firewall', pending.servers, { dryRun: true })}>Preview firewall first</Button>}
            <Button variant="ghost" size="sm" onClick={() => setPending(null)}>Cancel</Button>
          </div>
        </div>
      )}

      <details className="group rounded-xl border bg-card">
        <summary className="flex cursor-pointer items-center gap-2 px-3 py-2 text-xs select-none">
          <ChevronRight className="size-3.5 text-muted-foreground transition-transform group-open:rotate-90" />
          <span className="font-semibold">Options</span>
          <span className="truncate text-[11px] text-muted-foreground">{[firewall ? 'Sync firewall' : null, prune ? 'Prune manual rules' : null, test ? 'Test connection after deploy' : null].filter(Boolean).join(' · ') || 'All off'}</span>
        </summary>
        <div className="flex flex-col gap-3 border-t px-3 py-3">
          <Option label="Sync firewall (ufw)" hint="Open new ports first, then remove unneeded ports after a successful deploy. 22/80/443 are left alone" checked={firewall} onChange={setFirewall} />
          <Option label="Also prune ufw rules not created by this tool" hint="Only removes single-port rules; leaves port ranges and 22/80/443 alone. Use with care." checked={prune} onChange={setPrune} warn />
          <Option label="Test connection after deploy" hint="Probes each published node using the built-in sing-box engine on the proxygen host" checked={test} onChange={setTest} />
        </div>
      </details>

      {error && <p className="rounded-lg border border-red-500/30 bg-red-500/10 px-3 py-2 text-xs text-red-200">{error}</p>}

      {hasJob && view.servers.length > 0 && (
        <div className="flex flex-col gap-2.5">
          <div className="flex items-center gap-2">
            <h3 className="text-xs font-semibold">{JOB_TITLE[view.kind ?? 'deploy']}</h3>
            {running && <Badge><Loader2 className="size-3 animate-spin" />Running</Badge>}
            {view.done && <Badge variant={view.done.ok ? 'success' : 'destructive'}>{view.done.ok ? 'Done' : 'Failed'}</Badge>}
            <span className="flex-1" />
            {!running && <Button variant="ghost" size="xs" onClick={clear}>Clear log</Button>}
          </div>
          {view.servers.map(server => <ServerCard key={server.server} server={server} />)}

          {view.probe && (
            <div className={cn('rounded-xl border bg-card animate-in fade-in-0 zoom-in-95 duration-200 ease-out', view.probe.status === 'failed' && 'border-red-500/40')}>
              <div className="flex items-center gap-2 border-b px-3 py-2">
                <StatusIcon status={view.probe.status} className="size-4" />
                <span className="shrink-0 text-sm font-semibold">Connection test</span>
                {view.probe.detail && <span className="truncate text-[11px] text-muted-foreground">{view.probe.detail}</span>}
              </div>
              {view.probe.results.length > 0 && (
                <ul className="divide-y divide-border/50 px-3 py-1">
                  {view.probe.results.map(r => <ProbeRow key={`${r.server}-${r.name}`} result={r} />)}
                </ul>
              )}
              {view.probe.status === 'failed' && view.probe.results.length === 0 && view.probe.detail && <p className="px-3 py-2 text-xs text-red-200">{view.probe.detail}</p>}
            </div>
          )}

          {view.done && (
            <p className={cn('rounded-lg px-3 py-2 text-xs', view.done.ok ? 'bg-emerald-500/10 text-emerald-200' : 'bg-red-500/10 text-red-200')}>{view.done.summary}</p>
          )}
          {view.kind === 'plan' && view.done?.ok && !running && (
            <p className="text-[11px] text-muted-foreground">This is only a preview. If it looks right, click “Deploy” on the server row above.</p>
          )}
        </div>
      )}
      {!hasJob && kind === undefined && !pending && deployable.length > 0 && <p className="text-[11px] text-muted-foreground">No jobs yet. “Preview” is read-only and compares with the config on the server; “Deploy” asks for confirmation first.</p>}
    </div>
  );
}

/** One tested node: result on the row; the time of each step and sing-box's log for the node unfold below (open for failures). */
function ProbeRow({ result: r }: { result: ProbeSummary }) {
  const phases = [['connect', r.connectMs], ['TLS', r.tlsMs], ['first byte', r.firstByteMs]] as const;
  const hasDetail = (r.log?.length ?? 0) > 0 || phases.some(([, ms]) => ms);
  return (
    <li className="py-1 text-xs">
      <details className="group" open={!r.ok && hasDetail}>
        <summary className={cn('flex items-center gap-2 list-none', hasDetail && 'cursor-pointer')}>
          <StatusIcon status={r.ok ? 'ok' : 'failed'} />
          <span className="w-40 shrink-0 truncate font-mono">{r.name}</span>
          <span className="min-w-0 flex-1 truncate font-mono text-[11px] text-muted-foreground" title={r.endpoint}>{r.endpoint}</span>
          <span className={cn('min-w-0 shrink truncate font-mono text-[11px]', r.ok ? 'text-emerald-300' : 'text-red-300')} title={r.ok ? undefined : r.error}>{r.ok ? `${r.ms} ms` : r.error}</span>
          <ChevronRight className={cn('size-3.5 shrink-0 text-muted-foreground transition-transform group-open:rotate-90', !hasDetail && 'invisible')} />
        </summary>
        {hasDetail && (
          <div className="mt-1 flex flex-col gap-1 pl-6">
            <p className="font-mono text-[11px] text-muted-foreground">{phases.map(([label, ms]) => `${label} ${ms ?? 0} ms`).join(' · ')}</p>
            {!r.ok && <p className="whitespace-pre-wrap break-all font-mono text-[11px] text-red-300">{r.error}</p>}
            {(r.log?.length ?? 0) > 0 && (
              <pre className="max-h-40 overflow-auto whitespace-pre-wrap break-all rounded-md bg-muted/40 px-2 py-1.5 font-mono text-[11px] leading-relaxed text-muted-foreground">{r.log!.join('\n')}</pre>
            )}
          </div>
        )}
      </details>
    </li>
  );
}
