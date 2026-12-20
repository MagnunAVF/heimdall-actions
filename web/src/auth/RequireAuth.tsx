import { type ReactNode, useEffect } from 'react';
import { useHref, useLocation } from 'react-router';

import { useAuth } from './useAuth';

/** Renders children only for a logged-in user; sends anyone else to Keycloak and back here. */
export function RequireAuth({ children }: { children: ReactNode }) {
  const auth = useAuth();
  const location = useLocation();
  const href = useHref(location);
  const login = auth.status === 'unauthenticated' ? auth.login : null;

  useEffect(() => {
    if (login) void login(new URL(href, window.location.origin).href);
  }, [login, href]);

  switch (auth.status) {
    case 'authenticated':
      return children;
    case 'error':
      return (
        <div className="alert alert-danger" role="alert">
          Could not reach the sign-in service: {auth.error.message}
        </div>
      );
    default:
      return (
        <div className="d-flex align-items-center gap-2" role="status">
          <span className="spinner-border spinner-border-sm" aria-hidden="true" />
          Signing in…
        </div>
      );
  }
}
