import Keycloak from 'keycloak-js';
import { vi } from 'vitest';

import { createKeycloak } from '../auth/keycloak';

/**
 * The parts of a Keycloak instance the app uses, as mocks. Test files must call
 * `vi.mock('keycloak-js', () => ({ default: vi.fn() }))` so `new Keycloak()` returns this fake.
 */
export interface FakeKeycloak {
  init: ReturnType<typeof vi.fn<Keycloak['init']>>;
  login: ReturnType<typeof vi.fn<Keycloak['login']>>;
  logout: ReturnType<typeof vi.fn<Keycloak['logout']>>;
  updateToken: ReturnType<typeof vi.fn<Keycloak['updateToken']>>;
  token: string | undefined;
  tokenParsed: Keycloak['tokenParsed'];
  onTokenExpired: (() => void) | undefined;
}

export interface FakeKeycloakOptions {
  /** What init() resolves to; an Error makes it reject. Defaults to false (logged out). */
  authenticated?: boolean | Error;
  username?: string;
}

/** Builds a fake, makes the mocked keycloak-js constructor return it, and creates the instance. */
export function setupKeycloak(opts: FakeKeycloakOptions = {}): {
  fake: FakeKeycloak;
  keycloak: Keycloak;
} {
  const { authenticated = false, username = 'alice' } = opts;
  const fake: FakeKeycloak = {
    init: vi.fn<Keycloak['init']>(() =>
      authenticated instanceof Error
        ? Promise.reject(authenticated)
        : Promise.resolve(authenticated),
    ),
    login: vi.fn<Keycloak['login']>(() => Promise.resolve()),
    logout: vi.fn<Keycloak['logout']>(() => Promise.resolve()),
    updateToken: vi.fn<Keycloak['updateToken']>(() => Promise.resolve(false)),
    token: 'access-1',
    tokenParsed: { sub: 'sub-1', preferred_username: username },
    onTokenExpired: undefined,
  };
  vi.mocked(Keycloak).mockImplementation(function () {
    return fake as unknown as Keycloak;
  });
  return { fake, keycloak: createKeycloak() };
}
