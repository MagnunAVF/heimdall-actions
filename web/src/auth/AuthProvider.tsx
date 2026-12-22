import type Keycloak from 'keycloak-js';
import { type ReactNode, useEffect, useMemo, useState } from 'react';

import { setAccessTokenProvider } from '../api/client';
import { AuthContext, type AuthState } from './useAuth';

/** Refresh the access token when it has less than this many seconds left. */
const MIN_VALIDITY_SECONDS = 30;

type Session =
  | { status: 'loading' }
  | { status: 'error'; error: Error }
  | { status: 'unauthenticated' }
  | { status: 'authenticated'; username: string };

// keycloak-js throws if init() runs twice on one instance, and StrictMode runs effects twice.
const initialized = new WeakMap<Keycloak, Promise<boolean>>();

function initOnce(keycloak: Keycloak): Promise<boolean> {
  let pending = initialized.get(keycloak);
  if (!pending) {
    // No onLoad: only finish a login callback if there is one; RequireAuth starts logins.
    pending = keycloak.init({ pkceMethod: 'S256', checkLoginIframe: false });
    initialized.set(keycloak, pending);
  }
  return pending;
}

function usernameOf(keycloak: Keycloak): string {
  const claims = keycloak.tokenParsed;
  const preferred: unknown = claims?.preferred_username;
  if (typeof preferred === 'string' && preferred !== '') return preferred;
  return claims?.sub ?? '';
}

function toError(err: unknown, fallback: string): Error {
  return err instanceof Error ? err : new Error(fallback);
}

/**
 * While a user is logged in: hands src/api a token source that refreshes the access token when it
 * is close to expiry, and refreshes it when keycloak-js reports it expired. Returns the undo.
 */
function connectSession(keycloak: Keycloak): () => void {
  const freshToken = async (): Promise<string> => {
    try {
      await keycloak.updateToken(MIN_VALIDITY_SECONDS);
    } catch (err) {
      // The refresh token is gone or the session ended: start a new login.
      void keycloak.login();
      throw toError(err, 'access token refresh failed');
    }
    if (!keycloak.token) throw new Error('no access token after refresh');
    return keycloak.token;
  };
  setAccessTokenProvider(freshToken);
  keycloak.onTokenExpired = () => {
    freshToken().catch(() => undefined); // freshToken already redirects to login on failure
  };
  return () => {
    setAccessTokenProvider(null);
    delete keycloak.onTokenExpired;
  };
}

/**
 * Owns the Keycloak session: inits the client, exposes the session through useAuth(), keeps the
 * access token fresh and hands it to src/api for every request while the user is logged in.
 */
export function AuthProvider({ keycloak, children }: { keycloak: Keycloak; children: ReactNode }) {
  const [session, setSession] = useState<Session>({ status: 'loading' });

  useEffect(() => {
    let active = true;
    let disconnect: (() => void) | undefined;
    initOnce(keycloak).then(
      (authenticated) => {
        if (!active) return;
        if (!authenticated) {
          setSession({ status: 'unauthenticated' });
          return;
        }
        // Connect before publishing the session: child effects (e.g. useApi on /me) run before
        // this component's effects, so their first request must already find the token source.
        disconnect = connectSession(keycloak);
        setSession({ status: 'authenticated', username: usernameOf(keycloak) });
      },
      (err: unknown) => {
        if (active) setSession({ status: 'error', error: toError(err, 'Keycloak init failed') });
      },
    );
    return () => {
      active = false;
      disconnect?.();
    };
  }, [keycloak]);

  const value = useMemo<AuthState>(() => {
    switch (session.status) {
      case 'unauthenticated':
        return {
          status: 'unauthenticated',
          login: (redirectUri) => keycloak.login(redirectUri ? { redirectUri } : undefined),
        };
      case 'authenticated':
        return {
          status: 'authenticated',
          username: session.username,
          logout: () => keycloak.logout({ redirectUri: `${window.location.origin}/` }),
        };
      default:
        return session;
    }
  }, [keycloak, session]);

  return <AuthContext value={value}>{children}</AuthContext>;
}
