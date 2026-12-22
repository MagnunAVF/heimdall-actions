import { act, render, screen, waitFor } from '@testing-library/react';
import { StrictMode, useEffect } from 'react';
import { beforeEach, describe, expect, it, vi } from 'vitest';

import { type AccessTokenProvider, setAccessTokenProvider } from '../api/client';
import { setupKeycloak } from '../test/fakeKeycloak';
import { AuthProvider } from './AuthProvider';
import { useAuth } from './useAuth';

vi.mock('keycloak-js', () => ({ default: vi.fn() }));
vi.mock('../api/client', async (importOriginal) => {
  const actual = await importOriginal<typeof import('../api/client')>();
  return { ...actual, setAccessTokenProvider: vi.fn() };
});

const setProviderMock = vi.mocked(setAccessTokenProvider);

function Probe() {
  const auth = useAuth();
  switch (auth.status) {
    case 'authenticated':
      return (
        <>
          <p>signed in as {auth.username}</p>
          <button onClick={() => void auth.logout()}>logout</button>
        </>
      );
    case 'error':
      return <p>error: {auth.error.message}</p>;
    default:
      return <p>{auth.status}</p>;
  }
}

/** Records, from a child effect, whether a token provider was registered by then. */
function ChildEffectProbe({ seen }: { seen: boolean[] }) {
  const auth = useAuth();
  useEffect(() => {
    if (auth.status === 'authenticated') {
      seen.push(setProviderMock.mock.calls.some(([p]) => p !== null));
    }
  }, [auth.status, seen]);
  return null;
}

function registeredProvider(): AccessTokenProvider {
  const provider = setProviderMock.mock.calls.findLast(([p]) => p !== null)?.[0];
  if (!provider) throw new Error('no token provider registered');
  return provider;
}

async function renderSignedIn() {
  const kc = setupKeycloak({ authenticated: true, username: 'alice' });
  const view = render(
    <AuthProvider keycloak={kc.keycloak}>
      <Probe />
    </AuthProvider>,
  );
  await screen.findByText('signed in as alice');
  return { ...kc, ...view };
}

describe('AuthProvider', () => {
  beforeEach(() => {
    setProviderMock.mockReset();
  });

  it('is loading until init settles, and inits once with PKCE S256 under StrictMode', async () => {
    const { fake, keycloak } = setupKeycloak();

    render(
      <StrictMode>
        <AuthProvider keycloak={keycloak}>
          <Probe />
        </AuthProvider>
      </StrictMode>,
    );

    expect(screen.getByText('loading')).toBeInTheDocument();
    await screen.findByText('unauthenticated');
    expect(fake.init).toHaveBeenCalledTimes(1);
    expect(fake.init).toHaveBeenCalledWith({ pkceMethod: 'S256', checkLoginIframe: false });
  });

  it('becomes authenticated with the preferred_username and registers a token provider', async () => {
    await renderSignedIn();

    expect(registeredProvider()).toBeTypeOf('function');
  });

  it('becomes unauthenticated when init resolves false and registers no provider', async () => {
    const { keycloak } = setupKeycloak({ authenticated: false });

    render(
      <AuthProvider keycloak={keycloak}>
        <Probe />
      </AuthProvider>,
    );

    await screen.findByText('unauthenticated');
    expect(setProviderMock.mock.calls.some(([p]) => p !== null)).toBe(false);
  });

  it('exposes an error when init rejects', async () => {
    const { keycloak } = setupKeycloak({ authenticated: new Error('keycloak down') });

    render(
      <AuthProvider keycloak={keycloak}>
        <Probe />
      </AuthProvider>,
    );

    expect(await screen.findByText('error: keycloak down')).toBeInTheDocument();
  });

  it('token provider refreshes a token close to expiry and returns the current token', async () => {
    const { fake } = await renderSignedIn();
    fake.updateToken.mockImplementationOnce(() => {
      fake.token = 'access-2';
      return Promise.resolve(true);
    });

    await expect(registeredProvider()()).resolves.toBe('access-2');
    expect(fake.updateToken).toHaveBeenCalledWith(30);
  });

  it('token provider sends the user to login and rejects when the refresh fails', async () => {
    const { fake } = await renderSignedIn();
    fake.updateToken.mockRejectedValueOnce(new Error('refresh token expired'));

    await expect(registeredProvider()()).rejects.toThrow();
    expect(fake.login).toHaveBeenCalledTimes(1);
  });

  it('refreshes the token when keycloak reports it expired', async () => {
    const { fake } = await renderSignedIn();
    fake.updateToken.mockClear();

    act(() => {
      fake.onTokenExpired?.();
    });

    await waitFor(() => {
      expect(fake.updateToken).toHaveBeenCalledWith(30);
    });
  });

  it('logout ends the Keycloak session and returns to the home page', async () => {
    const { fake } = await renderSignedIn();

    act(() => {
      screen.getByRole('button', { name: 'logout' }).click();
    });

    expect(fake.logout).toHaveBeenCalledWith({ redirectUri: `${window.location.origin}/` });
  });

  it('clears the token provider on unmount', async () => {
    const { unmount } = await renderSignedIn();

    unmount();

    expect(setProviderMock).toHaveBeenLastCalledWith(null);
  });

  it('registers the token provider before children react to the authenticated session', async () => {
    const { keycloak } = setupKeycloak({ authenticated: true });
    const seen: boolean[] = [];

    render(
      <AuthProvider keycloak={keycloak}>
        <ChildEffectProbe seen={seen} />
      </AuthProvider>,
    );

    await waitFor(() => {
      expect(seen).not.toHaveLength(0);
    });
    expect(seen).toEqual([true]);
  });
});
