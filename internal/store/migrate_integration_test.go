//go:build integration

package store

import (
	"context"
	"net/url"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The migration tests run against a throwaway database on the `make up` PostgreSQL, so the dev
// database is never touched. DATABASE_URL (URL form) overrides the Compose default.
const (
	defaultDatabaseURL = "postgres://heimdall:heimdall@localhost:5432/heimdall?sslmode=disable" //nolint:gosec // dev-only Compose default
	testDatabase       = "heimdall_migrations_test"
)

// PostgreSQL error codes the schema is expected to raise.
const (
	uniqueViolation     = "23505"
	foreignKeyViolation = "23503"
	checkViolation      = "23514"
	invalidTextValue    = "22P02"
)

var coreTables = []string{"allowed_images", "executions", "pipelines", "project_members", "projects", "users"}

var coreEnums = map[string][]string{
	"execution_status": {"pending", "running", "succeeded", "failed"},
	"project_role":     {"owner", "developer", "viewer"},
}

var lookupIndexes = []string{
	"users_sub_key",
	"projects_name_key",
	"projects_created_by_idx",
	"project_members_pkey",
	"project_members_user_id_idx",
	"pipelines_project_id_name_key",
	"pipelines_created_by_idx",
	"executions_pipeline_id_created_at_idx",
	"executions_active_status_idx",
	"executions_triggered_by_idx",
	"allowed_images_image_key",
}

// freshDatabase drops and recreates testDatabase and returns its DSN. The statements are
// constants: database names cannot be query parameters.
func freshDatabase(ctx context.Context, t *testing.T) string {
	t.Helper()
	base := os.Getenv("DATABASE_URL")
	if base == "" {
		base = defaultDatabaseURL
	}
	admin, err := pgx.Connect(ctx, base)
	require.NoError(t, err, "is the stack up? run make up")
	t.Cleanup(func() { _ = admin.Close(context.Background()) })

	_, err = admin.Exec(ctx, "DROP DATABASE IF EXISTS heimdall_migrations_test WITH (FORCE)")
	require.NoError(t, err)
	_, err = admin.Exec(ctx, "CREATE DATABASE heimdall_migrations_test")
	require.NoError(t, err)
	t.Cleanup(func() {
		_, _ = admin.Exec(context.Background(), "DROP DATABASE IF EXISTS heimdall_migrations_test WITH (FORCE)")
	})

	u, err := url.Parse(base)
	require.NoError(t, err, "DATABASE_URL must be a postgres:// URL")
	u.Path = "/" + testDatabase
	return u.String()
}

// schema describes everything the migrations create in the public schema, for comparing one up
// with the next.
type schema struct {
	Tables      []string
	Columns     []string
	Constraints []string
	Indexes     []string
	Enums       map[string][]string
}

func readSchema(ctx context.Context, t *testing.T, conn *pgx.Conn) schema {
	t.Helper()
	strs := func(sql string) []string {
		rows, err := conn.Query(ctx, sql)
		require.NoError(t, err)
		out, err := pgx.CollectRows(rows, pgx.RowTo[string])
		require.NoError(t, err)
		return out
	}
	s := schema{
		Tables: strs(`SELECT table_name::text FROM information_schema.tables
			WHERE table_schema = 'public' AND table_name <> 'goose_db_version' ORDER BY 1`),
		Columns: strs(`SELECT concat_ws(' ', table_name, column_name, data_type, is_nullable, column_default)
			FROM information_schema.columns
			WHERE table_schema = 'public' AND table_name <> 'goose_db_version' ORDER BY 1`),
		Constraints: strs(`SELECT c.conrelid::regclass::text || ' ' || c.conname || ' ' || pg_get_constraintdef(c.oid)
			FROM pg_constraint c JOIN pg_namespace n ON n.oid = c.connamespace
			WHERE n.nspname = 'public' AND c.conrelid::regclass::text <> 'goose_db_version' ORDER BY 1`),
		Indexes: strs(`SELECT indexname::text FROM pg_indexes
			WHERE schemaname = 'public' AND tablename <> 'goose_db_version' ORDER BY 1`),
		Enums: map[string][]string{},
	}
	rows, err := conn.Query(ctx, `SELECT t.typname::text, e.enumlabel::text
		FROM pg_type t JOIN pg_enum e ON e.enumtypid = t.oid
		JOIN pg_namespace n ON n.oid = t.typnamespace
		WHERE n.nspname = 'public' ORDER BY t.typname, e.enumsortorder`)
	require.NoError(t, err)
	defer rows.Close()
	for rows.Next() {
		var typ, label string
		require.NoError(t, rows.Scan(&typ, &label))
		s.Enums[typ] = append(s.Enums[typ], label)
	}
	require.NoError(t, rows.Err())
	return s
}

func requireCode(t *testing.T, err error, code string) {
	t.Helper()
	var pgErr *pgconn.PgError
	require.ErrorAs(t, err, &pgErr, "want PostgreSQL error %s", code)
	assert.Equal(t, code, pgErr.Code, pgErr.Message)
}

func TestMigrateIntegration(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	dsn := freshDatabase(ctx, t)
	conn, err := pgx.Connect(ctx, dsn)
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.Close(context.Background()) })

	require.Empty(t, readSchema(ctx, t, conn).Tables, "database must start empty")

	var first schema
	t.Run("up on an empty database", func(t *testing.T) {
		require.NoError(t, Migrate(ctx, dsn))

		first = readSchema(ctx, t, conn)
		assert.Equal(t, coreTables, first.Tables)
		assert.Equal(t, coreEnums, first.Enums)

		db, err := openDB(ctx, dsn)
		require.NoError(t, err)
		defer func() { _ = db.Close() }()
		p, err := newProvider(db)
		require.NoError(t, err)
		version, err := p.GetDBVersion(ctx)
		require.NoError(t, err)
		sources := p.ListSources()
		assert.Equal(t, sources[len(sources)-1].Version, version)
	})

	t.Run("migrate again is a no-op", func(t *testing.T) {
		require.NoError(t, Migrate(ctx, dsn))
		assert.Equal(t, first, readSchema(ctx, t, conn))
	})

	t.Run("lookup indexes exist", func(t *testing.T) {
		for _, idx := range lookupIndexes {
			assert.Contains(t, first.Indexes, idx)
		}
	})

	t.Run("constraints, defaults, cascade and restrict", func(t *testing.T) {
		exec := func(sql string, args ...any) error {
			_, err := conn.Exec(ctx, sql, args...)
			return err
		}
		var alice, bob, project, pipeline, execution string
		require.NoError(t, conn.QueryRow(ctx,
			`INSERT INTO users (sub, username, email) VALUES ('sub-alice', 'alice', 'alice@example.com') RETURNING id`).Scan(&alice))
		require.NoError(t, conn.QueryRow(ctx,
			`INSERT INTO users (sub, username) VALUES ('sub-bob', 'bob') RETURNING id`).Scan(&bob))
		requireCode(t, exec(`INSERT INTO users (sub, username) VALUES ('sub-alice', 'other')`), uniqueViolation)

		require.NoError(t, conn.QueryRow(ctx,
			`INSERT INTO projects (name, created_by) VALUES ('heimdall', $1) RETURNING id`, alice).Scan(&project))
		requireCode(t, exec(`INSERT INTO projects (name, created_by) VALUES ('heimdall', $1)`, bob), uniqueViolation)

		require.NoError(t, exec(`INSERT INTO project_members (project_id, user_id, role) VALUES ($1, $2, 'owner')`, project, alice))
		require.NoError(t, exec(`INSERT INTO project_members (project_id, user_id, role) VALUES ($1, $2, 'developer')`, project, bob))
		requireCode(t, exec(`INSERT INTO project_members (project_id, user_id, role) VALUES ($1, $2, 'viewer')`, project, bob), uniqueViolation)
		requireCode(t, exec(`INSERT INTO project_members (project_id, user_id, role) VALUES ($1, gen_random_uuid(), 'viewer')`, project), foreignKeyViolation)
		requireCode(t, exec(`INSERT INTO project_members (project_id, user_id, role) VALUES ($1, $2, 'admin')`, project, bob), invalidTextValue)

		require.NoError(t, conn.QueryRow(ctx,
			`INSERT INTO pipelines (project_id, name, image, script, created_by)
			 VALUES ($1, 'build', 'alpine:3.20', 'echo hi', $2) RETURNING id`, project, alice).Scan(&pipeline))
		requireCode(t, exec(`INSERT INTO pipelines (project_id, name, image, script, created_by)
			VALUES ($1, 'build', 'alpine:3.20', 'echo again', $2)`, project, bob), uniqueViolation)

		var status string
		require.NoError(t, conn.QueryRow(ctx,
			`INSERT INTO executions (pipeline_id, triggered_by, image, script)
			 VALUES ($1, $2, 'alpine:3.20', 'echo hi') RETURNING id, status::text`, pipeline, bob).Scan(&execution, &status))
		assert.NotEmpty(t, execution)
		assert.Equal(t, "pending", status)
		requireCode(t, exec(`INSERT INTO executions (pipeline_id, triggered_by, image, script, status)
			VALUES ($1, $2, 'alpine:3.20', 'x', 'done')`, pipeline, bob), invalidTextValue)
		requireCode(t, exec(`INSERT INTO executions (pipeline_id, triggered_by, image, script, finished_at)
			VALUES ($1, $2, 'alpine:3.20', 'x', now())`, pipeline, bob), checkViolation)
		requireCode(t, exec(`INSERT INTO executions (pipeline_id, triggered_by, image, script, status, started_at, finished_at)
			VALUES ($1, $2, 'alpine:3.20', 'x', 'succeeded', now(), now() - interval '1 minute')`, pipeline, bob), checkViolation)
		require.NoError(t, exec(`INSERT INTO executions (pipeline_id, triggered_by, image, script, status, started_at, finished_at)
			VALUES ($1, $2, 'alpine:3.20', 'x', 'failed', now() - interval '1 minute', now())`, pipeline, bob))
		requireCode(t, exec(`INSERT INTO executions (pipeline_id, triggered_by, image, script)
			VALUES (gen_random_uuid(), $1, 'alpine:3.20', 'x')`, bob), foreignKeyViolation)

		require.NoError(t, exec(`INSERT INTO allowed_images (image) VALUES ('alpine:3.20')`))
		requireCode(t, exec(`INSERT INTO allowed_images (image, description) VALUES ('alpine:3.20', 'again')`), uniqueViolation)

		requireCode(t, exec(`DELETE FROM users WHERE id = $1`, alice), foreignKeyViolation)
		requireCode(t, exec(`DELETE FROM users WHERE id = $1`, bob), foreignKeyViolation)

		require.NoError(t, exec(`DELETE FROM projects WHERE id = $1`, project))
		for _, table := range []string{"project_members", "pipelines", "executions"} {
			var n int
			require.NoError(t, conn.QueryRow(ctx, "SELECT count(*) FROM "+pgx.Identifier{table}.Sanitize()).Scan(&n))
			assert.Zero(t, n, "%s rows should cascade with the project", table)
		}
		require.NoError(t, exec(`DELETE FROM users WHERE id = $1`, alice), "alice owns nothing once the project is gone")
	})

	t.Run("down to zero", func(t *testing.T) {
		db, err := openDB(ctx, dsn)
		require.NoError(t, err)
		defer func() { _ = db.Close() }()
		p, err := newProvider(db)
		require.NoError(t, err)
		_, err = p.DownTo(ctx, 0)
		require.NoError(t, err)

		s := readSchema(ctx, t, conn)
		assert.Empty(t, s.Tables)
		assert.Empty(t, s.Enums)
		assert.Empty(t, s.Indexes)
	})

	t.Run("up again gives the same schema", func(t *testing.T) {
		require.NoError(t, Migrate(ctx, dsn))
		assert.Equal(t, first, readSchema(ctx, t, conn))
	})
}
