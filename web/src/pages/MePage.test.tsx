import { fireEvent, screen, waitFor } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';

import { ApiError } from '../api/client';
import { getMe } from '../api/me';
import { setupKeycloak } from '../test/fakeKeycloak';
import { renderApp } from '../test/renderApp';

vi.mock('keycloak-js', () => ({ default: vi.fn() }));
vi.mock('../api/me', () => ({ getMe: vi.fn() }));

const getMeMock = vi.mocked(getMe);

describe('MePage', () => {
  beforeEach(() => {
    getMeMock.mockReset();
  });

  it('shows the user returned by GET /api/v1/me', async () => {
    getMeMock.mockResolvedValueOnce({
      sub: 'sub-1',
      username: 'alice',
      email: 'alice@example.com',
    });
    const { keycloak } = setupKeycloak({ authenticated: true });

    renderApp(keycloak, '/me');

    expect(await screen.findByRole('heading', { level: 1, name: 'Me' })).toBeInTheDocument();
    expect(await screen.findByText('alice@example.com')).toBeInTheDocument();
    expect(screen.getByText('sub-1')).toBeInTheDocument();
    expect(screen.getByTestId('me-username')).toHaveTextContent('alice');
    expect(getMeMock).toHaveBeenCalledTimes(1);
  });

  it('shows a dash when the user has no email', async () => {
    getMeMock.mockResolvedValueOnce({ sub: 'sub-2', username: 'bob', email: null });
    const { keycloak } = setupKeycloak({ authenticated: true, username: 'bob' });

    renderApp(keycloak, '/me');

    expect(await screen.findByTestId('me-email')).toHaveTextContent('—');
  });

  it('shows the API error and fetches again on Retry', async () => {
    getMeMock
      .mockRejectedValueOnce(new ApiError(500, 'boom'))
      .mockResolvedValueOnce({ sub: 'sub-1', username: 'alice', email: null });
    const { keycloak } = setupKeycloak({ authenticated: true });

    renderApp(keycloak, '/me');

    expect(await screen.findByRole('alert')).toHaveTextContent('status 500');
    fireEvent.click(screen.getByRole('button', { name: 'Retry' }));
    expect(await screen.findByTestId('me-username')).toHaveTextContent('alice');
    expect(getMeMock).toHaveBeenCalledTimes(2);
  });

  it('sends an unauthenticated visitor to Keycloak without calling the API', async () => {
    const { fake, keycloak } = setupKeycloak({ authenticated: false });

    renderApp(keycloak, '/me');

    await waitFor(() => {
      expect(fake.login).toHaveBeenCalledWith({ redirectUri: `${window.location.origin}/me` });
    });
    expect(getMeMock).not.toHaveBeenCalled();
  });
});
