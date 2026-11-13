import { describe, expect, it } from 'vitest';
import type { JobEvent } from '../src/core/index.ts';
import { summarizeJob } from '../src/lib/job-view.ts';

const start: JobEvent = { type: 'start', kind: 'deploy', options: {}, servers: [{ server: 'SG', ssh: 'singapore', targets: ['sing-box'], ports: ['8400/tcp'] }, { server: 'JP', ssh: 'vultr', targets: ['sing-box'], ports: [] }] };

describe('summarizeJob', () => {
  it('starts every server as pending', () => {
    expect(summarizeJob([start]).servers.map(s => [s.server, s.status, s.steps.length])).toEqual([['SG', 'pending', 0], ['JP', 'pending', 0]]);
  });

  it('replaces a running step with its result instead of listing it twice', () => {
    const view = summarizeJob([
      start,
      { type: 'server', server: 'SG', status: 'running' },
      { type: 'step', server: 'SG', target: 'sing-box', step: 'upload', status: 'running' },
      { type: 'step', server: 'SG', target: 'sing-box', step: 'upload', status: 'ok', detail: '/etc/sing-box/config.json.new' },
      { type: 'step', server: 'SG', target: 'sing-box', step: 'check', status: 'running' },
    ]);
    const sg = view.servers[0]!;
    expect(sg.status).toBe('running');
    expect(sg.steps.map(s => [s.step, s.status])).toEqual([['upload', 'ok'], ['check', 'running']]);
    expect(sg.steps[0]!.detail).toBe('/etc/sing-box/config.json.new');
  });

  it('keeps the failure output on the failed step', () => {
    const view = summarizeJob([
      start,
      { type: 'step', server: 'SG', target: 'sing-box', step: 'check', status: 'running' },
      { type: 'step', server: 'SG', target: 'sing-box', step: 'check', status: 'failed', detail: 'FATAL decode config' },
      { type: 'server', server: 'SG', status: 'failed' },
    ]);
    expect(view.servers[0]).toMatchObject({ status: 'failed', steps: [{ step: 'check', status: 'failed', detail: 'FATAL decode config' }] });
  });

  it('records the probe results and the final outcome', () => {
    const view = summarizeJob([
      start,
      { type: 'probe', status: 'running' },
      { type: 'probe', status: 'failed', detail: '1 of 2 nodes failed', results: [{ name: 'A', server: 'SG', endpoint: 'h:1', ok: true, ms: 10, error: '' }, { name: 'B', server: 'SG', endpoint: 'h:2', ok: false, ms: 0, error: 'timeout' }] },
      { type: 'done', ok: false, summary: 'deploy finished with 1 problem' },
    ]);
    expect(view.probe?.results.map(r => r.ok)).toEqual([true, false]);
    expect(view.done).toEqual({ ok: false, summary: 'deploy finished with 1 problem' });
  });

  it('is the same however often it is replayed', () => {
    const events: JobEvent[] = [start, { type: 'step', server: 'SG', step: 'preflight', status: 'running' }, { type: 'step', server: 'SG', step: 'preflight', status: 'ok' }];
    expect(summarizeJob([...events])).toEqual(summarizeJob([...events]));
  });
});

describe('plan jobs', () => {
  it('folds a preview into per-server steps with the diff as the step detail', () => {
    const view = summarizeJob([
      { type: 'start', kind: 'plan', options: {}, servers: [{ server: 'SG', ssh: 'sg', targets: ['sing-box'], ports: ['8400/tcp'] }] },
      { type: 'server', server: 'SG', status: 'running' },
      { type: 'step', server: 'SG', step: 'diff', target: 'sing-box', status: 'running' },
      { type: 'step', server: 'SG', step: 'diff', target: 'sing-box', status: 'ok', detail: 'changes: +1 -1 lines\n@@ -1,1 +1,1 @@\n-a\n+b' },
      { type: 'server', server: 'SG', status: 'ok' },
      { type: 'done', ok: true, summary: 'plan finished' },
    ]);
    expect(view.kind).toBe('plan');
    expect(view.servers[0]!.steps).toHaveLength(1);
    expect(view.servers[0]!.steps[0]).toMatchObject({ step: 'diff', status: 'ok' });
    expect(view.servers[0]!.steps[0]!.detail!.split('\n')[0]).toBe('changes: +1 -1 lines');
  });
});
