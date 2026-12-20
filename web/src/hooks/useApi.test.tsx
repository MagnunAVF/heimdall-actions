import { act, renderHook, waitFor } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';

import { ApiError, apiRequest } from '../api/client';
import { useApi } from './useApi';

vi.mock('../api/client', async (importOriginal) => {
  const actual = await importOriginal<typeof import('../api/client')>();
  return { ...actual, apiRequest: vi.fn() };
});

const apiRequestMock = vi.mocked(apiRequest);

interface User {
  id: string;
}

const getUser = (signal: AbortSignal) => apiRequest<User>('/v1/me', { signal });

interface Deferred<T> {
  promise: Promise<T>;
  resolve: (value: T) => void;
  reject: (reason: unknown) => void;
}

function deferred<T>(): Deferred<T> {
  let resolve!: (value: T) => void;
  let reject!: (reason: unknown) => void;
  const promise = new Promise<T>((res, rej) => {
    resolve = res;
    reject = rej;
  });
  return { promise, resolve, reject };
}

function signalOfCall(index: number): AbortSignal {
  const signal = apiRequestMock.mock.calls[index]?.[1]?.signal;
  if (!signal) throw new Error(`call ${String(index)} has no signal`);
  return signal;
}

describe('useApi', () => {
  beforeEach(() => {
    apiRequestMock.mockReset();
  });

  it('starts loading, then holds the data', async () => {
    apiRequestMock.mockResolvedValueOnce({ id: 'u1' });

    const { result } = renderHook(() => useApi(getUser));

    expect(result.current.status).toBe('loading');
    await waitFor(() => {
      expect(result.current).toMatchObject({ status: 'success', data: { id: 'u1' } });
    });
    expect(apiRequestMock.mock.calls[0]?.[0]).toBe('/v1/me');
    expect(signalOfCall(0)).toBeInstanceOf(AbortSignal);
  });

  it('exposes an ApiError unchanged', async () => {
    const apiError = new ApiError(403, { error: 'forbidden' });
    apiRequestMock.mockRejectedValueOnce(apiError);

    const { result } = renderHook(() => useApi(getUser));

    await waitFor(() => {
      expect(result.current.status).toBe('error');
    });
    const state = result.current;
    if (state.status !== 'error') throw new Error('expected error state');
    expect(state.error).toBe(apiError);
    expect(state.error).toMatchObject({ status: 403 });
  });

  it('wraps a non-Error rejection in an Error', async () => {
    apiRequestMock.mockRejectedValueOnce('nope');

    const { result } = renderHook(() => useApi(getUser));

    await waitFor(() => {
      expect(result.current.status).toBe('error');
    });
    const state = result.current;
    if (state.status !== 'error') throw new Error('expected error state');
    expect(state.error).toBeInstanceOf(Error);
    expect(state.error.message).toContain('nope');
  });

  it('aborts the request on unmount and ignores its late result', async () => {
    const pending = deferred<User>();
    apiRequestMock.mockReturnValueOnce(pending.promise);

    const { result, unmount } = renderHook(() => useApi(getUser));
    const signal = signalOfCall(0);
    unmount();

    expect(signal.aborted).toBe(true);
    await act(async () => {
      pending.resolve({ id: 'late' });
      await pending.promise;
    });
    expect(result.current.status).toBe('loading');
  });

  it('aborts the old request when the fetcher changes and shows only the new result', async () => {
    const first = deferred<User>();
    const second = deferred<User>();
    apiRequestMock.mockReturnValueOnce(first.promise).mockReturnValueOnce(second.promise);
    const getOther = (signal: AbortSignal) => apiRequest<User>('/v1/other', { signal });

    const { result, rerender } = renderHook(({ fetcher }) => useApi(fetcher), {
      initialProps: { fetcher: getUser },
    });
    rerender({ fetcher: getOther });

    expect(signalOfCall(0).aborted).toBe(true);
    expect(result.current.status).toBe('loading');

    await act(async () => {
      second.resolve({ id: 'new' });
      first.resolve({ id: 'stale' });
      await Promise.all([first.promise, second.promise]);
    });
    expect(result.current).toMatchObject({ status: 'success', data: { id: 'new' } });
  });

  it('reload() fetches again and shows the new data', async () => {
    apiRequestMock.mockResolvedValueOnce({ id: 'v1' });
    const next = deferred<User>();
    apiRequestMock.mockReturnValueOnce(next.promise);

    const { result } = renderHook(() => useApi(getUser));
    await waitFor(() => {
      expect(result.current).toMatchObject({ status: 'success', data: { id: 'v1' } });
    });

    act(() => {
      result.current.reload();
    });
    expect(result.current.status).toBe('loading');
    expect(apiRequestMock).toHaveBeenCalledTimes(2);

    await act(async () => {
      next.resolve({ id: 'v2' });
      await next.promise;
    });
    expect(result.current).toMatchObject({ status: 'success', data: { id: 'v2' } });
  });
});
