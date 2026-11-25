// The shapes the Go backend sends over /api (see internal/graph and internal/ops).

import type { ClientProtocol, SplitMode } from './graph.ts';

export type Protocol = ClientProtocol;

export interface Issue {
  level: 'error' | 'warning';
  /** Canvas node the issue belongs to, so the UI can highlight it. */
  nodeId?: string;
  message: string;
}

export interface GeneratedFile {
  path: string;
  content: string;
}

/** One entry of a client subscription (a proxy deployed on a server, for one port). */
export interface ClientNode {
  name: string;
  serverName: string;
  weight: number;
  protocol: Protocol;
  host: string;
  port: number;
  sni: string;
  username: string;
  password: string;
  uuid?: string;
  method?: string;
  skipVerify: boolean;
  tfo: boolean;
  mode?: string;
  upMbps?: number;
  downMbps?: number;
  ipVersion?: string;
  blockQuic?: string;
}

export interface DeployTarget {
  label: string;
  remotePath: string;
  container: string;
  content: string;
  check: boolean;
  /** Command that prints the version of the program in the container, e.g. `sing-box version`. */
  version?: string;
}

export interface Deployment {
  server: string;
  ssh: string;
  /** Remote commands run through sudo; the Deploy panel then offers a password field. */
  sudo?: boolean;
  targets: DeployTarget[];
  /** Ports that must be reachable from outside, as `8300/tcp`. */
  ports: string[];
}

export interface CompileResult {
  issues: Issue[];
  /** Empty while there are errors: nothing is emitted from an invalid graph. */
  files: GeneratedFile[];
  nodes: ClientNode[];
  deployments: Deployment[];
  publicPorts: Array<{ server: string; ports: string[] }>;
  relays: Array<{ nodeId: string; members: Array<{ server: string; nodes: number }> }>;
  /** What each split node's outputs hold: the handle to wire, a label, and the client nodes that fall into it. */
  /** What each deploy set and exit set carries: how many proxies reach it, and the servers (or exit) it sends them to. */
  hubs: Array<{ nodeId: string; proxies: number; targets: string[] }>;
  splits: Array<{ nodeId: string; mode: SplitMode; outputs: Array<{ key: string; handle: string; label: string; nodes: number; names: string[] }> }>;
  /** Files that output nodes with a directory also put on disk. */
  writes: Array<{ nodeId: string; dir: string; name: string; source: string }>;
}
