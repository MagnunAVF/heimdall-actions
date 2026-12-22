# ENG-12: Keycloak login, session handling and the /me view (plan 1.4b)

Status: approved 2026-12-20. Milestone M1, lane web. Depends on ENG-11 and ENG-6 (both closed).

## Goal

Log users in with `keycloak-js` (authorization code flow with PKCE S256, realm `heimdall`,
client `heimdall-web`), keep the session in a small auth context, refresh the token before it
expires, end the Keycloak session on logout, send the bearer token on every `src/api` call, and
show the user returned by `GET /api/v1/me` on a protected `/me` page through `useApi`.
Acceptance: M1 exit criterion 10. The real round trip is checked by hand under exit criterion 11,
once ENG-14 lands.

## Public API (`web/src`)

```ts
// api/client.ts (added; existing behaviour unchanged)
export type AccessTokenProvider = () => Promise<string>;
export function setAccessTokenProvider(p: AccessTokenProvider | null): void;

// api/me.ts
export interface Me { sub: string; username: string; email: string | null }
export function getMe(signal: AbortSignal): Promise<Me>; // GET /api/v1/me, normalized

// auth/keycloak.ts
export function createKeycloak(): Keycloak;

// auth/AuthProvider.tsx, auth/useAuth.ts
export type AuthState =
  | { status: 'loading' }
  | { status: 'error'; error: Error }
  | { status: 'unauthenticated'; login: (redirectUri?: string) => Promise<void> }
  | { status: 'authenticated'; username: string; logout: () => Promise<void> };
export function AuthProvider(props: { keycloak: Keycloak; children: ReactNode }): JSX.Element;
export function useAuth(): AuthState; // without a provider: unauthenticated, login is a no-op

// auth/RequireAuth.tsx
export function RequireAuth(props: { children: ReactNode }): JSX.Element;
```

Behaviour:

- `apiRequest` awaits the registered provider before each request and sends
  `Authorization: Bearer <token>`. With no provider, no header. If the provider rejects, the
  request rejects with that error and `fetch` is not called.
- `getMe` accepts both the ENG-8 claims shape and the agreed shape: `username` is
  `username ?? preferred_username ?? sub`, a missing `email` becomes null (added 2026-12-22).
- `createKeycloak()` uses `VITE_KEYCLOAK_URL` (default `http://localhost:8080`); realm and client
  id are constants.
- `AuthProvider` calls `init({ pkceMethod: 'S256', checkLoginIframe: false })` once per instance
  (safe under StrictMode); no `onLoad`. Tokens stay in memory.
- When authenticated, it registers a token provider that runs `updateToken(30)` and returns
  `keycloak.token`; on refresh failure it calls `login()` and rejects. `onTokenExpired` also runs
  `updateToken`. Unmount clears the provider.
- `logout()` calls `keycloak.logout({ redirectUri: origin + '/' })` (RP-initiated logout).
- `RequireAuth`: spinner while loading, `login({ redirectUri: current URL })` when
  unauthenticated, children when authenticated.
- Routes: `/me` (`MePage` inside `RequireAuth`) is new; home and 404 stay public. When
  authenticated, the navbar shows a "Me" link, the username and a "Log out" button.

## Tests

| # | File | Case |
|---|---|---|
| 1 | `api/client.auth.test.ts` | Provider set: request carries `Authorization: Bearer t1` |
| 2 | 〃 | Provider called per request (a refreshed token is used next time) |
| 3 | 〃 | No provider: no `Authorization` header |
| 4 | 〃 | Provider rejects: `apiRequest` rejects with that error, `fetch` not called |
| 5 | 〃 | `setAccessTokenProvider(null)` removes the header |
| 6 | `api/me.test.ts` | `getMe` calls `apiRequest('/v1/me', { signal })` |
| 6a | 〃 | ENG-8 claims (`preferred_username`, no `email`) → `username`, `email: null` |
| 6b | 〃 | `username` wins over `preferred_username` |
| 6c | 〃 | No username at all → `sub` |
| 7 | `auth/AuthProvider.test.tsx` | Loading, then `init` once with PKCE S256 even under StrictMode |
| 8 | 〃 | `init` → true: authenticated, username from `preferred_username`, provider registered |
| 9 | 〃 | `init` → false: unauthenticated |
| 10 | 〃 | `init` rejects: error state |
| 11 | 〃 | Token provider calls `updateToken(30)` and returns the fresh token |
| 12 | 〃 | `updateToken` rejects: `login()` called, provider rejects |
| 13 | 〃 | `onTokenExpired` triggers `updateToken` |
| 14 | 〃 | `logout()` calls `keycloak.logout({ redirectUri: origin + '/' })` |
| 15 | 〃 | Unmount clears the token provider |
| 15a | 〃 | Token provider is registered before children's effects see `authenticated` (added 2026-12-22) |
| 16 | `auth/RequireAuth.test.tsx` | Unauthenticated: `login` with the current URL, children hidden |
| 17 | 〃 | Authenticated: children rendered |
| 18 | 〃 | Loading: spinner, no `login` |
| 19 | `pages/MePage.test.tsx` | Authenticated: loading, then username, email, sub from `getMe` |
| 20 | 〃 | `email: null` shows "—" |
| 21 | 〃 | API error (ApiError 500): alert, "Retry" fetches again |
| 22 | 〃 | `/me` through `routes` while unauthenticated redirects to Keycloak |
| 23 | `components/Layout.auth.test.tsx` | Authenticated: username and "Log out"; click calls `keycloak.logout` |
| 24 | 〃 | Unauthenticated: no Log out button, no username |

Tests 7–24 use `vi.mock('keycloak-js')`; 19–22 also `vi.mock` the `src/api/me` module.

## Tasks

1. docs: this plan and the M1 Decisions line.
2. API client bearer token provider and `getMe` (tests 1–6).
3. `keycloak-js`, `createKeycloak`, `AuthProvider`, `useAuth`, `RequireAuth` (tests 7–18).
4. `/me` page, routes, layout user menu and logout, `main.tsx` wiring, `.env.example`, README
   (tests 19–24).

## Dependencies

- `keycloak-js` (`^26.2.5`, runtime) is the only new package. It is pre-approved: it is on the
  M1 approved dependency list (`docs/milestones/M1.md`, "Open questions", web list), and the
  2026-10-15 decision "The dependency list under Open questions is approved" covers it. No
  other package was added.

## Approved decisions

- `/api/v1/me` returns JSON with at least `sub`, `username` and `email` (string or null). ENG-14
  may add fields (`id`, `created_at`, ...).
- 2026-12-22: ENG-8 merged returning raw claims (`preferred_username`), so `getMe` normalizes
  both shapes instead of ENG-8 changing.
- Only `/me` (and later feature pages) require login; home and 404 stay public, so the existing
  Layout/NotFound tests keep rendering `routes` without a provider.
- No `onLoad` in `init`: no silent SSO check; `RequireAuth` calls `login()` when needed, and
  Keycloak's SSO cookie makes a reload of `/me` a password-free round trip.
- Only the Keycloak URL comes from the environment (`VITE_KEYCLOAK_URL`); realm `heimdall` and
  client `heimdall-web` are constants.
