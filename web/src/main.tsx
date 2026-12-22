import 'bootstrap/dist/css/bootstrap.min.css';

import { StrictMode } from 'react';
import { createRoot } from 'react-dom/client';
import { createBrowserRouter, RouterProvider } from 'react-router';

import { AuthProvider } from './auth/AuthProvider';
import { createKeycloak } from './auth/keycloak';
import { routes } from './routes';

const container = document.getElementById('root');
if (!container) {
  throw new Error('missing #root element');
}

const router = createBrowserRouter(routes);
const keycloak = createKeycloak();

createRoot(container).render(
  <StrictMode>
    <AuthProvider keycloak={keycloak}>
      <RouterProvider router={router} />
    </AuthProvider>
  </StrictMode>,
);
