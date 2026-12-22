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

  it('reads the ENG-8 claims shape: preferred_username as username, missing email as null', async () => {
    vi.mocked(apiRequest).mockResolvedValueOnce({
      sub: 's1',
      iss: 'http://localhost:8080/realms/heimdall',
      aud: ['heimdall-api'],
      preferred_username: 'alice',
      roles: ['admin'],
    });

    await expect(getMe(new AbortController().signal)).resolves.toEqual({
      sub: 's1',
      username: 'alice',
      email: null,
    });
  });

  it('prefers username over preferred_username when the API sends both', async () => {
    vi.mocked(apiRequest).mockResolvedValueOnce({
      sub: 's1',
      username: 'stored',
      preferred_username: 'claim',
      email: 'a@example.com',
    });

    await expect(getMe(new AbortController().signal)).resolves.toEqual({
      sub: 's1',
      username: 'stored',
      email: 'a@example.com',
    });
  });

  it('falls back to sub when no username is present', async () => {
    vi.mocked(apiRequest).mockResolvedValueOnce({ sub: 's1' });

    await expect(getMe(new AbortController().signal)).resolves.toEqual({
      sub: 's1',
      username: 's1',
      email: null,
    });
  });
});
