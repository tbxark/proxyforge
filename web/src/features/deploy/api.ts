import type { JobEvent, JobKind, JobOptions } from './types.ts';
import { readJson } from '@/shared/api/client.ts';

export interface JobSummary {
  id: string;
  kind: JobKind;
  status: 'running' | 'done' | 'failed';
  startedAt: number;
  finishedAt?: number;
}

export type StartResult = { id: string } | { error: string; issues?: Array<{ message: string }> };

/** sudoPassword is sent with this request only: the backend keeps it in memory for the job and never stores or echoes it. */
export async function startJob(kind: JobKind, options: JobOptions, sudoPassword?: string): Promise<StartResult> {
  try {
    const response = await fetch('/api/jobs', { method: 'POST', headers: { 'content-type': 'application/json' }, body: JSON.stringify({ kind, options, sudoPassword: sudoPassword || undefined }) });
    const body = await readJson<{ id?: string; error?: string; issues?: Array<{ message: string }> }>(response);
    if (response.status === 202 && body?.id) return { id: body.id };
    return { error: body?.error ?? `HTTP ${response.status}`, issues: body?.issues };
  } catch (error) {
    return { error: error instanceof Error ? error.message : String(error) };
  }
}

export async function listJobs(): Promise<JobSummary[]> {
  try {
    const response = await fetch('/api/jobs', { cache: 'no-store' });
    if (!response.ok) return [];
    return (await readJson<JobSummary[]>(response)) ?? [];
  } catch {
    return [];
  }
}

/** Replays the job's history, then follows it live. Returns the function that stops listening. */
export function watchJob(id: string, onEvent: (event: JobEvent) => void, onEnd: () => void): () => void {
  const source = new EventSource(`/api/jobs/${id}/events`);
  source.onmessage = (message) => {
    const event = JSON.parse(String(message.data)) as JobEvent;
    onEvent(event);
    if (event.type === 'done') {
      source.close();
      onEnd();
    }
  };
  // The server closes the stream after the final event (or immediately for a finished job); that is not an error.
  source.onerror = () => {
    source.close();
    onEnd();
  };
  return () => source.close();
}
