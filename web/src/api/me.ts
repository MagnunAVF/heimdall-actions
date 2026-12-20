import { apiRequest } from './client';

/** The logged-in user as returned by GET /api/v1/me. The API may add more fields. */
export interface Me {
  sub: string;
  username: string;
  email: string | null;
}

export function getMe(signal: AbortSignal): Promise<Me> {
  return apiRequest<Me>('/v1/me', { signal });
}
