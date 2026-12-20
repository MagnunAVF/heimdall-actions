import { fireEvent, render, screen } from '@testing-library/react';
import { createMemoryRouter, RouterProvider } from 'react-router';
import { describe, expect, it } from 'vitest';

import { routes } from '../routes';

function renderAt(path: string) {
  const router = createMemoryRouter(routes, { initialEntries: [path] });
  render(<RouterProvider router={router} />);
  return router;
}

describe('NotFoundPage', () => {
  it('shows "Page not found" inside the layout for an unknown path', () => {
    renderAt('/nope');

    expect(screen.getByRole('heading', { name: 'Page not found' })).toBeInTheDocument();
    expect(screen.getByRole('link', { name: 'Heimdall' })).toBeInTheDocument();
  });

  it('goes back to the home page from the "Back to home" link', async () => {
    const router = renderAt('/nope');

    fireEvent.click(screen.getByRole('link', { name: 'Back to home' }));

    expect(
      await screen.findByRole('heading', { level: 1, name: 'Heimdall Actions' }),
    ).toBeInTheDocument();
    expect(router.state.location.pathname).toBe('/');
  });
});
