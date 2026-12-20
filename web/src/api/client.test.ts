import { describe, expect, it, vi } from 'vitest';

import { ApiError, apiRequest } from './client';

function jsonResponse(status: number, body: unknown): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  });
}

function stubFetch(impl: () => Promise<Response>) {
  const fetchMock = vi.fn<typeof fetch>(impl);
  vi.stubGlobal('fetch', fetchMock);
  return fetchMock;
}

function lastCall(fetchMock: ReturnType<typeof stubFetch>): [string, RequestInit] {
  const call = fetchMock.mock.lastCall;
  if (!call) throw new Error('fetch was not called');
  const [input, init] = call;
  if (typeof input !== 'string' || init === undefined) throw new Error('unexpected fetch args');
  return [input, init];
}

describe('apiRequest', () => {
  it('GETs /api/<path> and resolves to the parsed JSON body', async () => {
    const fetchMock = stubFetch(() => Promise.resolve(jsonResponse(200, { id: 'u1' })));

    await expect(apiRequest<{ id: string }>('/v1/me')).resolves.toEqual({ id: 'u1' });

    const [url, init] = lastCall(fetchMock);
    expect(url).toBe('/api/v1/me');
    expect(init.method).toBe('GET');
    expect(new Headers(init.headers).get('Accept')).toBe('application/json');
  });

  it('sends a body as JSON with a Content-Type header', async () => {
    const fetchMock = stubFetch(() => Promise.resolve(jsonResponse(201, { ok: true })));

    await apiRequest('/v1/projects', { method: 'POST', body: { name: 'demo' } });

    const [, init] = lastCall(fetchMock);
    expect(init.method).toBe('POST');
    expect(init.body).toBe('{"name":"demo"}');
    expect(new Headers(init.headers).get('Content-Type')).toBe('application/json');
  });

  it('resolves to undefined on 204', async () => {
    stubFetch(() => Promise.resolve(new Response(null, { status: 204 })));

    await expect(apiRequest('/v1/things/1', { method: 'DELETE' })).resolves.toBeUndefined();
  });

  it('rejects with an ApiError carrying the status and JSON body on 404', async () => {
    stubFetch(() => Promise.resolve(jsonResponse(404, { error: 'not found' })));

    const err: unknown = await apiRequest('/v1/missing').catch((e: unknown) => e);

    expect(err).toBeInstanceOf(ApiError);
    expect(err).toMatchObject({ status: 404, body: { error: 'not found' } });
  });

  it('rejects with an ApiError carrying a text body on 500', async () => {
    stubFetch(() => Promise.resolve(new Response('boom', { status: 500 })));

    const err: unknown = await apiRequest('/v1/broken').catch((e: unknown) => e);

    expect(err).toBeInstanceOf(ApiError);
    expect(err).toMatchObject({ status: 500, body: 'boom' });
  });

  it('rethrows network errors unchanged', async () => {
    const networkError = new TypeError('Failed to fetch');
    stubFetch(() => Promise.reject(networkError));

    await expect(apiRequest('/v1/me')).rejects.toBe(networkError);
  });

  it('passes the abort signal to fetch', async () => {
    const fetchMock = stubFetch(() => Promise.resolve(jsonResponse(200, {})));
    const controller = new AbortController();

    await apiRequest('/v1/me', { signal: controller.signal });

    const [, init] = lastCall(fetchMock);
    expect(init.signal).toBe(controller.signal);
  });
});
