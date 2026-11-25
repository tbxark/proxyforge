import type { NodeProps } from '@xyflow/react';
import { useEffect, useState } from 'react';
import type { ReactNode } from 'react';
import { useShallow } from 'zustand/react/shallow';
import { ArrowRightToLine, Boxes, Rocket, Cloud, Dices, GitMerge, Network, Rss, Server, Split, SquareDashed, Waypoints } from 'lucide-react';
import { Button } from '@/shared/ui/button';
import { Input, Textarea } from '@/shared/ui/input';
import { Select } from '@/shared/ui/select';
import { Switch } from '@/shared/ui/switch';
import { CATEGORIES, CATEGORY_LABELS, CATEGORY_OF, CLIENT_PROTOCOLS, DEFAULT_HYSTERIA_MBPS, PROXY_PROTOCOLS, SERVER_DEFAULTS, SHADOWSOCKS_METHODS, SPLIT_MODES, SPLIT_MODE_LABELS, handleTone, hostName, parsePorts, isPort, splitHandle, takesPassword, transportsOf, usesUUID } from '@/features/graph/model/index.ts';
import type { ExtraNode, HubData, NodeKind, SplitData, SplitMode, ProxyData, ProxyProtocol, RelayData, ServerData, SubscriptionData, SurgeBlockQuic, SurgeIPVersion, WarpData } from '@/features/graph/model/index.ts';
import { cn } from '@/shared/lib/utils';
import { toGraph, useGraphStore } from '@/features/graph/store/graph.ts';
import { secret, writeFiles } from '@/features/graph/api.ts';
import { toast } from 'sonner';
import { useResultStore } from '@/features/graph/store/result.ts';
import { useUiStore } from '@/features/graph/store/ui.ts';
import { Advanced, Field, JsonField } from '@/shared/ui/fields.tsx';
import { FrameNode } from './FrameNode.tsx';
import { NodeShell } from './NodeShell.tsx';

function useUpdate<T>(id: string): (patch: Partial<T>) => void {
  const updateData = useGraphStore(s => s.updateData);
  return patch => updateData(id, patch as Record<string, unknown>);
}

