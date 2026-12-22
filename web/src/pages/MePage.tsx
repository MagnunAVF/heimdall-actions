import { getMe } from '../api/me';
import { useApi } from '../hooks/useApi';

/** The logged-in user as the API sees them. Rendered only inside RequireAuth. */
export function MePage() {
  const me = useApi(getMe);

  return (
    <>
      <h1>Me</h1>
      {me.status === 'loading' && (
        <div className="d-flex align-items-center gap-2" role="status">
          <span className="spinner-border spinner-border-sm" aria-hidden="true" />
          Loading…
        </div>
      )}
      {me.status === 'error' && (
        <div className="alert alert-danger d-flex align-items-center gap-3" role="alert">
          <span>Could not load your profile: {me.error.message}</span>
          <button type="button" className="btn btn-sm btn-outline-danger" onClick={me.reload}>
            Retry
          </button>
        </div>
      )}
      {me.status === 'success' && (
        <dl className="row">
          <dt className="col-sm-2">Username</dt>
          <dd className="col-sm-10" data-testid="me-username">
            {me.data.username}
          </dd>
          <dt className="col-sm-2">Email</dt>
          <dd className="col-sm-10" data-testid="me-email">
            {me.data.email ?? '—'}
          </dd>
          <dt className="col-sm-2">Subject</dt>
          <dd className="col-sm-10">
            <code>{me.data.sub}</code>
          </dd>
        </dl>
      )}
    </>
  );
}
