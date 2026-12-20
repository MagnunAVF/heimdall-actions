import { render } from '@testing-library/react';
import type Keycloak from 'keycloak-js';
import { createMemoryRouter, RouterProvider } from 'react-router';

import { AuthProvider } from '../auth/AuthProvider';
import { routes } from '../routes';

/** Renders the app's routes at `path` inside an AuthProvider, as main.tsx does. */
export function renderApp(keycloak: Keycloak, path: string) {
  const router = createMemoryRouter(routes, { initialEntries: [path] });
  render(
    <AuthProvider keycloak={keycloak}>
      <RouterProvider router={router} />
    </AuthProvider>,
  );
  return router;
}
