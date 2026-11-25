export type JsonObject = Record<string, unknown>;

export type NodeKind = 'proxy' | 'server' | 'direct' | 'warp' | 'relay' | 'deployHub' | 'exitHub' | 'split' | 'frame' | 'subscription';

/** The protocols a server can run for clients (the Go side's clientProtocols). */
export const CLIENT_PROTOCOLS = ['trojan', 'hysteria2', 'anytls', 'snell', 'vless', 'vmess', 'shadowsocks', 'tuic'] as const;
export type ClientProtocol = (typeof CLIENT_PROTOCOLS)[number];

/** What a new subscription or exit group starts with: all client protocols by default. */
export const DEFAULT_CLIENT_PROTOCOLS: readonly ClientProtocol[] = CLIENT_PROTOCOLS;

export type ProxyProtocol = ClientProtocol | 'mixed' | 'socks';

export const PROXY_PROTOCOLS: readonly ProxyProtocol[] = [...CLIENT_PROTOCOLS, 'socks', 'mixed'];

/** The ciphers of shadowsocks; the 2022 ones take a base64 key of a fixed size, the others any password. */
export const SHADOWSOCKS_METHODS = ['2022-blake3-aes-128-gcm', '2022-blake3-aes-256-gcm', '2022-blake3-chacha20-poly1305', 'aes-128-gcm', 'aes-256-gcm', 'chacha20-ietf-poly1305'] as const;

export const DEFAULT_HYSTERIA_MBPS = 100;
export const SURGE_IP_VERSIONS = ['v4-only', 'v6-only', 'dual', 'prefer-v4', 'prefer-v6', 'none'] as const;
export type SurgeIPVersion = (typeof SURGE_IP_VERSIONS)[number];
export const SURGE_BLOCK_QUIC = ['on', 'off', 'auto', 'none'] as const;
export type SurgeBlockQuic = (typeof SURGE_BLOCK_QUIC)[number];

/** Protocols that identify their users by UUID (and so have one), and protocols that authenticate with a password. */
export const usesUUID = (protocol: string) => protocol === 'vless' || protocol === 'vmess' || protocol === 'tuic';
export const takesPassword = (protocol: string) => protocol !== 'vless' && protocol !== 'vmess';

export interface ProxyData {
  protocol: ProxyProtocol;
  username: string;
  /** Password; the PSK for snell (sing-box 1.14+ serves Snell v6 itself) and the key of shadowsocks; unused by vless and vmess, and by the local entries (mixed, socks), where username + password are an optional login. */
  password: string;
  /** The user id of vless, vmess and tuic. */
  uuid?: string;
  /** The cipher of shadowsocks. */
  method?: string;
  /** Hysteria2 Brutal bandwidth in Mbps; omitted defaults to 100, 0 disables Brutal (BBR). */
  upMbps?: number;
  downMbps?: number;
  /** Surge per-proxy ip-version; omitted defaults to v4-only, "none" omits it. */
  ipVersion?: SurgeIPVersion;
  /** Surge per-proxy block-quic; omitted defaults to on, "none" omits it. */
  blockQuic?: SurgeBlockQuic;
  /** Public ports: `443`, `989, 1989` or `9000-9005`. One inbound and one client node per port. */
  ports: string;
  /** Extra native sing-box inbound fields (advanced). */
  options?: JsonObject;
  /** Include this node in the client subscriptions of the servers it runs on. */
  publish: boolean;
  /** Added to the weight of the server it runs on to order its client nodes in every list; may be negative. Omitted is 0. */
  weight?: number;
  /** Replaces the protocol part of its client node names (`SG-<label>-8400` instead of `SG-Trojan-8400`). Empty uses the protocol. */
  label?: string;
  /** Base name of the files written for this node (`proxy/<format>/<name>`); empty uses the protocol and ports. */
  name?: string;
  /** Client formats its client nodes are also written in. Empty writes none. */
  formats?: Array<'singbox' | 'clash' | 'surge'>;
  /** Also write those files to this directory. Empty writes nothing. */
  dir?: string;
  /** Rewrite those files whenever a valid graph is saved. */
  autoWrite?: boolean;
}

