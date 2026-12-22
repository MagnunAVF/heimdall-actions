# ENG-10: Store package: pgx pool, sqlc queries, transactions (plan 1.3b)

Status: approved 2026-12-20. Milestone M1, lane store.

## Goal

Add `sqlc.yaml`, `internal/store/queries`, the generated `internal/store/db`, the pgx v5 pool
constructor, a `WithTx` helper and the `Store` interface that other packages consume (the cache
in ENG-13, the API in ENG-14). Acceptance: M1 exit criterion 7 (`make generate` gives no diff,
`internal/store/db` is produced only by sqlc, integration tests cover every query).

## Public API

```go
// package store (internal/store)

// NewPool parses dsn, opens a pgxpool and pings it.
// Malformed dsn → "parsing dsn: …"; unreachable → wraps errs.ErrUnavailable.
func NewPool(ctx context.Context, dsn string) (*pgxpool.Pool, error)

type Store interface {
    UpsertUser(ctx context.Context, p UpsertUserParams) (User, error)
    GetUser(ctx context.Context, id uuid.UUID) (User, error)
    GetUserBySub(ctx context.Context, sub string) (User, error)
    CreateProject(ctx context.Context, p CreateProjectParams) (Project, error)
    GetProject(ctx context.Context, id uuid.UUID) (Project, error)
    AddProjectMember(ctx context.Context, p AddProjectMemberParams) (ProjectMember, error)
    GetMemberRole(ctx context.Context, projectID, userID uuid.UUID) (ProjectRole, error)
    ListAllowedImages(ctx context.Context) ([]AllowedImage, error)
    CreateExecution(ctx context.Context, p CreateExecutionParams) (Execution, error)
    GetExecution(ctx context.Context, id uuid.UUID) (Execution, error)
    WithTx(ctx context.Context, fn func(Store) error) error
}

// Postgres implements Store on a pool or on a transaction.
func New(pool *pgxpool.Pool) *Postgres
```

- Model and parameter types are aliases of the sqlc types (`type User = db.User`, …), so
  callers import only `store`, never `internal/store/db`.
- `UpsertUser` is `INSERT … ON CONFLICT (sub) DO UPDATE` (username, email, `updated_at`).
- `ListAllowedImages` is ordered by image.
- `WithTx` commits when `fn` returns nil and rolls back when it returns an error or panics (the
  panic is re-raised). A nested `WithTx` uses a savepoint (pgx `Tx.Begin`). The rollback uses
  a context detached from the caller's (5 s timeout), so it still runs after a cancellation.

Error mapping (every method; the original error stays in the chain):

| Cause | Sentinel |
|---|---|
| `pgx.ErrNoRows` | `errs.ErrNotFound` |
| 23505 unique violation | `errs.ErrConflict` |
| 23503 foreign-key violation | `errs.ErrNotFound` (the referenced row is missing) |
| 23514 check violation, 22P02 invalid text (enum) | `errs.ErrInvalidInput` |
| connection failure | `errs.ErrUnavailable` |
| other | wrapped, no sentinel |

`sqlc.yaml`: engine postgresql, schema `internal/store/migrations` (goose annotations, no
database needed), queries `internal/store/queries`, output `internal/store/db`, `pgx/v5`,
`emit_interface`, `emit_pointers_for_null_types`, `emit_enum_valid_method`, `uuid` →
`github.com/google/uuid.UUID`.

## Tests

Unit (`make check`, no database):

| Test | Case | Expected |
|---|---|---|
| `TestNewPool` | malformed dsn | error containing `parsing dsn` |
| | nothing listening on 127.0.0.1:1 | `errs.ErrUnavailable`, under 5 s |
| | context already cancelled | error, no hang |
| `TestMapErr` | nil, ErrNoRows, 23505, 23503, 23514, 22P02, connect error, other | nil, NotFound, Conflict, NotFound, InvalidInput, InvalidInput, Unavailable, no sentinel; `*pgconn.PgError` still reachable |
| `TestWithTx` (fake tx) | fn returns nil | commit, no rollback |
| | fn returns error | rollback, fn's error returned |
| | fn panics | rollback, panic re-raised |
| | Begin fails | fn not called, error returned |
| | Commit fails | error returned |
| | ctx cancelled inside fn | rollback still runs (detached context, 5 s timeout) |

Integration (`internal/store/store_integration_test.go`, `//go:build integration`, throwaway
database `heimdall_store_test`, migrated with `Migrate`; `DATABASE_URL` overrides the Compose
default):

| Query | Cases |
|---|---|
| UpsertUser | creates; same sub again → same id, new username, still one row |
| GetUser / GetUserBySub | found; unknown → ErrNotFound |
| CreateProject | ok; duplicate name → ErrConflict; unknown creator → ErrNotFound |
| GetProject | found; missing → ErrNotFound |
| AddProjectMember | ok; duplicate → ErrConflict; unknown user → ErrNotFound |
| GetMemberRole | role; non-member → ErrNotFound |
| ListAllowedImages | empty; fixtures → sorted by image |
| CreateExecution | UUID and status `pending`; unknown pipeline → ErrNotFound |
| GetExecution | found; missing → ErrNotFound |
| WithTx | error → rolled back; nil → committed; panic → rolled back; failed statement → rolled back; inner error rolls back only the savepoint |

## Tasks

1. Docs: this plan and the M1 Decisions line.
2. `NewPool` and the error mapping, unit tests first.
3. `sqlc.yaml`, queries, generated `db`, `Store`/`Postgres` and the query integration tests.
4. `WithTx`: unit tests with a fake tx and the rollback integration tests.

## Approved decisions

- 2026-12-20: `github.com/google/uuid` (already indirect) becomes a direct dependency and the
  sqlc type for `uuid`.
- 2026-12-20: `store` exposes aliases of the sqlc models and params; callers never import
  `internal/store/db`.
- 2026-12-20: Foreign-key violations map to `errs.ErrNotFound`.
- 2026-12-20: Pipelines and allowed images in the integration tests come from parameterized raw
  SQL fixtures in the test file; no `CreatePipeline`/`AddAllowedImage` queries (M2) and no
  whitelist seeding in ENG-10.
- 2026-12-20: `GetUserBySub` is included (ENG-14 needs it).
