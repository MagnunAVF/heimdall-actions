import { afterEach, describe, expect, it, vi } from 'vitest';

import { apiRequest, setAccessTokenProvider } from './client';

function stubFetch() {
  const fetchMock = vi.fn<typeof fetch>(() =>
    Promise.resolve(
      new Response('{}', { status: 200, headers: { 'Content-Type': 'application/json' } }),
    ),
  );
  vi.stubGlobal('fetch', fetchMock);
  return fetchMock;
}

function authHeaderOfCall(fetchMock: ReturnType<typeof stubFetch>, index: number): string | null {
  const init = fetchMock.mock.calls[index]?.[1];
  if (init === undefined) throw new Error(`fetch call ${String(index)} missing`);
  return new Headers(init.headers).get('Authorization');
}

describe('apiRequest with an access token provider', () => {
  afterEach(() => {
    setAccessTokenProvider(null);
  });

  it('sends the token as a bearer Authorization header', async () => {
    const fetchMock = stubFetch();
    setAccessTokenProvider(() => Promise.resolve('t1'));

    await apiRequest('/v1/me');

    expect(authHeaderOfCall(fetchMock, 0)).toBe('Bearer t1');
  });

  it('asks the provider on every request, so a refreshed token is used', async () => {
    const fetchMock = stubFetch();
    const provider = vi
      .fn<() => Promise<string>>()
      .mockResolvedValueOnce('t1')
      .mockResolvedValueOnce('t2');
    setAccessTokenProvider(provider);

    await apiRequest('/v1/me');
    await apiRequest('/v1/me');

    expect(provider).toHaveBeenCalledTimes(2);
    expect(authHeaderOfCall(fetchMock, 0)).toBe('Bearer t1');
    expect(authHeaderOfCall(fetchMock, 1)).toBe('Bearer t2');
  });

  it('sends no Authorization header without a provider', async () => {
    const fetchMock = stubFetch();

    await apiRequest('/v1/me');

    expect(authHeaderOfCall(fetchMock, 0)).toBeNull();
  });

  it('rejects with the provider error and does not call fetch', async () => {
    const fetchMock = stubFetch();
    const refreshError = new Error('refresh failed');
    setAccessTokenProvider(() => Promise.reject(refreshError));

    await expect(apiRequest('/v1/me')).rejects.toBe(refreshError);
    expect(fetchMock).not.toHaveBeenCalled();
  });

  it('stops sending the header after the provider is cleared', async () => {
    const fetchMock = stubFetch();
    setAccessTokenProvider(() => Promise.resolve('t1'));
    setAccessTokenProvider(null);

    await apiRequest('/v1/me');

    expect(authHeaderOfCall(fetchMock, 0)).toBeNull();
  });
});