export interface ServerData {
  /** Off keeps the configuration but pauses the server: nothing is generated, deployed or published for it. */
  enabled: boolean;
  /** Short name, used in client node names and file paths, e.g. "US". */
  name: string;
  /** Orders the server's nodes in every client list; a node's weight is this plus its proxy's. The heavier node comes first; ties sort by server, then node name. */
  weight: number;
  ip: string;
  /**
   * What clients connect to: a domain (`cdn-us.example.com`), or a wildcard (`*.sg.example.com`) that gives every port
   * its own name through `hostRule`. Empty means the IP.
   */
  domain: string;
  /** ssh host alias used by `deploy`. */
  ssh: string;
  /** Run every remote command through `sudo -n` (the ssh user is not root; passwordless sudo required). */
  sudo?: boolean;
  /**
   * Wildcard domains only: the host name of every port, with `{port}` and `{protocol}` replaced, in front of the
   * wildcard's base: `{port}` on `*.sg.example.com` gives `8400.sg.example.com`.
   */
  hostRule: string;
  /** Clients skip certificate verification (the server certificate is self-signed). */
  skipVerify: boolean;
  /** Advanced; empty means the default. */
  singboxContainer: string;
  singboxPath: string;
  certPath: string;
  keyPath: string;
  /** Render the server's sing-box config (and let it be deployed). On by default. */
  generate: boolean;
  /** Also write the config as a file: `<dir>/config.json`. Empty writes nothing. */
  dir: string;
  /** Rewrite that file whenever a valid graph is saved. */
  autoWrite: boolean;
}

/** The plain exit: traffic leaves the server itself, through no other proxy. Proxies with no exit wired use it too. */
export type DirectData = Record<string, never>;

export interface WarpData {
  host: string;
  port: number;
}

export interface RelayData {
  /** sing-box urltest outbound tag, e.g. "ucloud-out". */
  name: string;
  /** Which of the connected servers' proxies join the group. */
  protocols: ClientProtocol[];
  /** urltest picks the fastest member automatically; selector leaves the choice to the client (first member by default). */
  mode: 'urltest' | 'selector';
}

/**
 * How a split divides the nodes of the connected servers. Every output feeds a subscription, and its handle is
 * `<mode>:<key>` (see splitHandle). The rule modes have one output per rule, plus `other` for the nodes no rule catches.
 *  exit       where the traffic leaves: direct, WARP, an exit group
 *  protocol   one output per protocol
 *  transport  tcp and udp (snell and shadowsocks listen on both, so they are in both)
 *  port       rules: port numbers or ranges, e.g. 443 or 8000-8999; the first matching rule wins
 *  name       rules: glob patterns on the client node name, e.g. HK-*; the first matching rule wins
 *  set        one output per deploy set (a proxy is in every set it went through), and `other` for those in none
 */
export const SPLIT_MODES = ['exit', 'protocol', 'transport', 'port', 'name', 'set'] as const;
export type SplitMode = (typeof SPLIT_MODES)[number];
export const SPLIT_MODE_LABELS: Record<SplitMode, string> = {
  exit: 'Exit',
  protocol: 'Protocol',
  transport: 'TCP / UDP',
  port: 'Port rules',
  name: 'Name rules',
  set: 'Deploy set',
};

export interface SplitData {
  /** Only a label on the canvas. */
  name: string;
  /** How the nodes are divided; empty is `exit`. */
  mode?: SplitMode;
  /** The rules of the port and name modes, in order. */
  rules?: string[];
}

/** The mode a split node divides by (an unset mode splits by exit). */
export function splitModeOf(data: unknown): SplitMode {
  return (data as Partial<SplitData> | undefined)?.mode ?? 'exit';
}

/** The handle of one output of a split: its mode, a colon, then the key (`exit:direct`, `protocol:trojan`, `port:` for other). */
export function splitHandle(mode: SplitMode, key: string): string {
  return `${mode}:${key}`;
}

/** Whether a handle is an output of a split that divides by the mode it has now. */
export function isSplitOutput(data: unknown, handle: string): boolean {
  return handle.startsWith(`${splitModeOf(data)}:`);
}

/** Whether a wire out of a split still names one of its outputs. A removed port or name rule drops its wire; other modes keep every wire of that mode. */
export function splitWireKept(data: unknown, handle: string): boolean {
  const mode = splitModeOf(data);
  const prefix = `${mode}:`;
  if (!handle.startsWith(prefix)) return false;
  if (mode !== 'port' && mode !== 'name') return true;
  const key = handle.slice(prefix.length);
  return key === '' || ((data as SplitData).rules ?? []).includes(key);
}

/**
 * What a card does. Every kind of card belongs to one category and a category has one colour (see
 * nodes/categories.ts), so the canvas reads at a glance. A frame only holds cards of a single category, and
 * is drawn in that category's colour: there is no colour to pick.
 *  proxy   the proxies and the deploy sets that carry them to servers
 *  server  the servers they run on
 *  exit    where a proxy's traffic leaves: direct, WARP, exit groups, exit sets
 *  output  what the clients get: splits by exit, and subscriptions
 */
