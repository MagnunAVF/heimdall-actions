import { apiRequest } from './client';

/** The logged-in user as returned by GET /api/v1/me. */
export interface Me {
  sub: string;
  username: string;
  email: string | null;
}

/**
 * The fields GET /api/v1/me may carry. Until ENG-14 the API returns the verified token claims
 * (`preferred_username`, `email` omitted when empty); afterwards the stored user (`username`).
 */
interface MeResponse {
  sub: string;
  username?: string;
  preferred_username?: string;
  email?: string | null;
}

export async function getMe(signal: AbortSignal): Promise<Me> {
  const res = await apiRequest<MeResponse>('/v1/me', { signal });
  return {
    sub: res.sub,
    username: res.username ?? res.preferred_username ?? res.sub,
    email: res.email ?? null,
  };
}
