# ENG-11: React app scaffold: Vite, strict TS, routing, lint and tests (plan 1.4a)

Status: approved 2026-12-20. Milestone M1, lane web.

## Goal

Scaffold `web/` as a deliberately small app: Vite, React and strict TypeScript, Bootstrap (CSS
only), React Router with a layout and a 404 page, a typed `src/api` module (one `fetch` wrapper)
and a `useApi` hook, a Vite dev proxy from `/api` to the API, ESLint, Prettier, Vitest and React
Testing Library. `npm run lint`, `npm run typecheck` and `npm test` run in CI through
`make check` (the Makefile's `web-check` and CI's `npm ci` step already exist).

## Public API

Routes (route objects in `src/routes.tsx`, mounted with `createBrowserRouter` in `main.tsx` and
`createMemoryRouter` in tests):

| Path | Element |
|---|---|
| `/` | `Layout` (Bootstrap navbar, brand "Heimdall" linking to `/`, `<main>` with `<Outlet/>`) → index `HomePage` |
| `*` | `NotFoundPage` inside `Layout`: "Page not found" and a "Back to home" link to `/` |

`src/api/client.ts`:

```ts
export class ApiError extends Error { readonly status: number; readonly body: unknown }
export interface RequestOptions {
  method?: 'GET' | 'POST' | 'PUT' | 'PATCH' | 'DELETE';
  body?: unknown;
  signal?: AbortSignal;
}
export function apiRequest<T>(path: string, opts?: RequestOptions): Promise<T>;
```

Prefixes `/api`, sends `Accept: application/json`, JSON-encodes `body` with `Content-Type`,
returns `undefined` on 204, throws `ApiError` (status plus the JSON or text body) on non-2xx,
rethrows network errors and aborts unchanged. Endpoint functions (`getMe`) and the bearer token
arrive in ENG-12.

`src/hooks/useApi.ts`:

```ts
export type ApiState<T> =
  | { status: 'loading' }
  | { status: 'success'; data: T }
  | { status: 'error'; error: Error };
export function useApi<T>(
  fetcher: (signal: AbortSignal) => Promise<T>,
): ApiState<T> & { reload: () => void };
```

`fetcher` must be stable (module-level or `useCallback`). The hook aborts on unmount or fetcher
change and ignores stale results; non-`Error` rejections are wrapped in an `Error`.

Dev proxy: `/api` → `HEIMDALL_API_URL` (read with Vite's `loadEnv`), default
`http://localhost:8081`, no path rewrite.

Scripts: `dev`, `build` (`tsc -b && vite build`), `preview`, `lint` (`eslint . && prettier
--check .`), `format`, `typecheck` (`tsc -b --noEmit`), `test` (`vitest run`), `test:watch`.

TypeScript: `strict`, `noUncheckedIndexedAccess`, `noUnusedLocals`, `noUnusedParameters`,
`exactOptionalPropertyTypes`, `verbatimModuleSyntax`. ESLint: `@eslint/js` recommended,
typescript-eslint `strictTypeChecked`, react-hooks `recommended`.

## Tests

Vitest + React Testing Library in jsdom; no real network (`vi.mock` for `src/api`,
`vi.stubGlobal('fetch')` for the client itself).

| # | File | Case | Expected |
|---|---|---|---|
| 1 | Layout | render `/` | navbar brand "Heimdall" and home content |
| 2 | Layout | brand link | `href="/"` |
| 3 | NotFoundPage | `/nope` | "Page not found" inside the layout |
| 4 | NotFoundPage | click "Back to home" | home page shown |
| 5 | useApi | success | `loading` → `success` with data |
| 6 | useApi | `ApiError` rejection | `error` is that `ApiError` (status kept) |
| 7 | useApi | non-Error rejection | `error` is a wrapped `Error` |
| 8 | useApi | unmount mid-flight | signal aborted, no update after unmount |
| 9 | useApi | fetcher changes | old request aborted and its late result ignored; new result shown |
| 10 | useApi | `reload()` | back to `loading`, fetcher called again, new data |
| 11 | client | GET 200 JSON | parsed body; URL `/api/<path>`; `Accept` header |
| 12 | client | POST with body | JSON body and `Content-Type: application/json` |
| 13 | client | 204 | `undefined` |
| 14 | client | 404 JSON body | `ApiError` status 404 with the body |
| 15 | client | 500 text body | `ApiError` with the text body |
| 16 | client | fetch rejects | same error rejects |
| 17 | client | signal | same `AbortSignal` passed to `fetch` |

## Tasks

1. Docs: this plan and the M1 decision line.
2. Tooling skeleton: package.json, lockfile, TS, ESLint, Prettier, Vite and Vitest config.
3. `src/api` client (tests 11–17).
4. `useApi` hook (tests 5–10).
5. Layout, routes, home and 404 pages (tests 1–4).

## Approved decisions

- Dependencies beyond the M1 list: `@types/react`, `@types/react-dom` (React 19 ships no types),
  `@testing-library/dom` (required peer of RTL 16 and jest-dom 8) and `@eslint/js`. No
  `@types/node`: the Vite config uses `loadEnv`.
- TypeScript pinned to `~6.0.3` (typescript-eslint supports `<6.1`); `engines.node >=22.12`.
- Dev proxy default `http://localhost:8081` (8080 is Keycloak), overridable with
  `HEIMDALL_API_URL`; ENG-7 should use the same port.
