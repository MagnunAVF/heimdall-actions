import { useCallback, useEffect, useState } from 'react';

export type ApiState<T> =
  { status: 'loading' } | { status: 'success'; data: T } | { status: 'error'; error: Error };

type Fetcher<T> = (signal: AbortSignal) => Promise<T>;

interface Settled<T> {
  fetcher: Fetcher<T>;
  attempt: number;
  state: Exclude<ApiState<T>, { status: 'loading' }>;
}

const LOADING = { status: 'loading' } as const;

/**
 * Runs `fetcher` on mount, whenever `fetcher` changes and on `reload()`, and reports
 * loading/success/error. `fetcher` must be stable (module-level or wrapped in useCallback),
 * or every render starts a new request. The previous request is aborted and its result ignored.
 */
export function useApi<T>(fetcher: Fetcher<T>): ApiState<T> & { reload: () => void } {
  const [attempt, setAttempt] = useState(0);
  const [settled, setSettled] = useState<Settled<T> | null>(null);

  useEffect(() => {
    const controller = new AbortController();
    const settle = (state: Settled<T>['state']) => {
      if (!controller.signal.aborted) setSettled({ fetcher, attempt, state });
    };
    fetcher(controller.signal).then(
      (data) => {
        settle({ status: 'success', data });
      },
      (err: unknown) => {
        settle({ status: 'error', error: toError(err) });
      },
    );
    return () => {
      controller.abort();
    };
  }, [fetcher, attempt]);

  const reload = useCallback(() => {
    setAttempt((n) => n + 1);
  }, []);

  // A result belongs to one (fetcher, attempt) pair; anything older means a request is in flight.
  const current =
    settled?.fetcher === fetcher && settled.attempt === attempt ? settled.state : LOADING;
  return { ...current, reload };
}

function toError(err: unknown): Error {
  return err instanceof Error ? err : new Error(String(err));
}
