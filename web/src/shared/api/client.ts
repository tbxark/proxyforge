// Client helpers for the proxygen backend (the Go program serves /api and the UI from one origin).

/** POSTs JSON (a string body is sent as it is) and returns the JSON answer; an error answer becomes an Error with the backend's message. */
export async function post<T>(path: string, body: unknown): Promise<T> {
  const response = await fetch(path, { method: 'POST', headers: { 'content-type': 'application/json' }, body: typeof body === 'string' ? body : JSON.stringify(body) });
  const data = await response.json() as T & { error?: string };
  if (!response.ok) throw new Error(data.error ?? `HTTP ${response.status}`);
  return data;
}

/** A file the backend keeps for the UI (the graph, the configs): its path, the revision it is at, and its content or why it cannot be had. */
export type Loaded<T> =
  | { kind: 'ok'; path: string; revision: string; state: T }
  | { kind: 'invalid'; path: string; revision: string; error: string }
  | { kind: 'unavailable' };

/** GETs such a file. `invalid` is a file that exists but cannot be parsed (the UI must not overwrite it); `unavailable` is no backend. */
export async function loadDocument<T>(url: string, what: string): Promise<Loaded<T>> {
  try {
    const response = await fetch(url, { cache: 'no-store' });
    if (!response.headers.get('content-type')?.includes('application/json')) return { kind: 'unavailable' };
    const body = await response.json() as { path: string; revision: string; state?: T; error?: string };
    if (response.status === 422) return { kind: 'invalid', path: body.path, revision: body.revision, error: body.error ?? `invalid ${what}` };
    if (!response.ok || !body.state) return { kind: 'unavailable' };
    return { kind: 'ok', path: body.path, revision: body.revision, state: body.state };
  } catch {
    return { kind: 'unavailable' };
  }
}

export type Saved<B> = { kind: 'saved'; revision: string; body: B } | { kind: 'conflict'; revision: string } | { kind: 'error'; error: string };

/** PUTs such a file, naming the revision it was based on; a file that changed on disk meanwhile is a `conflict`. */
export async function saveDocument<B extends { revision?: string; error?: string }>(url: string, payload: unknown): Promise<Saved<B>> {
  try {
    const response = await fetch(url, { method: 'PUT', headers: { 'content-type': 'application/json' }, body: JSON.stringify(payload) });
    const body = await response.json() as B;
    if (response.status === 409) return { kind: 'conflict', revision: body.revision ?? '' };
    if (!response.ok) return { kind: 'error', error: body.error ?? `HTTP ${response.status}` };
    return { kind: 'saved', revision: body.revision ?? '', body };
  } catch (error) {
    return { kind: 'error', error: error instanceof Error ? error.message : String(error) };
  }
}
