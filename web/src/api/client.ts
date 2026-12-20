export class ApiError extends Error {
  readonly status: number;
  readonly body: unknown;

  constructor(status: number, body: unknown) {
    super(`API request failed with status ${String(status)}`);
    this.name = 'ApiError';
    this.status = status;
    this.body = body;
  }
}

export interface RequestOptions {
  method?: 'GET' | 'POST' | 'PUT' | 'PATCH' | 'DELETE';
  body?: unknown;
  signal?: AbortSignal;
}

const API_BASE = '/api';

/** Returns a valid access token, refreshing it first if needed. */
export type AccessTokenProvider = () => Promise<string>;

let accessTokenProvider: AccessTokenProvider | null = null;

/**
 * Registers the source of the bearer token sent on every request (set by the auth provider
 * once the user is logged in). Pass null to stop sending it.
 */
export function setAccessTokenProvider(provider: AccessTokenProvider | null): void {
  accessTokenProvider = provider;
}

/**
 * The one fetch wrapper for the Heimdall API. `path` is relative to /api (e.g. "/v1/me").
 * The response type T is not validated at runtime: callers own the contract with the API.
 * Non-2xx responses throw ApiError; network errors and aborts propagate unchanged.
 * With a registered AccessTokenProvider, the request carries `Authorization: Bearer <token>`;
 * if the provider rejects, so does the request, before anything is sent.
 */
export async function apiRequest<T>(path: string, opts: RequestOptions = {}): Promise<T> {
  const headers = new Headers({ Accept: 'application/json' });
  if (accessTokenProvider) {
    headers.set('Authorization', `Bearer ${await accessTokenProvider()}`);
  }
  const init: RequestInit = { method: opts.method ?? 'GET', headers };
  if (opts.body !== undefined) {
    headers.set('Content-Type', 'application/json');
    init.body = JSON.stringify(opts.body);
  }
  if (opts.signal) {
    init.signal = opts.signal;
  }

  const res = await fetch(`${API_BASE}${path}`, init);
  if (res.status === 204) {
    return undefined as T;
  }
  const body = await readBody(res);
  if (!res.ok) {
    throw new ApiError(res.status, body);
  }
  return body as T;
}

async function readBody(res: Response): Promise<unknown> {
  const text = await res.text();
  if (text === '') return undefined;
  if (res.headers.get('Content-Type')?.includes('application/json')) {
    try {
      return JSON.parse(text) as unknown;
    } catch {
      return text;
    }
  }
  return text;
}
