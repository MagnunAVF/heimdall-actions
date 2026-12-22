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
needs no CORS setup. Login uses the Keycloak from `make up` at `VITE_KEYCLOAK_URL` (default
`http://localhost:8080`; realm `heimdall`, client `heimdall-web`, dev users `alice` and `bob`).
See `.env.example`.

## Layout

- `src/routes.tsx`: route objects (layout, home, `/me`, 404), shared by `main.tsx` and the tests.
  Pages that need a logged-in user go inside `<RequireAuth>`; home and 404 are public.
- `src/auth/`: `createKeycloak()`, `AuthProvider` (inits `keycloak-js` once with PKCE S256,
  refreshes the token when it has under 30 s left, hands it to `src/api`), `useAuth()`
  (`loading | error | unauthenticated | authenticated`, with `login`/`logout`) and
  `RequireAuth` (redirects to Keycloak and back). Tokens stay in memory.
- `src/api/client.ts`: `apiRequest<T>()`, the one `fetch` wrapper. Non-2xx responses throw
  `ApiError` (status and body). Once logged in, every call carries `Authorization: Bearer`.
- `src/api/me.ts`: `getMe()` for `GET /api/v1/me`, normalized to `sub`, `username`, `email`
  (accepts the token-claims shape the API returns until ENG-14).
- `src/hooks/useApi.ts`: `useApi(fetcher)` returns `loading | success | error` plus `reload()`.
  Pass a stable fetcher (module-level or `useCallback`).

Server state goes through `src/api` and `useApi`, never ad-hoc `fetch` in components. Unit tests
never hit the network: mock `src/api` with `vi.mock`, or stub `fetch` when testing the client.
Mock `keycloak-js` with `vi.mock('keycloak-js', () => ({ default: vi.fn() }))` and use
`setupKeycloak()` from `src/test/fakeKeycloak.ts`; `renderApp()` renders the routes inside an
`AuthProvider`.
