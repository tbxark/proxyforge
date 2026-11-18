import { afterEach, describe, expect, it, vi } from 'vitest';
import type { RulesOptions, Slot, Template } from './model.ts';
import { formatRewrites, parseRewrites, slotNameError, templateNameError } from './model.ts';
import { redoConfigs, resetConfigsHistory, undoConfigs, useConfigsHistoryStore } from './history.ts';
import { toFile, useConfigsStore } from './store.ts';

afterEach(() => {
  vi.useRealTimers();
  vi.restoreAllMocks();
});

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

  it('applies newTemplateFor, updateTemplate, and removeTemplate atomically in a single update', () => {
    useConfigsStore.setState({
      status: 'ready',
      dir: '',
      editingTemplate: '',
      templates: [],
      nodes: [
        { id: 'txt1', type: 'text', position: { x: 0, y: 0 }, data: { name: 'h', text: 'x' } },
        { id: 'cfg1', type: 'config', position: { x: 200, y: 0 }, data: { name: 'c', template: '', out: 'c.yaml' } },
      ],
      edges: [],
    });

    let updates = 0;
    const unsub = useConfigsStore.subscribe(() => { updates += 1; });

    useConfigsStore.getState().newTemplateFor('cfg1');
    expect(updates).toBe(1);
    const created = useConfigsStore.getState().templates[0]!.name;
    expect(useConfigsStore.getState().editingTemplate).toBe(created);
    expect((useConfigsStore.getState().nodes[1]!.data as { template: string }).template).toBe(created);

    useConfigsStore.getState().addSlot(created);
    useConfigsStore.getState().onConnect({ source: 'txt1', sourceHandle: 'out', target: 'cfg1', targetHandle: 'slot_1' });
    expect(useConfigsStore.getState().edges).toHaveLength(1);

    updates = 0;
    useConfigsStore.getState().updateTemplate(created, { name: 'renamed' });
    expect(updates).toBe(1);
    expect(useConfigsStore.getState().editingTemplate).toBe('renamed');
    expect((useConfigsStore.getState().nodes[1]!.data as { template: string }).template).toBe('renamed');

    updates = 0;
    useConfigsStore.getState().removeTemplate('renamed');
    expect(updates).toBe(1);
    expect(useConfigsStore.getState().editingTemplate).toBe('');
    expect(useConfigsStore.getState().templates).toHaveLength(0);
    expect((useConfigsStore.getState().nodes[1]!.data as { template: string }).template).toBe('');
    expect(useConfigsStore.getState().edges).toHaveLength(0);

    unsub();
  });
});

describe('rules rewrites helpers', () => {
  it('formats and parses URL rewrite rules while ignoring blanks and comments', () => {
    const raw = `
# convert Surge rule provider paths to Clash/sing-box
/Surge/ -> /Clash/
https://example.com/a/ -> https://example.com/b/
`;
    const parsed = parseRewrites(raw);
    expect(parsed.error).toBeUndefined();
    expect(parsed.rewrites).toEqual([
      { from: '/Surge/', to: '/Clash/' },
      { from: 'https://example.com/a/', to: 'https://example.com/b/' },
    ]);
    expect(formatRewrites(parsed.rewrites)).toBe('/Surge/ -> /Clash/\nhttps://example.com/a/ -> https://example.com/b/');
    expect(parseRewrites('# comment only\n   ')).toEqual({ rewrites: undefined });
  });

  it('rejects malformed rewrite lines', () => {
    expect(parseRewrites('/Surge/ /Clash/').error).toMatch(/->/);
    expect(parseRewrites(' -> /Clash/').error).toMatch(/empty/i);
  });
});

