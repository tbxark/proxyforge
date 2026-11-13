import { create } from 'zustand';
import type { JobEvent, JobKind, JobOptions } from '@/core/index.ts';
import { listJobs, startJob, watchJob } from '@/storage/jobs.ts';

interface JobState {
  id?: string;
  kind?: JobKind;
  running: boolean;
  events: JobEvent[];
  error: string;
  /** Start a job; the returned string is an error to show, empty on success. */
  start: (kind: JobKind, options: JobOptions) => Promise<string>;
  /** Follow a job that is already known (after a page reload, or one just started). */
  attach: (id: string, kind?: JobKind) => void;
  /** After a reload: pick the running job back up, or show the last one. */
  restore: () => Promise<void>;
  clear: () => void;
}

let stop: (() => void) | undefined;

export const useJobStore = create<JobState>((set, get) => ({
  running: false,
  events: [],
  error: '',
  start: async (kind, options) => {
    if (get().running) return 'a job is already running';
    set({ error: '' });
    const result = await startJob(kind, options);
    if ('error' in result) {
      const detail = result.issues?.map(i => i.message).join('; ');
      set({ error: detail ? `${result.error}: ${detail}` : result.error });
      return get().error;
    }
    get().attach(result.id, kind);
    return '';
  },
  attach: (id, kind) => {
    stop?.();
    set({ id, kind, running: true, events: [], error: '' });
    stop = watchJob(id, event => set(state => ({ events: [...state.events, event] })), () => set({ running: false }));
  },
  restore: async () => {
    if (get().id) return;
    const jobs = await listJobs();
    const latest = jobs[0];
    if (latest) get().attach(latest.id, latest.kind);
  },
  clear: () => {
    stop?.();
    set({ id: undefined, kind: undefined, running: false, events: [], error: '' });
  },
}));
