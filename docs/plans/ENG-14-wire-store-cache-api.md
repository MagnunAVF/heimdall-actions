# ENG-14: Wire store and cache into the API (plan 1.2c)

Status: approved 2026-12-23. Milestone M1, lane api (plus `store.OpenPool` in the store lane).

## Goal

Connect the pgx pool, the Redis client and both caches in `cmd/api`, make `/readyz` check
PostgreSQL and Redis, and make `GET /api/v1/me` save and return the user. Acceptance: M1 exit
criteria 9 and 11, and the manual login and logout check of criterion 10.

## Routes

| Route | Result |
|---|---|
| `GET /readyz` | 200 `{"status":"ready"}`, or 503 `{"status":"not ready","checks":{"postgres":"ok","redis":"down"}}`; error details only in the log |
| `GET /api/v1/me` | upserts the user, returns `id`, `sub`, `username`, `email` (or null), `created_at`, `updated_at`; 503 when PostgreSQL is unreachable or takes over 5 s |

## Go API

```go
// internal/api: new fields in Options
Store     store.Store
Images    *cache.AllowedImages // unused until M2
Roles     *cache.ProjectRoles  // unused until M2
Readiness []ReadinessCheck     // run in parallel, 2 s limit each

type ReadinessCheck struct {
    Name  string
    Check func(context.Context) error
}

// internal/store: like NewPool, but does not connect. NewPool reuses it.
func OpenPool(ctx context.Context, dsn string) (*pgxpool.Pool, error)
```

`cmd/api`: flag `-migrate`; `HEIMDALL_DATABASE_URL` and `HEIMDALL_REDIS_URL` default to the local
Compose stack.

## Tests

| Area | Case | Expected |
|---|---|---|
| `/readyz` | both up | 200 |
| | PostgreSQL down, Redis down, or both | 503 naming what is down, no error details in the body |
| | a check hangs | 503 after the time limit |
| `/me` | valid token | upsert by `sub`, stored row returned |
| | no email / no username in the token | null / falls back to `sub` |
| | database unreachable, slow, or no store configured | 503 |
| | other database error | 500 with a generic message |
| | invalid token | 401, store not called |
| `OpenPool` | bad DSN / server down | error without the password / no error |
| `cmd/api` | bad database or Redis URL | fails before listening, no password in the error |
| | both services down | starts; `/healthz` 200, `/readyz` 503 |
| | `-migrate` with the database down | exits with an error |
| Integration | real Keycloak, PostgreSQL and Redis | two `/me` calls create one row; `/readyz` 200; `-migrate` creates the tables |

Existing tests changed, as approved: `TestMeReturnsVerifiedClaims` and the valid-token case of
`TestRealKeycloakToken` expect the stored user; `newAuthApp` and `TestClaimsFrom` get a fake store
with unchanged checks.

## Tasks

1. Docs: this plan and the M1 Decisions line.
2. `store.OpenPool`.
3. `/readyz` checks.
4. `/me` with the stored user.
5. `cmd/api` wiring and `-migrate`.
6. Integration tests and the outdated "until ENG-14" notes in `web/`.

Then the manual browser check with the dev user `alice`; its result goes in the PR.

## Approved decisions

- 2026-12-23: the API starts without PostgreSQL or Redis; `/readyz` reports them.
- 2026-12-23: `-migrate` applies the migrations and then serves.
- 2026-12-23: Redis down means 503 on `/readyz` (exit criterion 9), although reads fall back to
  PostgreSQL. Revisit in M6, when Kubernetes probes use it.
- No new dependencies.
