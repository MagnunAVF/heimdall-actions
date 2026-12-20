import { render, screen } from '@testing-library/react';
import { createMemoryRouter, RouterProvider } from 'react-router';
import { describe, expect, it } from 'vitest';

import { routes } from '../routes';

function renderAt(path: string) {
  const router = createMemoryRouter(routes, { initialEntries: [path] });
  render(<RouterProvider router={router} />);
  return router;
}

describe('Layout', () => {
  it('renders the navbar brand and the home page at /', () => {
    renderAt('/');

    expect(screen.getByRole('navigation')).toBeInTheDocument();
    expect(screen.getByRole('link', { name: 'Heimdall' })).toBeInTheDocument();
    expect(screen.getByRole('heading', { level: 1, name: 'Heimdall Actions' })).toBeInTheDocument();
    expect(screen.getByRole('main')).toContainElement(screen.getByRole('heading', { level: 1 }));
  });

  it('links the brand to /', () => {
    renderAt('/');

    expect(screen.getByRole('link', { name: 'Heimdall' })).toHaveAttribute('href', '/');
  });
});
