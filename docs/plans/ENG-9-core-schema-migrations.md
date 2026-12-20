# ENG-9: PostgreSQL schema: goose migrations for the core entities (plan 1.3a)

Status: approved 2026-12-19. Milestone M1, lane store.

## Goal

Create the initial goose migrations for the core entities, embedded in
`internal/store/migrations`, plus `store.Migrate(ctx, dsn)`. Acceptance: M1 exit criterion 6
(up, all the way down and up again against an empty PostgreSQL, with foreign keys and indexes).

## Public API

```go
// package migrations (internal/store/migrations)
//go:embed *.sql
var FS embed.FS

// package store (internal/store)
// Migrate applies every pending migration in migrations.FS to the database at dsn.
func Migrate(ctx context.Context, dsn string) error
```

- Uses goose's `Provider` API (no package globals), a connection from `pgx.ParseConfig` +
  `stdlib.OpenDB`, and goose's Postgres session locker (advisory lock), so API replicas started
  with `--migrate` do not race.
- Errors: malformed DSN → `parsing dsn: …` (no network); unreachable database → wraps
  `errs.ErrUnavailable`; a failing migration → `applying migrations: …`.
- No logging inside; the caller (ENG-14, `--migrate`) logs.
- Manual rollback: `go tool goose -dir internal/store/migrations postgres "$DSN" down`.

## Schema

Sequential goose files, one transaction each, every file with a full `Down`. `timestamps` means
`created_at` and `updated_at`, `timestamptz NOT NULL DEFAULT now()`; queries set `updated_at`
(no triggers). Every primary key is `uuid DEFAULT gen_random_uuid()`.

| File | Contents |
|---|---|
| `00001_users.sql` | `users(id, sub text NOT NULL UNIQUE, username text NOT NULL, email text NULL, timestamps)` |
| `00002_projects.sql` | `projects(id, name text NOT NULL UNIQUE, description text NOT NULL DEFAULT '', created_by → users RESTRICT, timestamps)`; enum `project_role (owner, developer, viewer)`; `project_members(project_id → projects CASCADE, user_id → users CASCADE, role, created_at, PK(project_id, user_id))`, index on `user_id` |
| `00003_pipelines.sql` | `pipelines(id, project_id → projects CASCADE, name, image, script, created_by → users RESTRICT, timestamps, UNIQUE(project_id, name))` |
| `00004_executions.sql` | enum `execution_status (pending, running, succeeded, failed)`; `executions(id, pipeline_id → pipelines CASCADE, triggered_by → users RESTRICT, status DEFAULT 'pending', image, script, created_at, started_at NULL, finished_at NULL, updated_at)`; checks: `finished_at` only when succeeded/failed, `finished_at >= started_at`; indexes `(pipeline_id, created_at DESC)` and partial `status` WHERE pending/running |
| `00005_allowed_images.sql` | `allowed_images(id, image text NOT NULL UNIQUE, description text NOT NULL DEFAULT '', created_at)` |

Foreign-key columns not covered by a primary key or unique index get their own index
(`projects.created_by`, `pipelines.created_by`, `executions.triggered_by`).

## Tests

Unit (`make check`, no database):

| Test | Case | Expected |
|---|---|---|
| `TestMigrationFiles` | every file in `migrations.FS` | named `NNNNN_<slug>.sql`, versions 1..n without gaps, has `-- +goose Up` and `-- +goose Down` |
| `TestMigrate` | malformed DSN | error containing `parsing dsn`, no connection attempt |
| | nothing listening (`127.0.0.1:1`) | `errors.Is(err, errs.ErrUnavailable)` |
| | context already cancelled | returns an error, no hang |

Integration (`internal/store/migrate_integration_test.go`, `//go:build integration`, needs
`make up`). It drops and recreates a throwaway database `heimdall_migrations_test` with constant
SQL (no formatting) so the dev database is untouched. `DATABASE_URL` overrides the Compose
default `postgres://heimdall:heimdall@localhost:5432/heimdall?sslmode=disable`.

| Case | Expected |
|---|---|
| Up on an empty database | 6 tables and 2 enums exist; goose version = latest |
| `Migrate` again | no error, no change |
| Constraints | duplicate `sub` → 23505; member with a missing user → 23503; unknown status/role → 22P02; `finished_at` on a pending execution → 23514; duplicate member, image, pipeline name in a project → 23505 |
| Defaults | a new execution gets a UUID and status `pending` |
| Cascade / restrict | deleting a project removes its members, pipelines and executions; deleting a user who created a project → 23503 |
| Indexes | lookup indexes exist (`pg_indexes`) |
| Down to 0 | every table and enum is gone |
| Up again | same schema as the first up |

## Tasks

1. Docs: this plan and the M1 Decisions lines.
2. `store.Migrate`, the embedded `migrations.FS` with `00001_users.sql`, and the unit tests
   (failing first).
3. Migrations 00002–00005 and the integration test (failing first on the missing tables).

## Approved decisions

- 2026-12-19: Every table uses a UUID primary key (`gen_random_uuid()`); `users.sub` is a
  separate unique column.
- 2026-12-19: A pipeline is a saved job definition (image + script) in a project; each execution
  snapshots image and script, so editing a pipeline does not rewrite history.
- 2026-12-19: Image columns have no foreign key to `allowed_images`; the API enforces the
  whitelist (M2), and removing an image does not break history.
- 2026-12-19: Deleting a project cascades to members, pipelines and executions; references to
  users (`created_by`, `triggered_by`) are `ON DELETE RESTRICT`.
- 2026-12-19: Project roles are `owner | developer | viewer`, a Postgres enum like
  `execution_status`.
- 2026-12-19: No seed data in migrations; dev whitelist seeding comes later (ENG-10 or a dev
  script).
- 2026-12-19: The migration integration test lives in `internal/store` (single package), not
  `test/integration/`. No ADR.
