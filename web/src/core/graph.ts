export type JsonObject = Record<string, unknown>;

export type NodeKind = 'proxy' | 'server' | 'direct' | 'warp' | 'relay' | 'deployHub' | 'exitHub' | 'split' | 'frame' | 'subscription';

export type ProxyProtocol = 'trojan' | 'hysteria2' | 'anytls' | 'snell' | 'mixed' | 'socks';

export const PROXY_PROTOCOLS: readonly ProxyProtocol[] = ['trojan', 'hysteria2', 'anytls', 'snell', 'socks', 'mixed'];

export interface ProxyData {
  protocol: ProxyProtocol;
  username: string;
  /** Password; the PSK for snell (sing-box 1.14+ serves Snell v6 itself); unused by the local entries (mixed, socks), where username + password are an optional login. */
  password: string;
  /** Public ports: `443`, `989, 1989` or `9000-9005`. One inbound and one client node per port. */
  ports: string;
  /** Extra native sing-box inbound fields (advanced). */
  options?: JsonObject;
  /** Include this node in the client subscriptions of the servers it runs on. */
  publish: boolean;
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
  /** Orders the server's nodes in every client list: the heavier server comes first; equal weights sort by name. */
  weight: number;
  ip: string;
  /**
   * What clients connect to: a domain (`cdn-us.example.com`), or a wildcard (`*.sg.example.com`) that gives every port
   * its own name through `hostRule`. Empty means the IP.
   */
  domain: string;
  /** ssh host alias used by `deploy`. */
  ssh: string;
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
  protocols: Array<'trojan' | 'hysteria2' | 'anytls' | 'snell'>;
  /** urltest picks the fastest member automatically; selector leaves the choice to the client (first member by default). */
  mode: 'urltest' | 'selector';
}

/** Splits the nodes of the connected servers by the exit they use; each exit is an output that feeds a subscription. */
export interface SplitData {
  /** Only a label on the canvas. */
  name: string;
}

/**
 * What a card does. Every kind of card belongs to one category and a category has one colour (see
 * components/nodes/categories.ts), so the canvas reads at a glance. A frame only holds cards of a single category, and
 * is drawn in that category's colour: there is no colour to pick.
 *  proxy   the proxies and the deploy sets that carry them to servers
 *  server  the servers they run on
 *  exit    where a proxy's traffic leaves: direct, WARP, exit groups, exit sets
 *  output  what the clients get: splits by exit, and subscriptions
 */
export const CATEGORIES = ['proxy', 'server', 'exit', 'output'] as const;
export type Category = (typeof CATEGORIES)[number];

export const CATEGORY_LABELS: Record<Category, string> = { proxy: 'Proxy', server: 'Server', exit: 'Egress', output: 'Output' };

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

export interface ServerConfigData {
  /** Also write the connected servers' configs as files: `<dir>/<server>/config.json`. Empty writes nothing. */
  dir: string;
  /** Rewrite the files whenever a valid graph is saved. */
  autoWrite: boolean;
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
  protocols: Array<'trojan' | 'hysteria2' | 'anytls' | 'snell'>;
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
      skipVerify: true,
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
    relay: { name: 'relay-out', protocols: ['trojan', 'hysteria2', 'anytls', 'snell'], mode: 'urltest' },
    deployHub: { name: '' },
    exitHub: { name: '' },
    split: { name: '' },
    frame: { title: 'Group', width: 640, height: 420, collapsed: false },
    subscription: { group: 'selfhost', formats: ['singbox', 'clash', 'surge'], protocols: ['trojan', 'hysteria2', 'anytls', 'snell'], extra: [], dir: '', autoWrite: false },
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

/** Output handles of a group node start with this; the rest of the id names the exit. */
export const EXIT_PREFIX = 'exit:';

/**
 * The colour of every connection point. A wire may only join two points of the same colour, and a colour means one job
 * only, so this table is the one place colours are defined (the canvas, the wires and the tests all read it).
 *  sky     a proxy is deployed on a server
 *  amber   a proxy uses an exit (WARP or an exit group)
 *  rose    an exit group is made of a server's nodes
 *  emerald a server gets its sing-box config generated
 *  violet  a server's nodes go to clients (subscriptions, splits)
 */
export type Tone = 'sky' | 'amber' | 'rose' | 'violet';

const HANDLE_TONES: Record<NodeKind, { in: Record<string, Tone>; out: Record<string, Tone> }> = {
  proxy: { in: {}, out: { deploy: 'sky', egress: 'amber' } },
  server: { in: { in: 'sky', member: 'rose' }, out: { nodes: 'violet' } },
  direct: { in: { in: 'amber' }, out: {} },
  warp: { in: { in: 'amber' }, out: {} },
  relay: { in: { in: 'amber' }, out: { members: 'rose' } },
  // A deploy set passes the deployment on (blue in, blue out); an exit set passes the exit on (amber in, amber out).
  deployHub: { in: { in: 'sky' }, out: { out: 'sky' } },
  exitHub: { in: { in: 'amber' }, out: { out: 'amber' } },
  // A group's exits are still a server's nodes, only narrowed to one exit, so they flow like the server's own output.
  split: { in: { in: 'violet' }, out: { 'exit:*': 'violet' } },
  // A frame only tidies the canvas: no connection points at all.
  frame: { in: {}, out: {} },
  subscription: { in: { in: 'violet' }, out: {} },
};

export function handleTone(kind: NodeKind, direction: 'in' | 'out', handle: string): Tone {
  const table = HANDLE_TONES[kind][direction];
  const tone = table[handle] ?? (handle.startsWith(EXIT_PREFIX) ? table[`${EXIT_PREFIX}*`] : undefined);
  if (!tone) throw new Error(`${kind} has no ${direction} handle "${handle}"`);
  return tone;
}

/** Handle ids a node kind can have, for tooling and tests (a group has one output per exit; `exit:direct` stands for them). */
export function handleIds(kind: NodeKind, direction: 'in' | 'out'): string[] {
  return Object.keys(HANDLE_TONES[kind][direction]).map(id => (id === `${EXIT_PREFIX}*` ? `${EXIT_PREFIX}direct` : id));
}

/** Which handle pairs may be connected. */
export function canConnect(
  source: Pick<GraphNode, 'type' | 'data'>,
  sourceHandle: string,
  target: Pick<GraphNode, 'type'>,
  targetHandle: string,
): boolean {
  const into = (kind: NodeKind, handle: string) => target.type === kind && targetHandle === handle;
  switch (source.type) {
    case 'proxy':
      if (sourceHandle === 'deploy') return into('server', 'in') || into('deployHub', 'in');
      if (sourceHandle === 'egress') return into('direct', 'in') || into('warp', 'in') || into('relay', 'in') || into('exitHub', 'in');
      return false;
    case 'deployHub': return sourceHandle === 'out' && into('server', 'in');
    case 'exitHub': return sourceHandle === 'out' && (into('direct', 'in') || into('warp', 'in') || into('relay', 'in'));
    // An exit group points at the servers whose nodes make it up.
    case 'relay': return sourceHandle === 'members' && into('server', 'member');
    case 'server':
      if (sourceHandle === 'nodes') return into('subscription', 'in') || into('split', 'in');
      return false;
    // A split hands over the nodes that use one exit: `exit:direct`, `exit:warp:<id>`, `exit:relay:<id>`.
    case 'split': return sourceHandle.startsWith(EXIT_PREFIX) && into('subscription', 'in');
    default: return false;
  }
}
