// The shapes of a deploy / rollback / firewall job as the Go backend streams them (see internal/ops).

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
  /** Milliseconds connecting to the node, in the TLS handshake through it, and waiting for the first byte (0 when not reached). */
  connectMs?: number;
  tlsMs?: number;
  firstByteMs?: number;
  /** What sing-box logged about the node. */
  log?: string[];
}

export type JobEvent =
  | { type: 'start'; kind: JobKind; options: JobOptions; servers: Array<{ server: string; ssh: string; targets: string[]; ports: string[] }> }
  | { type: 'server'; server: string; status: 'running' | 'ok' | 'failed' }
  | { type: 'step'; server: string; step: string; target?: string; status: StepStatus; detail?: string }
  | { type: 'probe'; status: StepStatus; detail?: string; results?: ProbeSummary[] }
  | { type: 'done'; ok: boolean; summary: string };