export const CATEGORIES = ['proxy', 'server', 'exit', 'output'] as const;
export type Category = (typeof CATEGORIES)[number];

export const CATEGORY_LABELS: Record<Category, string> = { proxy: 'Proxy', server: 'Server', exit: 'Exit', output: 'Output' };

export const CATEGORY_OF: Record<Exclude<NodeKind, 'frame'>, Category> = {
  proxy: 'proxy',
  deployHub: 'proxy',
  server: 'server',
  direct: 'exit',
  warp: 'exit',
  relay: 'exit',
  exitHub: 'exit',
  split: 'output',
  subscription: 'output',
};

/** The category of a kind of card; a frame belongs to none (it takes its members' category). */
export function categoryOf(kind: NodeKind): Category | undefined {
  return kind === 'frame' ? undefined : CATEGORY_OF[kind];
}

/**
 * A box drawn around cards of one category, only to keep the canvas tidy: it moves its members together and can be folded to its members' headers. It has no
 * effect on what is generated. Members point at it with `parentId` and store their position relative to it.
 */
export interface FrameData {
  title: string;
  width: number;
  height: number;
  /** Members show only their header and connection points, so the group takes less room. */
  collapsed: boolean;
}

/**
 * Merges the deployment (blue) and exit (amber) wires of many proxies into one: connect the proxies' outputs to the
 * collection, and its outputs to the servers / the exit. Everything connected to it is then handled in one place.
 */
export interface HubData {
  /** Only a label on the canvas. */
  name: string;
}

export interface ExtraNode {
  name: string;
  singbox?: JsonObject;
  clash?: JsonObject;
  surge?: string;
}

export interface SubscriptionData {
  /** File name, e.g. "selfhost". */
  group: string;
  formats: Array<'singbox' | 'clash' | 'surge'>;
  /** Only nodes of these protocols are included. */
  protocols: ClientProtocol[];
  /** Nodes generated elsewhere, appended verbatim. */
  extra: ExtraNode[];
  /** Also write the subscription files: `<dir>/<group>.json|yaml|conf`. Empty writes nothing. */
  dir: string;
  autoWrite: boolean;
}

export interface NodeDataMap {
  proxy: ProxyData;
  server: ServerData;
  direct: DirectData;
  warp: WarpData;
  relay: RelayData;
  deployHub: HubData;
  exitHub: HubData;
  split: SplitData;
  frame: FrameData;
  subscription: SubscriptionData;
}

export interface GraphNode<K extends NodeKind = NodeKind> {
  id: string;
  type: K;
  /** Absolute on the canvas, or relative to the frame named by `parentId`. */
  position: { x: number; y: number };
  data: NodeDataMap[K];
  /** The frame this node sits in. Frames themselves are never nested. */
  parentId?: string;
}

export interface GraphEdge {
  id: string;
  source: string;
  sourceHandle: string;
  target: string;
  targetHandle: string;
}

export interface Graph {
  version: 2;
  nodes: GraphNode[];
  edges: GraphEdge[];
}

export function emptyGraph(): Graph {
  return { version: 2, nodes: [], edges: [] };
}

export const SERVER_DEFAULTS = {
  singboxContainer: 'sing-box',
  singboxPath: '/etc/sing-box/config.json',
  // Every inbound uses this one self-signed certificate.
  certPath: '/etc/sing-box/cert.pem',
  keyPath: '/etc/sing-box/key.pem',
} as const;

export function defaultData<K extends NodeKind>(kind: K): NodeDataMap[K] {
  const data: NodeDataMap = {
    proxy: { protocol: 'trojan', username: '', password: '', ports: '443', publish: true },
    server: {
      enabled: true,
      name: '',
      weight: 0,
      ip: '',
      domain: '',
      ssh: '',
      hostRule: '{port}',
      skipVerify: false,
      singboxContainer: '',
      singboxPath: '',
      certPath: '',
      keyPath: '',
      generate: true,
      dir: '',
      autoWrite: false,
    },
    direct: {},
    warp: { host: '127.0.0.1', port: 2080 },
    relay: { name: 'relay-out', protocols: [...DEFAULT_CLIENT_PROTOCOLS], mode: 'urltest' },
    deployHub: { name: '' },
    exitHub: { name: '' },
    split: { name: '' },
    frame: { title: 'Group', width: 640, height: 420, collapsed: false },
    subscription: { group: 'selfhost', formats: ['singbox', 'clash', 'surge'], protocols: [...DEFAULT_CLIENT_PROTOCOLS], extra: [], dir: '', autoWrite: false },
  };
  return structuredClone(data[kind]);
}

