// The shapes the Go backend sends over /api (see internal/core and internal/ops).

export type Protocol = 'trojan' | 'hysteria2' | 'anytls' | 'snell';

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
  skipVerify: boolean;
  tfo: boolean;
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
  groups: Array<{ nodeId: string; exits: Array<{ key: string; nodes: number }> }>;
  /** Files that output nodes with a directory also put on disk. */
  writes: Array<{ nodeId: string; dir: string; name: string; source: string }>;
}

export type JobKind = 'deploy' | 'rollback' | 'firewall' | 'plan';
export type StepStatus = 'running' | 'ok' | 'failed' | 'skipped';

export interface JobOptions {
  /** Server names to act on; all deployable servers when empty. */
  servers?: string[];
  firewall?: boolean;
  pruneUnmanaged?: boolean;
  test?: boolean;
  dryRun?: boolean;
}

export interface ProbeSummary {
  name: string;
  server: string;
  endpoint: string;
  ok: boolean;
  ms: number;
  error: string;
}

export type JobEvent =
  | { type: 'start'; kind: JobKind; options: JobOptions; servers: Array<{ server: string; ssh: string; targets: string[]; ports: string[] }> }
  | { type: 'server'; server: string; status: 'running' | 'ok' | 'failed' }
  | { type: 'step'; server: string; step: string; target?: string; status: StepStatus; detail?: string }
  | { type: 'probe'; status: StepStatus; detail?: string; results?: ProbeSummary[] }
  | { type: 'done'; ok: boolean; summary: string };