function randomSecret(): string {
  const bytes = crypto.getRandomValues(new Uint8Array(18));
  return btoa(String.fromCharCode(...bytes)).replace(/\+/g, '-').replace(/\//g, '_');
}

const PROTOCOL_TITLES: Record<ProxyProtocol, string> = {
  trojan: 'Trojan', hysteria2: 'Hysteria2', anytls: 'AnyTLS', snell: 'Snell', vless: 'VLESS', vmess: 'VMess', shadowsocks: 'Shadowsocks', tuic: 'TUIC', socks: 'SOCKS5 (local)', mixed: 'Mixed (local, SOCKS5 + HTTP)',
};
const PROTOCOL_OPTIONS = PROXY_PROTOCOLS.map(value => ({ value, label: PROTOCOL_TITLES[value] }));
const SHADOWSOCKS_OPTIONS = SHADOWSOCKS_METHODS.map(value => ({ value, label: value }));
const SURGE_IP_VERSION_OPTIONS: Array<{ value: SurgeIPVersion; label: string }> = [
  { value: 'v4-only', label: 'v4-only (default)' },
  { value: 'dual', label: 'dual' },
  { value: 'prefer-v4', label: 'prefer-v4' },
  { value: 'prefer-v6', label: 'prefer-v6' },
  { value: 'v6-only', label: 'v6-only' },
  { value: 'none', label: 'Omit' },
];
const SURGE_BLOCK_QUIC_OPTIONS: Array<{ value: SurgeBlockQuic; label: string }> = [
  { value: 'on', label: 'on (default)' },
  { value: 'auto', label: 'auto' },
  { value: 'off', label: 'off' },
  { value: 'none', label: 'Omit' },
];

/** Whole non-negative number input where clearing resets the field to undefined (use default). */
function OptionalIntInput({
  value,
  onChange,
  placeholder,
}: {
  value?: number;
  onChange: (value: number | undefined) => void;
  placeholder: string;
}) {
  const text = value === undefined ? '' : String(value);
  const [draft, setDraft] = useState(text);
  useEffect(() => { setDraft(text); }, [text]);
  return (
    <Input
      type="text"
      inputMode="numeric"
      className="font-mono"
      value={draft}
      placeholder={placeholder}
      onChange={(e) => {
        const next = e.target.value;
        if (next === '') {
          setDraft('');
          onChange(undefined);
          return;
        }
        if (!/^\d+$/.test(next)) return;
        setDraft(next);
        onChange(Number.parseInt(next, 10));
      }}
    />
  );
}

// ---------------------------------------------------------------- proxy

const TRANSPORT_STYLE = {
  tcp: 'border-sky-500/30 bg-sky-500/10 text-sky-300',
  udp: 'border-amber-500/30 bg-amber-500/10 text-amber-300',
} as const;

/** TCP / UDP chips, so it is obvious which transports a node occupies (TCP and UDP ports do not conflict with each other). */
function Transports({ protocol }: { protocol: ProxyData['protocol'] }) {
  const transports = transportsOf(protocol);
  return (
    <span className="inline-flex items-center gap-1" title={transports.length === 2 ? 'Listens on both TCP and UDP' : `Listens on ${transports[0]!.toUpperCase()} only`}>
      {transports.map(t => <span key={t} className={cn('rounded-md border px-1.5 py-px font-mono text-[11px] font-semibold', TRANSPORT_STYLE[t])}>{t.toUpperCase()}</span>)}
    </span>
  );
}

/** Ports text box. Typing only edits a local draft; the graph (and with it validation and the backend compile) sees the value on blur / Enter, so half-typed input like `90-` is never flagged. */
function PortsInput({ value, onCommit }: { value: string; onCommit: (value: string) => void }) {
  const [draft, setDraft] = useState(value);
  const [touched, setTouched] = useState(false);
  useEffect(() => setDraft(value), [value]);
  const ports = parsePorts(draft);
  const invalid = touched && !(ports.length > 0 && ports.every(isPort));
  const commit = () => {
    setTouched(true);
    if (draft !== value) onCommit(draft);
  };
  return (
    <Input
      className={cn('font-mono', invalid && 'border-red-500/60')}
      value={draft}
      placeholder="8400, 9400"
      spellCheck={false}
      onChange={e => setDraft(e.target.value)}
      onBlur={commit}
      onKeyDown={e => { if (e.key === 'Enter') e.currentTarget.blur(); }}
    />
  );
}

export function ProxyNode({ id, data, selected }: NodeProps) {
  const d = data as unknown as ProxyData;
  const update = useUpdate<ProxyData>(id);
  const ports = parsePorts(d.ports);
  const valid = ports.length > 0 && ports.every(isPort);
  const hasLogin = d.protocol === 'trojan' || d.protocol === 'anytls';
  const isLocal = d.protocol === 'mixed' || d.protocol === 'socks';
  const isShadowsocks = d.protocol === 'shadowsocks';
  const hasPassword = takesPassword(d.protocol);
  // UUIDs and shadowsocks keys come from the backend, so their format is the one it validates.
  const fromBackend = (kind: string, apply: (value: string) => void) => secret(kind).then(apply).catch(e => toast.error(e instanceof Error ? e.message : String(e)));

  const protoTitle = PROTOCOL_TITLES[d.protocol] ?? d.protocol;

  return (
    <NodeShell
      id={id}
      title={isLocal ? `Local inbound (${d.protocol})` : `${protoTitle} proxy`}
      subtitle={isLocal ? `127.0.0.1:${d.ports}` : `Client node: server-${d.label?.trim() || protoTitle}-port`}
      icon={<Network />}
      kind="proxy"
      selected={selected}
      width={320}
      outputs={[
        { id: 'deploy', label: 'Deploy to server', tone: handleTone('proxy', 'out', 'deploy') },
        { id: 'egress', label: 'Exit (default direct)', tone: handleTone('proxy', 'out', 'egress') },
      ]}
    >
      <div className="grid grid-cols-[1fr_1.1fr] gap-2.5">
        <Field label="Protocol">
          <Select value={d.protocol} options={PROTOCOL_OPTIONS} onValueChange={protocol => update({ protocol })} />
        </Field>
        <Field label="Port range">
          <PortsInput value={d.ports} onCommit={value => update({ ports: value })} />
        </Field>
      </div>
      {!isLocal && (
        <div className="grid grid-cols-[1.3fr_0.7fr] gap-2.5">
          <Field label="Node name" hint="Replaces the protocol in client node names: server-name-port">
            <Input value={d.label ?? ''} placeholder={protoTitle} spellCheck={false} onChange={e => update({ label: e.target.value })} />
          </Field>
          <Field label="Weight" hint="Added to the server's weight; heavier nodes come first. May be negative">
            <IntInput value={d.weight ?? 0} allowNegative onChange={weight => update({ weight })} />
          </Field>
        </div>
      )}
      {usesUUID(d.protocol) && (
        <Field label="UUID">
          <div className="flex gap-1.5">
            <Input className="font-mono" value={d.uuid ?? ''} placeholder="123e4567-e89b-42d3-a456-426614174000" spellCheck={false} onChange={e => update({ uuid: e.target.value })} />
            <Button variant="outline" size="icon-sm" title="Generate a UUID" onClick={() => fromBackend('uuid', uuid => update({ uuid }))}>
              <Dices />
            </Button>
          </div>
        </Field>
      )}
      {(hasLogin || isLocal || hasPassword) && (
        <div className={cn('grid gap-2.5', hasLogin || isLocal || isShadowsocks ? 'grid-cols-[0.8fr_1.2fr]' : 'grid-cols-1')}>
          {(hasLogin || isLocal) && (
            <Field label="Username">
              <Input value={d.username} placeholder="Optional" onChange={e => update({ username: e.target.value })} />
            </Field>
          )}
          {isShadowsocks && (
            <Field label="Cipher">
              <Select value={d.method ?? ''} options={SHADOWSOCKS_OPTIONS} onValueChange={method => update({ method })} />
            </Field>
          )}
          {hasPassword && (
            <Field label={d.protocol === 'snell' ? 'PSK' : isShadowsocks ? 'Key' : isLocal ? 'Password (optional)' : 'Password'}>
              <div className="flex gap-1.5">
                <Input className="font-mono" value={d.password} spellCheck={false} onChange={e => update({ password: e.target.value })} />
                <Button
                  variant="outline"
                  size="icon-sm"
                  title={isShadowsocks ? 'Generate a key for the cipher' : 'Generate random value'}
                  onClick={() => {
                    if (!isShadowsocks) update({ password: randomSecret() });
                    else if (d.method) fromBackend(d.method, password => update({ password }));
                    else toast.error('Pick a cipher first');
                  }}
                >
                  <Dices />
                </Button>
              </div>
            </Field>
          )}
        </div>
      )}
      {d.protocol === 'hysteria2' && (
        <div className="grid grid-cols-2 gap-2.5">
          <Field label="Up (Mbps)" hint={`Default ${DEFAULT_HYSTERIA_MBPS}; both 0 = BBR`}>
            <OptionalIntInput value={d.upMbps} placeholder={String(DEFAULT_HYSTERIA_MBPS)} onChange={upMbps => update({ upMbps })} />
          </Field>
          <Field label="Down (Mbps)" hint={`Default ${DEFAULT_HYSTERIA_MBPS}; both 0 = BBR`}>
            <OptionalIntInput value={d.downMbps} placeholder={String(DEFAULT_HYSTERIA_MBPS)} onChange={downMbps => update({ downMbps })} />
          </Field>
        </div>
      )}
      <div className="-mt-1 flex flex-wrap items-center gap-x-2 gap-y-1 text-[11px] leading-snug text-muted-foreground">
        <Transports protocol={d.protocol} />
        {valid
          ? <span className="font-mono">Uses {transportsOf(d.protocol).flatMap(t => ports.map(p => `${p}/${t}`)).slice(0, 8).join(' ')}{ports.length * transportsOf(d.protocol).length > 8 && ' …'}{isLocal && ' (local only)'}</span>
          : <span className="text-red-400">Format: 443 · 989, 1989 · 9000-9005</span>}
      </div>
      <Advanced title="Advanced (output files, Surge, extra fields)">
        {!isLocal && (
          <label className="flex items-center justify-between gap-2">
            <span className="text-[11px] text-muted-foreground">Publish to client subscriptions</span>
            <Switch checked={d.publish !== false} onCheckedChange={publish => update({ publish })} />
          </label>
        )}
        {!isLocal && (
          <div className="grid grid-cols-2 gap-2.5">
            <Field label="Surge ip-version">
              <Select value={d.ipVersion ?? 'v4-only'} options={SURGE_IP_VERSION_OPTIONS} onValueChange={v => update({ ipVersion: v === 'v4-only' ? undefined : v })} />
            </Field>
            <Field label="Surge block-quic">
              <Select value={d.blockQuic ?? 'on'} options={SURGE_BLOCK_QUIC_OPTIONS} onValueChange={v => update({ blockQuic: v === 'on' ? undefined : v })} />
            </Field>
          </div>
        )}
        {!isLocal && <ProxyOutput id={id} data={d} />}
        <JsonField
          label="Extra sing-box inbound fields"
          rows={4}
          value={d.options}
          validate={v => (v !== null && typeof v === 'object' && !Array.isArray(v) ? '' : 'Must be a JSON object (e.g. { "mode": "unshaped" })')}
          hint={d.protocol === 'snell' ? 'e.g. { "mode": "unshaped" } (needs sing-box 1.14+)' : isShadowsocks ? 'Only for the cipher and key above, e.g. { "network": "tcp" } (sing-box 1.14+)' : isLocal ? 'Listens on 127.0.0.1 only and the firewall is not opened. Changing listen exposes the port: open it yourself and set a password' : 'Overrides defaults, e.g. up_mbps, multiplex'}
          onChange={value => update({ options: value as ProxyData['options'] })}
        />
      </Advanced>
    </NodeShell>
  );
}

/** The file name a proxy's client files get when none is given: its protocol and ports, as the backend names them. */
function defaultProxyFileName(d: ProxyData): string {
  return `${d.protocol}-${d.ports}`.replace(/[^\p{L}\p{N}._-]+/gu, '-').replace(/^[-.]+|[-.]+$/g, '');
}

/**
 * The client nodes of one proxy (on every server it is deployed to), written in the chosen formats: the same output
 * block as a server or a subscription, with its file name and format choice.
 */
function ProxyOutput({ id, data }: { id: string; data: ProxyData }) {
  const update = useUpdate<ProxyData>(id);
  const formats = data.formats ?? [];
  const defaultName = defaultProxyFileName(data);
  return (
    <div className="flex flex-col gap-2.5 border-t pt-2.5">
      <Field label="Client formats" hint="Its client nodes, as they appear in the subscriptions">
        <div className="flex flex-wrap gap-1.5">
          {FORMATS.map((format) => {
            const on = formats.includes(format.id);
            return (
              <button
                key={format.id}
                type="button"
                onClick={() => update({ formats: on ? formats.filter(f => f !== format.id) : [...formats, format.id] })}
                className={cn('cursor-pointer rounded-full border px-2.5 py-0.5 text-[11px] transition-colors', on ? 'border-emerald-500/40 bg-emerald-500/15 text-emerald-300' : 'border-input text-muted-foreground hover:bg-accent')}
              >
                {format.label}
              </button>
            );
          })}
        </div>
      </Field>
      <Field label="File name" hint={<>Written as <code>proxy/&lt;format&gt;/{data.name?.trim() || defaultName}</code></>}>
        <Input className="font-mono" value={data.name ?? ''} placeholder={defaultName} spellCheck={false} onChange={e => update({ name: e.target.value })} />
      </Field>
      <OutputFiles
        id={id}
        data={{ dir: data.dir ?? '', autoWrite: data.autoWrite ?? false }}
        hint={<>Writes <code>&lt;dir&gt;/{data.name?.trim() || defaultName}.json | .yaml | .conf</code> in the chosen formats</>}
      />
    </div>
  );
}

// ---------------------------------------------------------------- server

/**
 * The proxies deployed on a server: wired to it directly, or through a deploy set (proxy -> deploy set -> server).
 * Returns the proxies' data objects; they are stable references, so the selector does not re-render needlessly.
 */
function useDeployedProxies(serverId: string): ProxyData[] {
  return useGraphStore(useShallow((s) => {
    const found = new Map<string, ProxyData>();
    for (const edge of s.edges) {
      if (edge.target !== serverId || edge.targetHandle !== 'in') continue;
      const from = s.nodes.find(n => n.id === edge.source);
      if (from?.type === 'proxy') found.set(from.id, from.data as unknown as ProxyData);
      if (from?.type === 'deployHub') {
        for (const e of s.edges) {
          if (e.target !== from.id) continue;
          const proxy = s.nodes.find(n => n.id === e.source);
          if (proxy?.type === 'proxy') found.set(proxy.id, proxy.data as unknown as ProxyData);
        }
      }
    }
    return [...found.values()];
  }));
}

/** What clients dial for everything deployed on this wildcard server, e.g. `8400.sg.example.com:8400`. Server-side knowledge. */
function useClientEndpoints(serverId: string, server: ServerData): string[] {
  const proxies = useDeployedProxies(serverId);
  if (!server.domain.startsWith('*.')) return [];
  const base = server.domain.slice(2).toLowerCase();
  return proxies
    .filter(p => p.protocol !== 'mixed' && p.protocol !== 'socks')
    .flatMap(p => parsePorts(p.ports).filter(isPort).map(port => `${hostName(server.hostRule || '{port}', base, p.protocol, port)}:${port}`));
}

/** `port/transport` of everything deployed on this server (local mixed / socks inbounds excluded), sorted. */
function useOccupiedPorts(serverId: string): string[] {
  const proxies = useDeployedProxies(serverId);
  const used = new Set<string>();
  for (const proxy of proxies) {
    if (proxy.protocol === 'mixed' || proxy.protocol === 'socks') continue;
    for (const t of transportsOf(proxy.protocol)) for (const p of parsePorts(proxy.ports).filter(isPort)) used.add(`${p}/${t}`);
  }
  return [...used].sort((x, y) => parseInt(x) - parseInt(y) || x.localeCompare(y));
}

/** A controlled whole-number input that keeps empty or in-progress '-' text on screen until a complete integer is typed. */
function IntInput({
  value,
  onChange,
  allowNegative = false,
  placeholder = '0',
}: {
  value: number;
  onChange: (value: number) => void;
  allowNegative?: boolean;
  placeholder?: string;
}) {
  const [draft, setDraft] = useState(String(value));
  useEffect(() => { setDraft(String(value)); }, [value]);
  const pattern = allowNegative ? /^-?\d+$/ : /^\d+$/;
  return (
    <Input
      type="text"
      inputMode="numeric"
      className="font-mono"
      value={draft}
      placeholder={placeholder}
      onChange={(e) => {
        const text = e.target.value;
        const partial = text === '' || (allowNegative && text === '-');
        if (!partial && !pattern.test(text)) return;
        setDraft(text);
        if (pattern.test(text)) onChange(Number.parseInt(text, 10));
      }}
    />
  );
}

export function ServerNode({ id, data, selected }: NodeProps) {
  const d = data as unknown as ServerData;
  const update = useUpdate<ServerData>(id);
  const wildcard = d.domain.startsWith('*.');
  const base = wildcard ? d.domain.slice(2).toLowerCase() : '';
  const occupied = useOccupiedPorts(id);
  const endpoints = useClientEndpoints(id, d);
  const advanced = (key: keyof typeof SERVER_DEFAULTS, label: string) => (
    <Field label={label} key={key}>
      <Input className="font-mono" value={d[key] ?? ''} placeholder={SERVER_DEFAULTS[key]} spellCheck={false} onChange={e => update({ [key]: e.target.value })} />
    </Field>
  );

  return (
    <NodeShell
      id={id}
      title={d.name || 'Server'}
      subtitle={d.enabled ? d.domain || d.ip || 'Address not set' : 'Disabled: not generated, deployed, or in subscriptions'}
      icon={<Server />}
      kind="server"
      selected={selected}
      width={340}
      dimmed={!d.enabled}
      headerExtra={(
        <label className="mr-1 flex cursor-pointer items-center gap-1.5 text-[11px] text-muted-foreground" title={d.enabled ? 'Disable: keep the config, but do not generate, deploy, or include in subscriptions' : 'Enable'}>
          {d.enabled ? 'Enabled' : 'Disabled'}
          <Switch checked={d.enabled} onCheckedChange={enabled => update({ enabled })} />
        </label>
      )}
      inputs={[
        { id: 'in', label: 'Proxy nodes', tone: handleTone('server', 'in', 'in') },
        { id: 'member', label: 'Used by exit group', tone: handleTone('server', 'in', 'member') },
      ]}
      outputs={[{ id: 'nodes', label: 'Client nodes', tone: handleTone('server', 'out', 'nodes') }]}
    >
      <div className="grid grid-cols-2 gap-2.5">
        <Field label="Name">
          <Input value={d.name} placeholder="SG" onChange={e => update({ name: e.target.value })} />
        </Field>
        <Field label="SSH alias">
          <Input className="font-mono" value={d.ssh} placeholder="singapore" spellCheck={false} onChange={e => update({ ssh: e.target.value })} />
        </Field>
      <label className="flex cursor-pointer items-center justify-between gap-2" title="Every command on this server (docker, ufw, writing the config) runs through sudo. If sudo asks for a password, you enter it in the Deploy panel; it is never saved">
        <span className="text-[11px] text-muted-foreground">Run commands with sudo (ssh user is not root)</span>
        <Switch checked={!!d.sudo} onCheckedChange={sudo => update({ sudo })} />
      </label>
      </div>
      <Field label="Weight" hint="Heavier servers come first in client lists; equal weights sort by name">
        <IntInput value={d.weight} allowNegative onChange={weight => update({ weight })} />
      </Field>
      <Field label="Domain">
        <Input
          className="font-mono"
          value={d.domain}
          placeholder="cdn-us.example.com"
          spellCheck={false}
          onChange={e => update({ domain: e.target.value })}
        />
      </Field>
      <Field label="IP (optional)" hint="Clients connect to this address when there is no domain">
        <Input className="font-mono" value={d.ip} placeholder="203.0.113.10" spellCheck={false} onChange={e => update({ ip: e.target.value })} />
      </Field>
      {occupied.length > 0 && (
        <div className="flex flex-col gap-1 rounded-lg bg-muted/30 px-2.5 py-1.5">
          <span className="text-[11px] text-muted-foreground">Ports in use (TCP and UDP do not conflict)</span>
          <div className="flex flex-wrap gap-1">
            {occupied.map(item => (
              <span key={item} className={cn('rounded-md border px-1.5 py-px font-mono text-[11px]', item.endsWith('/udp') ? TRANSPORT_STYLE.udp : TRANSPORT_STYLE.tcp)}>{item}</span>
            ))}
          </div>
        </div>
      )}
      <div className="flex flex-col gap-2 border-t pt-2.5">
        <label className="flex cursor-pointer items-center justify-between gap-2" title="When off, no config is generated for this server and it cannot be deployed; its nodes still go into subscriptions">
          <span className="text-[11px] text-muted-foreground">Generate server config (deployable)</span>
          <Switch checked={d.generate} onCheckedChange={generate => update({ generate })} />
        </label>
        {d.generate && <ServerOutput id={id} name={d.name} data={d} />}
        {d.generate && (
          <Button size="xs" variant="outline" className="self-start" disabled={!d.ssh.trim() || !d.enabled} onClick={() => useUiStore.getState().openDeploy([d.name])} title={!d.ssh.trim() ? 'Set an SSH alias first' : !d.enabled ? 'Server is disabled' : 'Open the deploy panel for this server only (asks for confirmation first)'}>
            <Rocket />Deploy this server…
          </Button>
        )}
      </div>
      <Advanced title="Advanced (wildcard, certificate, container, paths)">
        <Field
          label="Wildcard domain rule"
          hint={wildcard
            ? <>Port 8400 → <code className="text-emerald-300">{hostName(d.hostRule || '{port}', base, 'trojan', 8400)}:8400</code>; available: {'{port}'} {'{protocol}'}</>
            : <>Optional. With a wildcard domain such as <code>*.sg.example.com</code>, each port gets its own domain: <code>{'{port}'}</code> → <code>8400.sg.example.com</code></>}
        >
          <Input className="font-mono" value={d.hostRule} placeholder="{port}" spellCheck={false} disabled={!wildcard} onChange={e => update({ hostRule: e.target.value })} />
        </Field>
        {endpoints.length > 0 && (
          <div className="flex flex-col gap-0.5 rounded-lg bg-emerald-500/5 px-2.5 py-1.5">
            <span className="text-[11px] text-emerald-300/80">Client endpoints</span>
            {endpoints.slice(0, 8).map(item => <span key={item} className="truncate font-mono text-[11px] text-emerald-200/90" title={item}>{item}</span>)}
            {endpoints.length > 8 && <span className="text-[11px] text-muted-foreground/70">…{endpoints.length} total</span>}
          </div>
        )}
        <label className="flex items-center justify-between gap-2">
          <span className="text-[11px] text-muted-foreground">Clients skip certificate verification (self-signed)</span>
          <Switch checked={d.skipVerify} onCheckedChange={skipVerify => update({ skipVerify })} />
        </label>
        {d.skipVerify && <p className="text-[11px] text-amber-300">Certificate verification is disabled. Clients cannot authenticate the server; use a trusted certificate and turn this off when possible.</p>}
        {!d.skipVerify && <p className="text-[11px] text-muted-foreground">Clients require a trusted certificate matching the server domain. Self-signed certificates need to be trusted by each client.</p>}
        {advanced('singboxContainer', 'sing-box container')}
        {advanced('singboxPath', 'sing-box config path')}
        {advanced('certPath', 'Certificate path')}
        {advanced('keyPath', 'Private key path')}
      </Advanced>
    </NodeShell>
  );
}

// ---------------------------------------------------------------- exits

export function DirectNode({ id, selected }: NodeProps) {
  return (
    <NodeShell
      id={id}
      title="Direct exit"
      subtitle="Connects out directly from the server"
      icon={<ArrowRightToLine />}
      kind="direct"
      selected={selected}
      width={260}
      inputs={[{ id: 'in', label: 'Proxies using this exit', tone: handleTone('direct', 'in', 'in') }]}
    >
      <p className="text-[11px] leading-snug text-muted-foreground">No other proxy in between. Proxies with no exit connected are direct by default; connecting here just makes that explicit, for use in sets and splits.</p>
    </NodeShell>
  );
}

export function WarpNode({ id, data, selected }: NodeProps) {
  const d = data as unknown as WarpData;
  const update = useUpdate<WarpData>(id);
  return (
    <NodeShell id={id} title="WARP exit" subtitle="socks5" icon={<Cloud />} kind="warp" selected={selected} width={260} inputs={[{ id: 'in', label: 'Proxies using this exit', tone: handleTone('warp', 'in', 'in') }]}>
      <div className="grid grid-cols-[1fr_88px] gap-2.5">
        <Field label="Address">
          <Input className="font-mono" value={d.host} onChange={e => update({ host: e.target.value })} />
        </Field>
        <Field label="Port">
          <IntInput value={d.port} placeholder="2080" onChange={port => update({ port })} />
        </Field>
      </div>
    </NodeShell>
  );
}

const RELAY_PROTOCOLS = CLIENT_PROTOCOLS;
const RELAY_MODES = [
  { value: 'urltest' as const, label: 'Auto, fastest (urltest)' },
  { value: 'selector' as const, label: 'Manual (selector)' },
];

export function RelayNode({ id, data, selected }: NodeProps) {
  const d = data as unknown as RelayData;
  const update = useUpdate<RelayData>(id);
  const relayInfo = useResultStore(s => s.result.relays.find(r => r.nodeId === id)); // stable reference, unlike `?? []`
  const members = relayInfo?.members ?? [];
  const total = members.reduce((sum, m) => sum + m.nodes, 0);
  return (
    <NodeShell
      id={id}
      title="Exit group"
      subtitle={`${d.mode} · ${d.name}`}
      icon={<Waypoints />}
      kind="relay"
      selected={selected}
      width={290}
      inputs={[{ id: 'in', label: 'Proxies using this exit', tone: handleTone('relay', 'in', 'in') }]}
      outputs={[{ id: 'members', label: 'Member servers', tone: handleTone('relay', 'out', 'members') }]}
    >
      <Field label="Outbound tag" hint="Name used when routing to this exit group">
        <Input className="font-mono" value={d.name} spellCheck={false} onChange={e => update({ name: e.target.value })} />
      </Field>
      <Field label="Selection">
        <Select value={d.mode} options={RELAY_MODES} onValueChange={mode => update({ mode })} />
      </Field>
      <Field label="Member protocols">
        <div className="flex flex-wrap gap-1.5">
          {RELAY_PROTOCOLS.map((protocol) => {
            const on = d.protocols.includes(protocol);
            return (
              <button
                key={protocol}
                type="button"
                onClick={() => update({ protocols: on ? d.protocols.filter(p => p !== protocol) : [...d.protocols, protocol] })}
                className={cn('cursor-pointer rounded-full border px-2.5 py-0.5 text-[11px] transition-colors', on ? 'border-primary/50 bg-primary/15 text-primary' : 'border-input text-muted-foreground hover:bg-accent')}
              >
                {protocol}
              </button>
            );
          })}
        </div>
      </Field>
      <div className="flex flex-col gap-1 rounded-lg bg-muted/30 px-2.5 py-1.5">
        <span className="text-[11px] text-muted-foreground">Members = nodes on connected servers that do not go through an exit group (one per port)</span>
        {members.length === 0
          ? <span className="text-[11px] text-muted-foreground/70">Connect “Member servers” to a server’s “Used by exit group”</span>
          : members.map(m => (
              <span key={m.server} className={cn('font-mono text-[11px]', m.nodes === 0 ? 'text-red-300' : 'text-foreground/80')}>{m.server} · {m.nodes} nodes</span>
            ))}
        {members.length > 0 && <span className="text-[11px] text-muted-foreground">{total} total</span>}
      </div>
    </NodeShell>
  );
}

// ---------------------------------------------------------------- deploy sets and exit sets

/** What the backend says a deploy set or exit set carries (how many proxies reach it, and where it sends them); a stable reference, or undefined until the first compile. */
function useHub(id: string) {
  return useResultStore(s => s.result.hubs.find(h => h.nodeId === id));
}

/** Many proxies share one deployment: connect the proxies' "deploy" to the set, and the set to the servers. */
export function DeployHubNode({ id, data, selected }: NodeProps) {
  const d = data as unknown as HubData;
  const update = useUpdate<HubData>(id);
  const info = useHub(id);
  return (
    <NodeShell
      id={id}
      title={d.name || 'Deploy set'}
      subtitle="Proxies deployed together to the servers below"
      icon={<Boxes />}
      kind="deployHub"
      selected={selected}
      width={260}
      inputs={[{ id: 'in', label: info ? `Proxies · ${info.proxies}` : 'Proxies', tone: handleTone('deployHub', 'in', 'in') }]}
      outputs={[{ id: 'out', label: info ? `Deploy to servers · ${info.targets.length}` : 'Deploy to servers', tone: handleTone('deployHub', 'out', 'out') }]}
    >
      <Field label="Name (optional)">
        <Input value={d.name} placeholder="Deploy set" onChange={e => update({ name: e.target.value })} />
      </Field>
      <p className="text-[11px] leading-snug text-muted-foreground">Connect proxies’ “Deploy” output here, and connect the set to servers: every proxy in the set deploys to those servers. Sets can be chained into other deploy sets.</p>
    </NodeShell>
  );
}

/** Many proxies share one exit: connect the proxies' "exit" to the set, and the set to the exit. */
export function ExitHubNode({ id, data, selected }: NodeProps) {
  const d = data as unknown as HubData;
  const update = useUpdate<HubData>(id);
  const info = useHub(id);
  return (
    <NodeShell
      id={id}
      title={d.name || 'Exit set'}
      subtitle="Proxies that share one exit"
      icon={<GitMerge />}
      kind="exitHub"
      selected={selected}
      width={260}
      inputs={[{ id: 'in', label: info ? `Proxies · ${info.proxies}` : 'Proxies', tone: handleTone('exitHub', 'in', 'in') }]}
      outputs={[{ id: 'out', label: !info ? 'Exit' : info.targets.length > 0 ? `Exit · ${info.targets.join(', ')}` : 'Exit · not connected (default direct)', tone: handleTone('exitHub', 'out', 'out') }]}
    >
      <Field label="Name (optional)">
        <Input value={d.name} placeholder="Exit set" onChange={e => update({ name: e.target.value })} />
      </Field>
      <p className="text-[11px] leading-snug text-muted-foreground">Connect proxies’ “Exit” output here, and connect the set to Direct / WARP / exit group (or to another exit set). Proxies that go direct need no exit connection.</p>
    </NodeShell>
  );
}

// ---------------------------------------------------------------- group

/**
 * Every exit a node can use in this graph: direct, each WARP node, each exit group. The selector returns strings, not
 * objects: zustand v5 re-renders forever when a selector builds new objects on every call.
 */
function useExits(): Array<{ key: string; label: string }> {
  const rows = useGraphStore(useShallow((s) => {
    const exits = ['direct\tDirect'];
    for (const n of s.nodes) {
      if (n.type === 'warp') exits.push(`warp:${n.id}\tWARP`);
      if (n.type === 'relay') exits.push(`relay:${n.id}\t${(n.data as unknown as RelayData).name || 'Exit group'}`);
    }
    return exits;
  }));
  return rows.map((row) => {
    const [key = '', label = ''] = row.split('\t');
    return { key, label };
  });
}

const SPLIT_MODE_OPTIONS = SPLIT_MODES.map(value => ({ value, label: SPLIT_MODE_LABELS[value] }));

/** Every deploy set in this graph, as outputs of a split by set. Strings, for the same reason as useExits. */
function useDeploySets(): Array<{ key: string; label: string }> {
  const rows = useGraphStore(useShallow(s => s.nodes
    .filter(n => n.type === 'deployHub')
    .map(n => `${n.id}\t${(n.data as unknown as HubData).name?.trim() || 'Deploy set'}`)));
  return rows.map((row) => {
    const [key = '', label = ''] = row.split('\t');
    return { key, label };
  });
}

const SPLIT_HINTS: Record<SplitMode, string> = {
  exit: 'One output per exit. Connect the exits you need to a “Client subscription” (or to another split to divide them further), which then contains only the nodes going through that exit. Unconnected outputs are not published.',
  protocol: 'One output per protocol. Connect the ones you need to a subscription.',
  transport: 'One output for TCP and one for UDP. Snell and Shadowsocks listen on both, so they are in both.',
  port: 'Each rule is an output; Other takes the nodes no rule matches. A node goes to the first rule that matches its port.',
  set: 'One output per deploy set, for the proxies deployed through it (a proxy in a chain of sets is in each of them). Proxies wired to a server without a set are in “No deploy set”.',
  name: 'Each rule is an output; Other takes the rest. Patterns use * and ? and match the client node name (e.g. HK-*). A node goes to the first rule that matches.',
};

/** The outputs a split of this mode has, as the canvas draws them (the backend's preview has the same keys). */
function splitOutputs(mode: SplitMode, rules: string[], exits: Array<{ key: string; label: string }>, sets: Array<{ key: string; label: string }>): Array<{ key: string; label: string }> {
  switch (mode) {
    case 'exit': return exits;
    case 'protocol': return CLIENT_PROTOCOLS.map(protocol => ({ key: protocol, label: PROTOCOL_TITLES[protocol] }));
    case 'transport': return [{ key: 'tcp', label: 'TCP' }, { key: 'udp', label: 'UDP' }];
    case 'set': return [...sets, { key: '', label: 'No deploy set' }];
    default: return [...new Set(rules)].map(rule => ({ key: rule, label: rule })).concat({ key: '', label: 'Other' });
  }
}

/** Rules, one per line. Like the ports box, edits are committed on blur, so a half-typed pattern does not rewire anything. */
function RulesInput({ value, placeholder, onCommit }: { value: string[]; placeholder: string; onCommit: (rules: string[]) => void }) {
  const text = value.join('\n');
  const [draft, setDraft] = useState(text);
  useEffect(() => setDraft(text), [text]);
  return (
    <Textarea
      rows={3}
      value={draft}
      placeholder={placeholder}
      spellCheck={false}
      onChange={e => setDraft(e.target.value)}
      onBlur={() => {
        const rules = draft.split('\n').map(rule => rule.trim()).filter(Boolean);
        if (rules.join('\n') !== text) onCommit(rules);
        setDraft(rules.join('\n'));
      }}
    />
  );
}

export function SplitNode({ id, data, selected }: NodeProps) {
  const d = data as unknown as SplitData;
  const update = useUpdate<SplitData>(id);
  const mode = d.mode ?? 'exit';
  const rules = d.rules ?? [];
  const exits = useExits();
  const sets = useDeploySets();
  const outputs = splitOutputs(mode, rules, exits, sets);
  const info = useResultStore(s => s.result.splits.find(g => g.nodeId === id)); // a stable reference (or undefined)
  const counted = (key: string) => info?.outputs.find(o => o.key === key)?.nodes ?? 0;
  // What feeds this split: servers, or the outputs of other splits.
  const servers = useGraphStore(useShallow(s => s.edges.filter(e => e.target === id).map((e) => {
    const from = s.nodes.find(n => n.id === e.source);
    if (from?.type === 'split') {
      const upstream = from.data as unknown as SplitData;
      return upstream.name || 'Split';
    }
    const server = from?.data as unknown as ServerData | undefined;
    return `${server?.name || '?'}${server?.enabled === false ? ' (disabled)' : ''}`;
  })));
  const modeLabel = SPLIT_MODE_LABELS[mode].toLowerCase();
  return (
    <NodeShell
      id={id}
      title={d.name || 'Split'}
      subtitle={`Splits the nodes of connected servers by ${modeLabel}`}
      icon={<Split />}
      kind="split"
      selected={selected}
      width={280}
      inputs={[{ id: 'in', label: 'Client nodes', tone: handleTone('split', 'in', 'in') }]}
      outputs={outputs.map(out => ({
        id: splitHandle(mode, out.key),
        label: `${out.label} · ${counted(out.key)} nodes`,
        tone: handleTone('split', 'out', splitHandle(mode, out.key)),
      }))}
    >
      <Field label="Name (optional)">
        <Input value={d.name} placeholder="Split" onChange={e => update({ name: e.target.value })} />
      </Field>
      <Field label="Divide by">
        <Select value={mode} options={SPLIT_MODE_OPTIONS} onValueChange={m => update({ mode: m })} />
      </Field>
      {(mode === 'port' || mode === 'name') && (
        <Field label="Rules, one per line (first match wins)">
          <RulesInput value={rules} placeholder={mode === 'port' ? '443\n8000-8999' : 'HK-*\n*-Trojan-*'} onCommit={list => update({ rules: list })} />
        </Field>
      )}
      <p className="text-[11px] leading-snug text-muted-foreground">
        {servers.length === 0 ? 'Connect servers (or another split) first.' : <>From <span className="font-mono text-foreground/80">{servers.join(' ')}</span>.</>} {SPLIT_HINTS[mode]}
      </p>
      {info && (
        <Advanced title="Preview: the nodes in each output">
          <div className="flex flex-col gap-2">
            {info.outputs.map(out => (
              <div key={out.handle}>
                <div className="text-[11px] font-medium">{out.label} <span className="font-normal text-muted-foreground">· {out.nodes}</span></div>
                {out.names.length > 0 && <div className="break-all font-mono text-[10.5px] leading-snug text-muted-foreground">{out.names.join(', ')}</div>}
              </div>
            ))}
          </div>
        </Advanced>
      )}
    </NodeShell>
  );
}

// ---------------------------------------------------------------- output files

/** What a generating server produces: the ports ufw keeps open on deploy, and the optional local copy of its config. */
function ServerOutput({ id, name, data }: { id: string; name: string; data: ServerData }) {
  const open = useResultStore(s => s.result.publicPorts.find(p => p.server === name));
  return (
    <>
      {open && open.ports.length > 0 && (
        <p className="text-[11px] leading-snug text-amber-200/90"><span className="font-semibold">Opened on deploy (ufw): </span><span className="font-mono">{open.ports.join(' ')}</span><span className="text-muted-foreground">; 22/80/443 untouched</span></p>
      )}
      <OutputFiles id={id} data={data} hint={<>Writes <code>&lt;dir&gt;/config.json</code>; <code>~</code> is the home directory, relative paths start from <code>~/.config/proxygen</code></>} />
    </>
  );
}

/** Also write a node's generated files to a local directory: the path, an explicit "write now", and auto-write on save. */
function OutputFiles({ id, data, hint }: { id: string; data: { dir: string; autoWrite: boolean }; hint: ReactNode }) {
  const update = useUpdate<{ dir: string; autoWrite: boolean }>(id);
  const planned = useResultStore(s => s.result.writes.filter(w => w.nodeId === id).length);
  const write = async () => {
    try {
      const { nodes, edges } = useGraphStore.getState();
      const { written } = await writeFiles(toGraph(nodes, edges), [id]);
      toast.success(written.length === 0 ? 'No files to write (connect a server first)' : `Wrote ${written.length} file${written.length === 1 ? '' : 's'}`, { description: written[0]?.path.replace(/\/[^/]*$/, '') });
    } catch (error) {
      toast.error(`Write failed: ${error instanceof Error ? error.message : String(error)}`);
    }
  };
  return (
    <div className="flex flex-col gap-2 border-t pt-2.5">
      <Field label="Output directory" hint={hint}>
        <Input className="font-mono" value={data.dir} placeholder="Leave empty to skip writing, e.g. ~/sing-box" spellCheck={false} onChange={e => update({ dir: e.target.value })} />
      </Field>
      {data.dir.trim() !== '' && (
        <div className="flex items-center justify-between gap-2">
          <label className="flex cursor-pointer items-center gap-2 text-[11px] text-muted-foreground" title="Rewrites these files on every save (when there are no errors); the files contain passwords">
            <Switch checked={data.autoWrite} onCheckedChange={autoWrite => update({ autoWrite })} />Write on save
          </label>
          <Button size="xs" variant="outline" disabled={planned === 0} onClick={() => void write()} title={planned === 0 ? 'Files can be written only when a server is connected and the graph has no errors' : undefined}>Write {planned} files</Button>
        </div>
      )}
    </div>
  );
}

const FORMATS: Array<{ id: SubscriptionData['formats'][number]; label: string }> = [
  { id: 'singbox', label: 'sing-box' },
  { id: 'clash', label: 'Clash' },
  { id: 'surge', label: 'Surge' },
];

export function SubscriptionNode({ id, data, selected }: NodeProps) {
  const d = data as unknown as SubscriptionData;
  const update = useUpdate<SubscriptionData>(id);
  const servers = useGraphStore(useShallow(s => Array.from(new Set(s.edges.filter(e => e.target === id).map((e) => {
    const src = s.nodes.find(n => n.id === e.source);
    if (!src) return '?';
    if (src.type === 'split') {
      const splitName = (src.data as { name?: string }).name?.trim();
      return splitName ? `${splitName} (split)` : 'Split';
    }
    const server = src.data as unknown as ServerData | undefined;
    return `${server?.name || '?'}${server?.enabled === false ? ' (disabled)' : ''}`;
  })))));
  return (
    <NodeShell id={id} title="Client subscription" subtitle={d.group} icon={<Rss />} kind="subscription" selected={selected} width={290} inputs={[{ id: 'in', label: 'Client nodes', tone: handleTone('subscription', 'in', 'in') }]}>
      <Field label="File name" hint="Output file, e.g. client/sing-box/<name>.json">
        <Input className="font-mono" value={d.group} spellCheck={false} onChange={e => update({ group: e.target.value })} />
      </Field>
      <p className="-mt-1 text-[11px] leading-snug text-muted-foreground">
        {servers.length === 0 ? 'Connect servers: the subscription includes all nodes on the connected servers' : <>Includes nodes on <span className="font-mono text-foreground/80">{servers.join(', ')}</span></>}
      </p>
      <Field label="Protocols">
        <div className="flex flex-wrap gap-1.5">
          {RELAY_PROTOCOLS.map((protocol) => {
            const on = d.protocols.includes(protocol);
            return (
              <button
                key={protocol}
                type="button"
                onClick={() => update({ protocols: on ? d.protocols.filter(p => p !== protocol) : [...d.protocols, protocol] })}
                className={cn('cursor-pointer rounded-full border px-2.5 py-0.5 text-[11px] transition-colors', on ? 'border-emerald-500/40 bg-emerald-500/15 text-emerald-300' : 'border-input text-muted-foreground hover:bg-accent')}
              >
                {protocol}
              </button>
            );
          })}
        </div>
      </Field>
      <Field label="Formats">
        <div className="flex flex-wrap gap-1.5">
          {FORMATS.map((format) => {
            const on = d.formats.includes(format.id);
            return (
              <button
                key={format.id}
                type="button"
                onClick={() => update({ formats: on ? d.formats.filter(f => f !== format.id) : [...d.formats, format.id] })}
                className={cn('cursor-pointer rounded-full border px-2.5 py-0.5 text-[11px] transition-colors', on ? 'border-emerald-500/40 bg-emerald-500/15 text-emerald-300' : 'border-input text-muted-foreground hover:bg-accent')}
              >
                {format.label}
              </button>
            );
          })}
        </div>
      </Field>
      <OutputFiles id={id} data={d} hint={<>Written in the selected formats as <code>&lt;dir&gt;/{d.group}.json | .yaml | .conf</code></>} />
      <Advanced title={`Extra nodes (${d.extra.length})`}>
        <JsonField
          label="Nodes appended as-is"
          rows={6}
          value={d.extra}
          validate={(v) => {
            if (!Array.isArray(v)) return 'Must be a JSON array of extra node objects';
            for (const item of v) {
              if (!item || typeof item !== 'object' || Array.isArray(item) || typeof (item as { name?: unknown }).name !== 'string' || !(item as { name: string }).name.trim()) {
                return 'Each extra node must be an object with a non-empty string "name"';
              }
            }
            return '';
          }}
          hint='[{ "name", "singbox": {...}, "clash": {...}, "surge": "..." }]'
          onChange={value => update({ extra: (Array.isArray(value) ? value : []) as ExtraNode[] })}
        />
      </Advanced>
    </NodeShell>
  );
}

export const NODE_TYPES = {
  proxy: ProxyNode,
  server: ServerNode,
  warp: WarpNode,
  relay: RelayNode,
  deployHub: DeployHubNode,
  exitHub: ExitHubNode,
  split: SplitNode,
  direct: DirectNode,
  frame: FrameNode,
  subscription: SubscriptionNode,
};

export const NODE_META = {
  proxy: { label: 'Proxy', icon: Network, hint: 'trojan / hysteria2 / anytls / snell / vless / vmess / shadowsocks / tuic' },
  server: { label: 'Server', icon: Server, hint: 'IP + domain or wildcard domain' },
  direct: { label: 'Direct exit', icon: ArrowRightToLine, hint: 'Connects out directly from the server' },
  warp: { label: 'WARP exit', icon: Cloud, hint: 'socks5 exit' },
  relay: { label: 'Exit group', icon: Waypoints, hint: 'Uses nodes from other servers as its exit' },
  deployHub: { label: 'Deploy set', icon: Boxes, hint: 'Several proxies deploy together to some servers' },
  exitHub: { label: 'Exit set', icon: GitMerge, hint: 'Several proxies share one exit' },
  split: { label: 'Split', icon: Split, hint: 'Splits nodes by exit, protocol, transport, port, name, or deploy set' },
  frame: { label: 'Frame', icon: SquareDashed, hint: 'Box for tidying the canvas' },
  subscription: { label: 'Client subscription', icon: Rss, hint: 'Server → subscription file' },
} as const;

/** The "add node" menu, in groups: one per category, the same ones that give the cards their colours. */
export const ADD_GROUPS: Array<{ title: string; kinds: NodeKind[] }> = CATEGORIES.map(category => ({
  title: CATEGORY_LABELS[category],
  kinds: (Object.keys(CATEGORY_OF) as Array<keyof typeof CATEGORY_OF>).filter(kind => CATEGORY_OF[kind] === category),
}));
