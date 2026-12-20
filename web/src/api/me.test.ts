import { describe, expect, it, vi } from 'vitest';

import { apiRequest } from './client';
import { getMe } from './me';

vi.mock('./client', async (importOriginal) => {
  const actual = await importOriginal<typeof import('./client')>();
  return { ...actual, apiRequest: vi.fn() };
});

describe('getMe', () => {
  it('GETs /v1/me with the abort signal and returns the user', async () => {
    const me = { sub: 's1', username: 'alice', email: 'alice@example.com' };
    vi.mocked(apiRequest).mockResolvedValueOnce(me);
    const controller = new AbortController();

    await expect(getMe(controller.signal)).resolves.toEqual(me);

    expect(apiRequest).toHaveBeenCalledWith('/v1/me', { signal: controller.signal });
  });
});
