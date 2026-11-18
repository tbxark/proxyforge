import { afterEach, describe, expect, it, vi } from 'vitest';
import type { Slot, Template } from './model.ts';
import { slotNameError, templateNameError } from './model.ts';
import { toFile, useConfigsStore } from './store.ts';

afterEach(() => vi.restoreAllMocks());

const template = (name: string): Template => ({ name, format: 'clash', body: '', slots: [] });
const slot = (name: string): Slot => ({ name, kind: 'text', default: '' });

describe('template and slot names', () => {
  it('accepts the current name and a free one, and refuses empty and taken names', () => {
    const all = [template('a'), template('b')];
    expect(templateNameError('a', all, 'a')).toBe('');
    expect(templateNameError('c', all, 'a')).toBe('');
    expect(templateNameError('  ', all, 'a')).not.toBe('');
    expect(templateNameError('b', all, 'a')).not.toBe('');
  });

  it('refuses slot names the backend cannot use as .Slots.<name>', () => {
    const all = [slot('header'), slot('hosts')];
    expect(slotNameError('header', all, 'header')).toBe('');
    expect(slotNameError('mac_header', all, 'header')).toBe('');
    for (const bad of ['', 'my-slot', '1st', 'a b', 'hosts']) expect(slotNameError(bad, all, 'header'), bad).not.toBe('');
  });
});

describe('configs store behaviors', () => {
  it('prunes incompatible wires when changing config template and skips no-op updateSlot calls', () => {
    useConfigsStore.setState({
      status: 'ready',
      dir: '',
      templates: [
        { name: 't1', format: 'clash', body: 'a', slots: [{ name: 'hdr', kind: 'text', default: '' }, { name: 'sub', kind: 'link', format: 'clash', default: '' }] },
        { name: 't2', format: 'surge', body: 'b', slots: [{ name: 'hdr', kind: 'text', default: '' }, { name: 'sub', kind: 'link', format: 'surge', default: '' }] },
      ],
      nodes: [
        { id: 'txt1', type: 'text', position: { x: 0, y: 0 }, data: { name: 'h', text: 'x' } },
        { id: 'lnk1', type: 'link', position: { x: 0, y: 80 }, data: { name: 'l', url: 'https://x', format: 'clash', prefix: '', stripEmoji: false } },
        { id: 'cfg1', type: 'config', position: { x: 200, y: 0 }, data: { name: 'c', template: 't1', out: 'c.yaml' } },
      ],
      edges: [
        { id: 'e1', source: 'txt1', sourceHandle: 'out', target: 'cfg1', targetHandle: 'hdr' },
        { id: 'e2', source: 'lnk1', sourceHandle: 'out', target: 'cfg1', targetHandle: 'sub' },
      ],
    });

    // Updating a slot with identical values should not mutate edges or templates reference.
    const beforeTemplates = useConfigsStore.getState().templates;
    const beforeEdges = useConfigsStore.getState().edges;
    useConfigsStore.getState().updateSlot('t1', 'sub', { kind: 'link', format: 'clash' });
    expect(useConfigsStore.getState().templates).toBe(beforeTemplates);
    expect(useConfigsStore.getState().edges).toBe(beforeEdges);

    // Switching config template from t1 (clash link) to t2 (surge link) keeps text wire 'hdr' and drops clash wire 'sub'.
    useConfigsStore.getState().updateData('cfg1', { template: 't2' });
    expect(useConfigsStore.getState().edges.map(e => e.id)).toEqual(['e1']);
  });

  it('short-circuits clean saves and serializes concurrent save() calls without stale-revision conflict', async () => {
    const initial = { dir: '', templates: [], nodes: [], edges: [] };
    useConfigsStore.setState({
      status: 'ready',
      ...initial,
      revision: 'rev-1',
      conflict: false,
      saveError: '',
      saved: JSON.stringify(toFile(initial)),
    });

    const fetchMock = vi.spyOn(globalThis, 'fetch');
    expect(await useConfigsStore.getState().save()).toBe(true);
    expect(fetchMock).not.toHaveBeenCalled();

    let releaseFirst!: () => void;
    const firstGate = new Promise<void>((resolve) => { releaseFirst = resolve; });
    const sentBases: string[] = [];
    let callNum = 0;

    fetchMock.mockImplementation(async (_input, init) => {
      callNum += 1;
      const body = JSON.parse(String(init?.body)) as { baseRevision: string };
      sentBases.push(body.baseRevision);
      if (callNum === 1) await firstGate;
      return new Response(JSON.stringify({ revision: `rev-${callNum + 1}` }), {
        status: 200,
        headers: { 'content-type': 'application/json' },
      });
    });

    // Dirty the store, trigger two concurrent saves (e.g. autosave + Cmd+S).
    useConfigsStore.getState().setDir('/tmp/out1');
    const p1 = useConfigsStore.getState().save();
    const p2 = useConfigsStore.getState().save();
    releaseFirst();
    expect(await Promise.all([p1, p2])).toEqual([true, true]);
    expect(sentBases).toEqual(['rev-1']);
    expect(useConfigsStore.getState().conflict).toBe(false);
    expect(useConfigsStore.getState().revision).toBe('rev-2');

    // Now edit mid-flight during a save; the second save must chain onto the updated revision.
    callNum = 0;
    sentBases.length = 0;
    let releaseMid!: () => void;
    const midGate = new Promise<void>((resolve) => { releaseMid = resolve; });
    fetchMock.mockImplementation(async (_input, init) => {
      callNum += 1;
      const body = JSON.parse(String(init?.body)) as { baseRevision: string };
      sentBases.push(body.baseRevision);
      if (callNum === 1) await midGate;
      return new Response(JSON.stringify({ revision: `rev-${callNum + 2}` }), {
        status: 200,
        headers: { 'content-type': 'application/json' },
      });
    });

    useConfigsStore.getState().setDir('/tmp/out2');
    const q1 = useConfigsStore.getState().save();
    useConfigsStore.getState().setDir('/tmp/out3');
    const q2 = useConfigsStore.getState().save();
    releaseMid();
    expect(await Promise.all([q1, q2])).toEqual([true, true]);
    expect(sentBases).toEqual(['rev-2', 'rev-3']);
    expect(useConfigsStore.getState().conflict).toBe(false);
    expect(useConfigsStore.getState().revision).toBe('rev-4');
  });
});
