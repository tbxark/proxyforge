import { describe, expect, it } from 'vitest';
import type { NodeKind, SplitData, SplitMode } from './index.ts';
import { canConnect, defaultData, handleIds, handleTone, wouldLoop } from './index.ts';

const KINDS: NodeKind[] = ['proxy', 'server', 'direct', 'warp', 'relay', 'deployHub', 'exitHub', 'split', 'frame', 'subscription'];
const node = (type: NodeKind) => ({ type, data: defaultData(type) });

it('verifies certificates for newly created servers', () => {
  expect(defaultData('server').skipVerify).toBe(false);
});

describe('connection points', () => {
  const wires = KINDS.flatMap(from => handleIds(from, 'out').flatMap(out => KINDS.flatMap(to => handleIds(to, 'in').flatMap(into => (canConnect(node(from), out, node(to), into) ? [{ from, out, to, into }] : [])))));

  it('only joins points of the same colour', () => {
    expect(wires.length).toBeGreaterThan(8);
    for (const w of wires) {
      expect(handleTone(w.from, 'out', w.out), `${w.from}.${w.out} -> ${w.to}.${w.into}`).toBe(handleTone(w.to, 'in', w.into));
    }
  });

  it('gives every input a way in, and every output somewhere to go', () => {
    for (const to of KINDS) for (const into of handleIds(to, 'in')) expect(wires.some(w => w.to === to && w.into === into), `${to}.${into} cannot be reached`).toBe(true);
    for (const from of KINDS) for (const out of handleIds(from, 'out')) expect(wires.some(w => w.from === from && w.out === out), `${from}.${out} goes nowhere`).toBe(true);
  });

  it('keeps one job per colour', () => {
    const jobs = (tone: string) => [...new Set(wires.filter(w => handleTone(w.from, 'out', w.out) === tone).map(w => `${w.from}.${w.out.startsWith('exit:') ? 'exit' : w.out}`))].sort();
    // server: a group points at servers; proxy: deploy (from a proxy or a deploy set); exit: use an exit (from a proxy or an exit set)
    expect(jobs('server')).toEqual(['relay.members']);
    expect(jobs('proxy')).toEqual(['deployHub.out', 'proxy.deploy']);
    expect(jobs('exit')).toEqual(['exitHub.out', 'proxy.egress']);
    // output: a server's nodes on their way to clients, whether straight from the server or narrowed by a split
    expect(jobs('output')).toEqual(['server.nodes', 'split.exit']);
  });

  it('gives a frame no connection points: it only tidies the canvas', () => {
    expect(handleIds('frame', 'in')).toEqual([]);
    expect(handleIds('frame', 'out')).toEqual([]);
    expect(canConnect(node('frame'), 'egress', node('relay'), 'in')).toBe(false);
    expect(canConnect(node('proxy'), 'deploy', node('frame'), 'in')).toBe(false);
  });

  it('has a deploy set (proxy colour only) and an exit set (exit colour only), and never mixes the two jobs', () => {
    expect(canConnect(node('proxy'), 'deploy', node('deployHub'), 'in')).toBe(true);
    expect(canConnect(node('proxy'), 'egress', node('deployHub'), 'in')).toBe(false); // exit into proxy
    expect(canConnect(node('proxy'), 'egress', node('exitHub'), 'in')).toBe(true);
    expect(canConnect(node('proxy'), 'deploy', node('exitHub'), 'in')).toBe(false); // proxy into exit
    expect(canConnect(node('deployHub'), 'out', node('server'), 'in')).toBe(true);
    expect(canConnect(node('deployHub'), 'out', node('relay'), 'in')).toBe(false);
    expect(canConnect(node('deployHub'), 'out', node('exitHub'), 'in')).toBe(false);
    for (const exit of ['relay', 'warp', 'direct'] as const) expect(canConnect(node('exitHub'), 'out', node(exit), 'in')).toBe(true);
    expect(canConnect(node('exitHub'), 'out', node('server'), 'in')).toBe(false);
    expect(canConnect(node('exitHub'), 'out', node('exitHub'), 'in')).toBe(true); // sets chain
    expect(canConnect(node('deployHub'), 'out', node('deployHub'), 'in')).toBe(true);
    expect(canConnect(node('proxy'), 'egress', node('direct'), 'in')).toBe(true);
    expect(canConnect(node('proxy'), 'deploy', node('direct'), 'in')).toBe(false);
  });

  it('gives a server only one output: its nodes, for clients', () => {
    expect(handleIds('server', 'out')).toEqual(['nodes']);
    const targets = new Set(wires.filter(w => w.from === 'server' && w.out === 'nodes').map(w => w.to));
    expect(targets).toEqual(new Set(['subscription', 'split']));
  });

  it('runs the exit group -> server wire left to right (the group points at its servers)', () => {
    expect(canConnect(node('relay'), 'members', node('server'), 'member')).toBe(true);
    expect(canConnect(node('server'), 'nodes', node('relay'), 'member')).toBe(false);
  });
});

describe('split outputs', () => {
  const split = (mode?: SplitMode) => ({ type: 'split' as const, data: { ...defaultData('split'), mode } as SplitData });

  it('wires only the outputs of the mode the split divides by', () => {
    expect(canConnect(split('protocol'), 'protocol:trojan', node('subscription'), 'in')).toBe(true);
    expect(canConnect(split('protocol'), 'exit:direct', node('subscription'), 'in')).toBe(false); // left over from another mode
    expect(canConnect(split(), 'exit:direct', node('subscription'), 'in')).toBe(true); // no mode is the split by exit
    expect(canConnect(split('port'), 'port:', node('subscription'), 'in')).toBe(true); // Other
    expect(canConnect(split('name'), 'name:HK-*', node('subscription'), 'in')).toBe(true);
  });

  it('colours every output like the server nodes it carries', () => {
    const output = handleTone('server', 'out', 'nodes');
    for (const handle of ['exit:direct', 'exit:relay:relay-1', 'protocol:tuic', 'transport:udp', 'port:8400', 'port:', 'name:HK-*', 'set:', 'set:deployHub-1']) {
      expect(handleTone('split', 'out', handle), handle).toBe(output);
    }
  });

  it('chains splits of any mode into one another, and into themselves never', () => {
    const modes: SplitMode[] = ['exit', 'protocol', 'transport', 'port', 'name', 'set'];
    const outputs: Record<SplitMode, string> = { exit: 'exit:direct', protocol: 'protocol:trojan', transport: 'transport:tcp', port: 'port:', name: 'name:', set: 'set:' };
    for (const from of modes) for (const to of modes) {
      expect(canConnect(split(from), outputs[from], split(to), 'in'), `${from} -> ${to}`).toBe(true);
    }
    expect(canConnect(split('protocol'), 'exit:direct', split('exit'), 'in')).toBe(false); // an output of another mode
  });
});

describe('wouldLoop', () => {
  const edges = [{ source: 'a', target: 'b' }, { source: 'b', target: 'c' }];

  it('refuses a wire that closes a circle, however long, and a node wired to itself', () => {
    expect(wouldLoop(edges, 'c', 'a')).toBe(true);
    expect(wouldLoop(edges, 'b', 'a')).toBe(true);
    expect(wouldLoop(edges, 'a', 'a')).toBe(true);
  });

  it('allows the rest, even a second way to the same place', () => {
    expect(wouldLoop(edges, 'a', 'c')).toBe(false);
    expect(wouldLoop(edges, 'c', 'd')).toBe(false);
  });
});
