import { Link, Outlet } from 'react-router';

import { useAuth } from '../auth/useAuth';

export function Layout() {
  return (
    <>
      <nav className="navbar navbar-expand bg-dark" data-bs-theme="dark">
        <div className="container">
          <Link className="navbar-brand" to="/">
            Heimdall
          </Link>
          <UserMenu />
        </div>
      </nav>
      <main className="container py-4">
        <Outlet />
      </main>
    </>
  );
}

function UserMenu() {
  const auth = useAuth();
  if (auth.status !== 'authenticated') return null;

  return (
    <div className="d-flex align-items-center gap-3">
      <Link className="nav-link" to="/me">
        Me
      </Link>
      <span className="navbar-text">{auth.username}</span>
      <button
        type="button"
        className="btn btn-sm btn-outline-light"
        onClick={() => void auth.logout()}
      >
        Log out
      </button>
    </div>
  );
}
