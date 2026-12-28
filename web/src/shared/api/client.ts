// Client helpers for the proxygen backend (the Go program serves /api and the UI from one origin).

/** Parses a response body as JSON, returning undefined when the body is empty or not valid JSON (e.g. proxy HTML errors). */
export async function readJson<T>(response: Response): Promise<T | undefined> {
  const text = await response.text();
  if (!text) return undefined;
  try {
    return JSON.parse(text) as T;
  } catch {
    return undefined;
  }
}

/** POSTs a document (a string body is sent as it is) and returns the JSON answer; an error answer becomes an Error with the backend's message. */
export async function post<T>(path: string, body: unknown, contentType = 'application/json'): Promise<T> {
  const response = await fetch(path, { method: 'POST', headers: { 'content-type': contentType }, body: typeof body === 'string' ? body : JSON.stringify(body) });
  const data = await readJson<T & { error?: string }>(response);
  if (!response.ok) throw new Error(data?.error ?? `HTTP ${response.status}`);
  if (data === undefined) throw new Error('Invalid JSON response');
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
    const body = await readJson<{ path: string; revision: string; state?: T; error?: string }>(response);
    if (!body) return { kind: 'unavailable' };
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
    const body = await readJson<B>(response);
    if (response.status === 409) return { kind: 'conflict', revision: body?.revision ?? '' };
    if (!response.ok) return { kind: 'error', error: body?.error ?? `HTTP ${response.status}` };
    if (!body) return { kind: 'error', error: 'Invalid JSON response' };
    return { kind: 'saved', revision: body.revision ?? '', body };
  } catch (error) {
    return { kind: 'error', error: error instanceof Error ? error.message : String(error) };
  }
}
