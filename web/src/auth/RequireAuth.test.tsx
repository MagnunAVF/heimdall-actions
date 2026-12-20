import { render, screen, waitFor } from '@testing-library/react';
import { MemoryRouter } from 'react-router';
import { describe, expect, it, vi } from 'vitest';

import { setupKeycloak } from '../test/fakeKeycloak';
import { AuthProvider } from './AuthProvider';
import { RequireAuth } from './RequireAuth';

vi.mock('keycloak-js', () => ({ default: vi.fn() }));

function renderProtected(authenticated: boolean, path = '/me?tab=1') {
  const kc = setupKeycloak({ authenticated });
  render(
    <MemoryRouter initialEntries={[path]}>
      <AuthProvider keycloak={kc.keycloak}>
        <RequireAuth>
          <p>secret</p>
        </RequireAuth>
      </AuthProvider>
    </MemoryRouter>,
  );
  return kc;
}

describe('RequireAuth', () => {
  it('redirects an unauthenticated visitor to Keycloak and back to the same URL', async () => {
    const { fake } = renderProtected(false);

    await waitFor(() => {
      expect(fake.login).toHaveBeenCalledWith({
        redirectUri: `${window.location.origin}/me?tab=1`,
      });
    });
    expect(screen.queryByText('secret')).not.toBeInTheDocument();
  });

  it('renders its children for an authenticated user', async () => {
    const { fake } = renderProtected(true);

    expect(await screen.findByText('secret')).toBeInTheDocument();
    expect(fake.login).not.toHaveBeenCalled();
  });

  it('shows a spinner and does not log in while the session is loading', () => {
    const { fake, keycloak } = setupKeycloak();
    fake.init.mockReturnValue(new Promise<boolean>(() => undefined));
    render(
      <MemoryRouter>
        <AuthProvider keycloak={keycloak}>
          <RequireAuth>
            <p>secret</p>
          </RequireAuth>
        </AuthProvider>
      </MemoryRouter>,
    );

    expect(screen.getByRole('status')).toBeInTheDocument();
    expect(screen.queryByText('secret')).not.toBeInTheDocument();
    expect(fake.login).not.toHaveBeenCalled();
  });
});
