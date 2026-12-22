import { fireEvent, screen } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';

import { setupKeycloak } from '../test/fakeKeycloak';
import { renderApp } from '../test/renderApp';

vi.mock('keycloak-js', () => ({ default: vi.fn() }));

describe('Layout user menu', () => {
  it('shows the username, a link to /me and a Log out button that ends the session', async () => {
    const { fake, keycloak } = setupKeycloak({ authenticated: true, username: 'alice' });

    renderApp(keycloak, '/');

    expect(await screen.findByText('alice')).toBeInTheDocument();
    expect(screen.getByRole('link', { name: 'Me' })).toHaveAttribute('href', '/me');
    fireEvent.click(screen.getByRole('button', { name: 'Log out' }));
    expect(fake.logout).toHaveBeenCalledWith({ redirectUri: `${window.location.origin}/` });
  });

  it('shows no user menu to a logged-out visitor', async () => {
    const { keycloak } = setupKeycloak({ authenticated: false });

    renderApp(keycloak, '/');

    expect(
      await screen.findByRole('heading', { level: 1, name: 'Heimdall Actions' }),
    ).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Log out' })).not.toBeInTheDocument();
    expect(screen.queryByText('alice')).not.toBeInTheDocument();
  });
});
