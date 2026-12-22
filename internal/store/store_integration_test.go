//go:build integration

package store_test

import (
	"context"
	"net/url"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/MagnunAVF/heimdall-actions/internal/platform/errs"
	"github.com/MagnunAVF/heimdall-actions/internal/store"
)

// The store tests run against a throwaway database on the `make up` PostgreSQL, separate from
// the migration test's, so the dev database is never touched. DATABASE_URL (URL form) overrides
// the Compose default.
const storeTestDatabaseURL = "postgres://heimdall:heimdall@localhost:5432/heimdall?sslmode=disable" //nolint:gosec // dev-only Compose default

// storeTestDB recreates heimdall_store_test, migrates it and returns a pool on it. The DDL is
// constant: database names cannot be query parameters.
func storeTestDB(ctx context.Context, t *testing.T) *pgxpool.Pool {
	t.Helper()
	base := os.Getenv("DATABASE_URL")
	if base == "" {
		base = storeTestDatabaseURL
	}
	admin, err := store.NewPool(ctx, base)
	require.NoError(t, err, "is the stack up? run make up")
	t.Cleanup(admin.Close)

	_, err = admin.Exec(ctx, "DROP DATABASE IF EXISTS heimdall_store_test WITH (FORCE)")
	require.NoError(t, err)
	_, err = admin.Exec(ctx, "CREATE DATABASE heimdall_store_test")
	require.NoError(t, err)
	t.Cleanup(func() {
		_, _ = admin.Exec(context.Background(), "DROP DATABASE IF EXISTS heimdall_store_test WITH (FORCE)")
	})

	u, err := url.Parse(base)
	require.NoError(t, err, "DATABASE_URL must be a postgres:// URL")
	u.Path = "/heimdall_store_test"
	dsn := u.String()

	require.NoError(t, store.Migrate(ctx, dsn))
	pool, err := store.NewPool(ctx, dsn)
	require.NoError(t, err)
	t.Cleanup(pool.Close) // registered last, so it closes before the database is dropped
	return pool
}

func ptr[T any](v T) *T { return &v }

// Fixtures for rows that no M1 query creates. Parameterized; test-only.
func insertPipeline(ctx context.Context, t *testing.T, pool *pgxpool.Pool, projectID, createdBy uuid.UUID, name string) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	require.NoError(t, pool.QueryRow(ctx,
		`INSERT INTO pipelines (project_id, name, image, script, created_by)
		 VALUES ($1, $2, 'alpine:3.20', 'echo hi', $3) RETURNING id`,
		projectID, name, createdBy).Scan(&id))
	return id
}

func insertAllowedImage(ctx context.Context, t *testing.T, pool *pgxpool.Pool, image, description string) {
	t.Helper()
	_, err := pool.Exec(ctx, `INSERT INTO allowed_images (image, description) VALUES ($1, $2)`, image, description)
	require.NoError(t, err)
}