let counter = 0;
export function newId(kind: NodeKind, taken: Iterable<string> = []): string {
  const used = new Set(taken);
  for (;;) {
    const id = `${kind}-${(Date.now() + counter++).toString(36).slice(-5)}${Math.random().toString(36).slice(2, 4)}`;
    if (!used.has(id)) return id;
  }
}

export function newNode<K extends NodeKind>(kind: K, position = { x: 0, y: 0 }, taken: Iterable<string> = []): GraphNode<K> {
  return { id: newId(kind, taken), type: kind, position, data: defaultData(kind) };
}

/**
 * The colour of every connection point, and the only thing that decides what may be wired to what: an output joins an
 * input of the same colour, and any such pair may be joined. The four colours are the four card categories (nodes/categories.ts
 * paints them), so a wire says what kind of thing it passes along:
 *  proxy   a proxy is deployed on a server (proxy or deploy set -> server or deploy set)
 *  exit    a proxy leaves through an exit (proxy or exit set -> direct, WARP, exit group or exit set)
 *  server  an exit group is made of a server's nodes (exit group -> server)
 *  output  a server's nodes go on to clients (server or split -> split or subscription)
 * A deploy set, an exit set and a split have an input and an output of the same colour, so any number of them chain.
 */
export type Tone = Category;

// The Go backend keeps the same list of connection points (connectionPoints in internal/graph/wires.go) to warn about wires that name any other one; change both together.
const HANDLE_TONES: Record<NodeKind, { in: Record<string, Tone>; out: Record<string, Tone> }> = {
  proxy: { in: {}, out: { deploy: 'proxy', egress: 'exit' } },
  server: { in: { in: 'proxy', member: 'server' }, out: { nodes: 'output' } },
  direct: { in: { in: 'exit' }, out: {} },
  warp: { in: { in: 'exit' }, out: {} },
  relay: { in: { in: 'exit' }, out: { members: 'server' } },
  deployHub: { in: { in: 'proxy' }, out: { out: 'proxy' } },
  exitHub: { in: { in: 'exit' }, out: { out: 'exit' } },
  // Whatever a split outputs is still a server's nodes on their way to clients, only narrowed, so it can feed another split.
  split: { in: { in: 'output' }, out: { '*': 'output' } },
  // A frame only tidies the canvas: no connection points at all.
  frame: { in: {}, out: {} },
  subscription: { in: { in: 'output' }, out: {} },
};

/** The colour of a connection point, or undefined when the node has no such point. */
function pointTone(kind: NodeKind, direction: 'in' | 'out', handle: string, data?: unknown): Tone | undefined {
  const table = HANDLE_TONES[kind][direction];
  // `*` stands for every output of a split: they all have a colon in them (`<mode>:<key>`), and only those of its current mode exist.
  if (kind === 'split' && direction === 'out') return isSplitOutput(data ?? {}, handle) ? table['*'] : undefined;
  return table[handle];
}

export function handleTone(kind: NodeKind, direction: 'in' | 'out', handle: string): Tone {
  const tone = HANDLE_TONES[kind][direction][handle] ?? (kind === 'split' && direction === 'out' && handle.includes(':') ? HANDLE_TONES.split.out['*'] : undefined);
  if (!tone) throw new Error(`${kind} has no ${direction} handle "${handle}"`);
  return tone;
}

/** Handle ids a node kind can have, for tooling and tests (a split has one output per key; `exit:direct` stands for them). */
export function handleIds(kind: NodeKind, direction: 'in' | 'out'): string[] {
  return Object.keys(HANDLE_TONES[kind][direction]).map(id => (id === '*' ? splitHandle('exit', 'direct') : id));
}

/** Whether an output may be wired to an input: the two points have the same colour. (Wiring a node to itself, or into a loop, is the store's call: see wouldLoop.) */
export function canConnect(
  source: Pick<GraphNode, 'type' | 'data'>,
  sourceHandle: string,
  target: Pick<GraphNode, 'type'>,
  targetHandle: string,
): boolean {
  const out = pointTone(source.type, 'out', sourceHandle, source.data);
  return out !== undefined && out === pointTone(target.type, 'in', targetHandle);
}

/** Whether a wire from `source` to `target` would close a circle: the target already leads back to the source. Deploy sets, exit sets and splits chain without limit, but not into themselves. */
export function wouldLoop(edges: ReadonlyArray<Pick<GraphEdge, 'source' | 'target'>>, source: string, target: string): boolean {
  if (source === target) return true;
  const seen = new Set<string>();
  const stack = [target];
  while (stack.length > 0) {
    const id = stack.pop()!;
    if (id === source) return true;
    if (seen.has(id)) continue;
    seen.add(id);
    for (const e of edges) if (e.source === id) stack.push(e.target);
  }
  return false;
}
