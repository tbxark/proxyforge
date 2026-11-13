import type { JobEvent } from '@/core/index.ts';

export type Status = 'pending' | 'running' | 'ok' | 'failed' | 'skipped';

export interface StepView {
  key: string;
  target?: string;
  step: string;
  status: Status;
  detail?: string;
}

export interface ServerView {
  server: string;
  ssh: string;
  ports: string[];
  status: Status;
  steps: StepView[];
}

export interface JobView {
  kind?: string;
  servers: ServerView[];
  probe?: { status: Status; detail?: string; results: Array<{ name: string; server: string; endpoint: string; ok: boolean; ms: number; error: string }> };
  done?: { ok: boolean; summary: string };
}

/** Folds the event stream into what the progress view shows. Replaying the same events always gives the same view. */
export function summarizeJob(events: JobEvent[]): JobView {
  const view: JobView = { servers: [] };
  const serverOf = (name: string) => view.servers.find(s => s.server === name);
  for (const event of events) {
    if (event.type === 'start') {
      view.kind = event.kind;
      view.servers = event.servers.map(s => ({ server: s.server, ssh: s.ssh, ports: s.ports, status: 'pending', steps: [] }));
    } else if (event.type === 'server') {
      const server = serverOf(event.server);
      if (server) server.status = event.status;
    } else if (event.type === 'step') {
      const server = serverOf(event.server);
      if (!server) continue;
      const key = `${event.target ?? ''}/${event.step}`;
      // The same step is reported as running, then ok or failed; the later report replaces the earlier one.
      const existing = server.steps.find(s => s.key === key && (s.status === 'running'));
      const next: StepView = { key, target: event.target, step: event.step, status: event.status, detail: event.detail };
      if (existing) Object.assign(existing, next);
      else server.steps.push(next);
    } else if (event.type === 'probe') {
      view.probe = { status: event.status, detail: event.detail, results: event.results ?? view.probe?.results ?? [] };
    } else if (event.type === 'done') {
      view.done = { ok: event.ok, summary: event.summary };
    }
  }
  return view;
}