func TestStoreIntegration(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	pool := storeTestDB(ctx, t)
	s := store.New(pool)
	var _ store.Store = s

	var alice, bob store.User
	var project store.Project
	var pipeline uuid.UUID

	t.Run("UpsertUser creates, then updates by sub", func(t *testing.T) {
		var err error
		alice, err = s.UpsertUser(ctx, store.UpsertUserParams{Sub: "sub-alice", Username: "alice", Email: ptr("alice@example.com")})
		require.NoError(t, err)
		assert.NotEqual(t, uuid.Nil, alice.ID)
		assert.Equal(t, "sub-alice", alice.Sub)
		assert.Equal(t, "alice", alice.Username)
		require.NotNil(t, alice.Email)
		assert.Equal(t, "alice@example.com", *alice.Email)

		again, err := s.UpsertUser(ctx, store.UpsertUserParams{Sub: "sub-alice", Username: "alice2"})
		require.NoError(t, err)
		assert.Equal(t, alice.ID, again.ID)
		assert.Equal(t, "alice2", again.Username)
		assert.Nil(t, again.Email)
		assert.Equal(t, alice.CreatedAt, again.CreatedAt)
		assert.False(t, again.UpdatedAt.Before(alice.UpdatedAt))
		alice = again

		var n int
		require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM users WHERE sub = $1`, "sub-alice").Scan(&n))
		assert.Equal(t, 1, n)

		bob, err = s.UpsertUser(ctx, store.UpsertUserParams{Sub: "sub-bob", Username: "bob"})
		require.NoError(t, err)
		assert.NotEqual(t, alice.ID, bob.ID)
	})

	t.Run("GetUser and GetUserBySub", func(t *testing.T) {
		got, err := s.GetUser(ctx, alice.ID)
		require.NoError(t, err)
		assert.Equal(t, alice, got)

		got, err = s.GetUserBySub(ctx, "sub-bob")
		require.NoError(t, err)
		assert.Equal(t, bob, got)

		_, err = s.GetUser(ctx, uuid.New())
		require.ErrorIs(t, err, errs.ErrNotFound)
		_, err = s.GetUserBySub(ctx, "sub-nobody")
		require.ErrorIs(t, err, errs.ErrNotFound)
	})

	t.Run("CreateProject and GetProject", func(t *testing.T) {
		var err error
		project, err = s.CreateProject(ctx, store.CreateProjectParams{Name: "heimdall", Description: "CI", CreatedBy: alice.ID})
		require.NoError(t, err)
		assert.NotEqual(t, uuid.Nil, project.ID)
		assert.Equal(t, "heimdall", project.Name)
		assert.Equal(t, "CI", project.Description)
		assert.Equal(t, alice.ID, project.CreatedBy)

		got, err := s.GetProject(ctx, project.ID)
		require.NoError(t, err)
		assert.Equal(t, project, got)

		_, err = s.CreateProject(ctx, store.CreateProjectParams{Name: "heimdall", CreatedBy: bob.ID})
		require.ErrorIs(t, err, errs.ErrConflict)
		_, err = s.CreateProject(ctx, store.CreateProjectParams{Name: "orphan", CreatedBy: uuid.New()})
		require.ErrorIs(t, err, errs.ErrNotFound)
		_, err = s.GetProject(ctx, uuid.New())
		require.ErrorIs(t, err, errs.ErrNotFound)
	})

	t.Run("AddProjectMember and GetMemberRole", func(t *testing.T) {
		m, err := s.AddProjectMember(ctx, store.AddProjectMemberParams{ProjectID: project.ID, UserID: alice.ID, Role: store.ProjectRoleOwner})
		require.NoError(t, err)
		assert.Equal(t, project.ID, m.ProjectID)
		assert.Equal(t, alice.ID, m.UserID)
		assert.Equal(t, store.ProjectRoleOwner, m.Role)

		_, err = s.AddProjectMember(ctx, store.AddProjectMemberParams{ProjectID: project.ID, UserID: bob.ID, Role: store.ProjectRoleDeveloper})
		require.NoError(t, err)

		role, err := s.GetMemberRole(ctx, project.ID, alice.ID)
		require.NoError(t, err)
		assert.Equal(t, store.ProjectRoleOwner, role)
		role, err = s.GetMemberRole(ctx, project.ID, bob.ID)
		require.NoError(t, err)
		assert.Equal(t, store.ProjectRoleDeveloper, role)

		_, err = s.AddProjectMember(ctx, store.AddProjectMemberParams{ProjectID: project.ID, UserID: bob.ID, Role: store.ProjectRoleViewer})
		require.ErrorIs(t, err, errs.ErrConflict)
		_, err = s.AddProjectMember(ctx, store.AddProjectMemberParams{ProjectID: project.ID, UserID: uuid.New(), Role: store.ProjectRoleViewer})
		require.ErrorIs(t, err, errs.ErrNotFound)
		_, err = s.AddProjectMember(ctx, store.AddProjectMemberParams{ProjectID: project.ID, UserID: bob.ID, Role: store.ProjectRole("admin")})
		require.ErrorIs(t, err, errs.ErrInvalidInput)

		_, err = s.GetMemberRole(ctx, project.ID, uuid.New())
		require.ErrorIs(t, err, errs.ErrNotFound)
	})

	t.Run("ListAllowedImages", func(t *testing.T) {
		images, err := s.ListAllowedImages(ctx)
		require.NoError(t, err)
		assert.Empty(t, images)

		insertAllowedImage(ctx, t, pool, "golang:1.27", "Go")
		insertAllowedImage(ctx, t, pool, "alpine:3.20", "Alpine")

		images, err = s.ListAllowedImages(ctx)
		require.NoError(t, err)
		require.Len(t, images, 2)
		assert.Equal(t, "alpine:3.20", images[0].Image)
		assert.Equal(t, "Alpine", images[0].Description)
		assert.Equal(t, "golang:1.27", images[1].Image)
	})

	t.Run("CreateExecution and GetExecution", func(t *testing.T) {
		pipeline = insertPipeline(ctx, t, pool, project.ID, alice.ID, "build")

		e, err := s.CreateExecution(ctx, store.CreateExecutionParams{
			PipelineID: pipeline, TriggeredBy: bob.ID, Image: "alpine:3.20", Script: "echo hi",
		})
		require.NoError(t, err)
		assert.NotEqual(t, uuid.Nil, e.ID)
		assert.Equal(t, store.ExecutionStatusPending, e.Status)
		assert.Equal(t, pipeline, e.PipelineID)
		assert.Equal(t, bob.ID, e.TriggeredBy)
		assert.Equal(t, "alpine:3.20", e.Image)
		assert.Equal(t, "echo hi", e.Script)
		assert.Nil(t, e.StartedAt)
		assert.Nil(t, e.FinishedAt)

		got, err := s.GetExecution(ctx, e.ID)
		require.NoError(t, err)
		assert.Equal(t, e, got)

		_, err = s.CreateExecution(ctx, store.CreateExecutionParams{
			PipelineID: uuid.New(), TriggeredBy: bob.ID, Image: "alpine:3.20", Script: "x",
		})
		require.ErrorIs(t, err, errs.ErrNotFound)
		_, err = s.GetExecution(ctx, uuid.New())
		require.ErrorIs(t, err, errs.ErrNotFound)
	})
}
