import { describe, expect, it } from 'vitest';
import type { CompileResult } from '@/features/graph/model/index.ts';
import { describeFiles } from './files-view.ts';

const result = (files: string[], writes: CompileResult['writes'] = []): CompileResult => ({
  issues: [], files: files.map(path => ({ path, content: '' })), nodes: [], deployments: [], publicPorts: [], relays: [], hubs: [], splits: [], writes,
});

describe('describeFiles', () => {
  const files = ['server/sg/sing-box/config.json', 'server/jp/sing-box/config.json', 'client/sing-box/SelfHost.json', 'client/clash/SelfHost.yaml', 'client/surge/SelfPro.conf'];

  it('groups server configs by server name and subscription files by group', () => {
    const view = describeFiles(result(files), ['JP', 'SG']);
    expect(view.servers.map(g => g.label)).toEqual(['SG', 'JP']); // the order they were generated in
    expect(view.subscriptions.map(g => [g.label, g.files.map(f => f.format)])).toEqual([['SelfHost', ['sing-box', 'Clash']], ['SelfPro', ['Surge']]]);
    expect(view.other).toEqual([]);
  });

  it('says where a file is also written on disk', () => {
    const view = describeFiles(result(files, [
      { nodeId: 'a', dir: '~/sing-box/sg/', name: 'config.json', source: 'server/sg/sing-box/config.json' },
      { nodeId: 'b', dir: '/srv/subs', name: 'SelfHost.json', source: 'client/sing-box/SelfHost.json' },
    ]), ['SG', 'JP']);
    expect(view.servers[0]!.files[0]!.dest).toBe('~/sing-box/sg/config.json');
    expect(view.servers[1]!.files[0]!.dest).toBeUndefined();
    expect(view.subscriptions[0]!.files[0]!.dest).toBe('/srv/subs/SelfHost.json');
  });

  it('groups a proxy\'s client files by its file name', () => {
    const view = describeFiles(result(['proxy/sing-box/trojan-8400.json', 'proxy/surge/trojan-8400.conf']), []);
    expect(view.proxies.map(g => [g.label, g.files.map(f => f.format)])).toEqual([['trojan-8400', ['sing-box', 'Surge']]]);
    expect(view.subscriptions).toEqual([]);
    expect(view.other).toEqual([]);
  });

  it('falls back to the folder name for an unknown server, and keeps unexpected paths', () => {
    const view = describeFiles(result(['server/zz/sing-box/config.json', 'notes.txt']), []);
    expect(view.servers[0]!.label).toBe('zz');
    expect(view.other.map(f => f.path)).toEqual(['notes.txt']);
  });
});
