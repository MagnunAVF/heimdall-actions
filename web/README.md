# web

The Heimdall Actions frontend: Vite, React, strict TypeScript, Bootstrap (CSS only) and React
Router. Node 22.12 or later.

```sh
npm ci
npm run dev        # http://localhost:5173, /api proxied to the API
npm test           # Vitest + React Testing Library
npm run lint       # ESLint and Prettier --check
npm run typecheck
npm run build
```

The dev server proxies `/api` to `HEIMDALL_API_URL` (default `http://localhost:8081`), so the API
needs no CORS setup.

## Layout

- `src/routes.tsx`: route objects (layout, home, 404), shared by `main.tsx` and the tests.
- `src/api/client.ts`: `apiRequest<T>()`, the one `fetch` wrapper. Non-2xx responses throw
  `ApiError` (status and body).
- `src/hooks/useApi.ts`: `useApi(fetcher)` returns `loading | success | error` plus `reload()`.
  Pass a stable fetcher (module-level or `useCallback`).

Server state goes through `src/api` and `useApi`, never ad-hoc `fetch` in components. Unit tests
never hit the network: mock `src/api` with `vi.mock`, or stub `fetch` when testing the client.
