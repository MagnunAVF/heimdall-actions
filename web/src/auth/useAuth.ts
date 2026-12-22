import { createContext, useContext } from 'react';

export type AuthState =
  | { status: 'loading' }
  | { status: 'error'; error: Error }
  | { status: 'unauthenticated'; login: (redirectUri?: string) => Promise<void> }
  | { status: 'authenticated'; username: string; logout: () => Promise<void> };

// Outside an AuthProvider (e.g. tests of public pages) the visitor is simply logged out.
const ANONYMOUS: AuthState = { status: 'unauthenticated', login: () => Promise.resolve() };

export const AuthContext = createContext<AuthState>(ANONYMOUS);

export function useAuth(): AuthState {
  return useContext(AuthContext);
}