describe('configs canvas duplicate, deleteSelected, rules preservation, and history', () => {
  it('preserves top-level rules in toFile, duplicates nodes deeply, and deletes selected items cleanly', () => {
    const rules: RulesOptions = {
      downloadDetour: 'Proxy',
      clashRewrites: [{ from: '/Surge/', to: '/Clash/' }],
    };
    useConfigsStore.setState({
      status: 'ready',
      dir: '/tmp/out',
      rules,
      templates: [{ name: 't1', format: 'clash', body: '', slots: [{ name: 'sub', kind: 'text', default: '' }] }],
      nodes: [
        { id: 'txt1', type: 'text', position: { x: 10, y: 20 }, data: { name: 'hdr', text: 'hello' }, selected: true },
        { id: 'cfg1', type: 'config', position: { x: 200, y: 20 }, data: { name: 'cfg', template: 't1', out: 'a.yaml' }, selected: false },
      ],
      edges: [
        { id: 'e1', source: 'txt1', sourceHandle: 'out', target: 'cfg1', targetHandle: 'sub', selected: false },
      ],
    });

    expect(toFile(useConfigsStore.getState()).rules).toEqual(rules);

    useConfigsStore.getState().duplicateNode('txt1');
    const afterDup = useConfigsStore.getState();
    expect(afterDup.nodes).toHaveLength(3);
    const dup = afterDup.nodes[2]!;
    expect(dup.id).not.toBe('txt1');
    expect(dup.position).toEqual({ x: 50, y: 60 });
    expect(dup.data).toEqual({ name: 'hdr', text: 'hello' });
    expect(dup.data).not.toBe(afterDup.nodes[0]!.data);
    expect(dup.selected).toBe(true);
    expect(afterDup.nodes[0]!.selected).toBe(false);

    // Delete only the duplicated node (currently selected); original node + wire stay.
    useConfigsStore.getState().deleteSelected();
    expect(useConfigsStore.getState().nodes.map(n => n.id)).toEqual(['txt1', 'cfg1']);
    expect(useConfigsStore.getState().edges.map(e => e.id)).toEqual(['e1']);
  });

  it('tracks undo/redo across canvas and template edits while ignoring selection changes', () => {
    vi.useFakeTimers();
    vi.setSystemTime(new Date('2026-01-01T00:00:00Z'));

    useConfigsStore.setState({
      status: 'ready',
      dir: '',
      rules: undefined,
      templates: [],
      nodes: [{ id: 'txt1', type: 'text', position: { x: 0, y: 0 }, data: { name: 'a', text: 'one' }, selected: false }],
      edges: [],
    });
    resetConfigsHistory();
    expect(useConfigsHistoryStore.getState()).toEqual({ canUndo: false, canRedo: false });

    // Selection changes should not record an undo step.
    useConfigsStore.getState().selectOnly('txt1');
    expect(useConfigsHistoryStore.getState()).toEqual({ canUndo: false, canRedo: false });

    vi.advanceTimersByTime(1000);
    useConfigsStore.getState().updateData('txt1', { text: 'two' });
    expect(useConfigsHistoryStore.getState()).toEqual({ canUndo: true, canRedo: false });

    vi.advanceTimersByTime(1000);
    useConfigsStore.getState().addNode('rules', { x: 120, y: 40 });
    expect(useConfigsStore.getState().nodes).toHaveLength(2);

    undoConfigs();
    expect(useConfigsStore.getState().nodes).toHaveLength(1);
    expect((useConfigsStore.getState().nodes[0]!.data as { text: string }).text).toBe('two');
    expect(useConfigsHistoryStore.getState()).toEqual({ canUndo: true, canRedo: true });

    undoConfigs();
    expect((useConfigsStore.getState().nodes[0]!.data as { text: string }).text).toBe('one');
    expect(useConfigsHistoryStore.getState()).toEqual({ canUndo: false, canRedo: true });

    redoConfigs();
    expect((useConfigsStore.getState().nodes[0]!.data as { text: string }).text).toBe('two');
    expect(useConfigsHistoryStore.getState()).toEqual({ canUndo: true, canRedo: true });
  });
});
