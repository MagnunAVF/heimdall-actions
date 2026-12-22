import Keycloak from 'keycloak-js';
import { describe, expect, it, vi } from 'vitest';

import { createKeycloak } from './keycloak';

vi.mock('keycloak-js', () => ({ default: vi.fn() }));

describe('createKeycloak', () => {
  it('targets the heimdall realm and the heimdall-web client', () => {
    vi.mocked(Keycloak).mockImplementation(function () {
      return {} as unknown as Keycloak;
    });

    createKeycloak();

    expect(Keycloak).toHaveBeenCalledWith({
      url: 'http://localhost:8080',
      realm: 'heimdall',
      clientId: 'heimdall-web',
    });
  });
});
