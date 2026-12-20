import Keycloak from 'keycloak-js';

// Keycloak from infra/local (Compose) by default; override with VITE_KEYCLOAK_URL.
const defaultKeycloakUrl = 'http://localhost:8080';

/** The Keycloak client for the heimdall realm. Create one per page load and init it once. */
export function createKeycloak(): Keycloak {
  return new Keycloak({
    url: import.meta.env.VITE_KEYCLOAK_URL ?? defaultKeycloakUrl,
    realm: 'heimdall',
    clientId: 'heimdall-web',
  });
}
