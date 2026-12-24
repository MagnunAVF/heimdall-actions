//go:build integration

package main

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/MagnunAVF/heimdall-actions/internal/store"
)

// TestRunMigratesAndIsReady runs the API with -migrate on an empty throwaway database of the
// `make up` PostgreSQL. DATABASE_URL and REDIS_URL override the Compose defaults.
func TestRunMigratesAndIsReady(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	base := os.Getenv("DATABASE_URL")
	if base == "" {
		base = defaultDatabaseURL
	}
	redisURL := os.Getenv("REDIS_URL")
	if redisURL == "" {
		redisURL = defaultRedisURL
	}
	admin, err := store.NewPool(ctx, base)
	require.NoError(t, err, "is the stack up? run make up")
	t.Cleanup(admin.Close)
	_, err = admin.Exec(ctx, "DROP DATABASE IF EXISTS heimdall_run_test WITH (FORCE)")
	require.NoError(t, err)
	_, err = admin.Exec(ctx, "CREATE DATABASE heimdall_run_test")
	require.NoError(t, err)
	t.Cleanup(func() {
		_, _ = admin.Exec(context.Background(), "DROP DATABASE IF EXISTS heimdall_run_test WITH (FORCE)")
	})
	u, err := url.Parse(base)
	require.NoError(t, err)
	u.Path = "/heimdall_run_test"

	runCtx, stop := context.WithCancel(ctx)
	defer stop()
	logs := &syncBuffer{}
	done := make(chan error, 1)
	vars := map[string]string{"HEIMDALL_DATABASE_URL": u.String(), "HEIMDALL_REDIS_URL": redisURL}
	go func() { done <- run(runCtx, []string{"-addr", "127.0.0.1:0", "-migrate"}, env(vars), logs) }()

	var addr string
	require.Eventually(t, func() bool {
		if rec, ok := logs.record("listening"); ok {
			addr, _ = rec["addr"].(string)
		}
		return addr != ""
	}, 15*time.Second, 20*time.Millisecond, "no listening record: %s", logs.String())

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+addr+"/readyz", nil)
	require.NoError(t, err)
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	require.NoError(t, resp.Body.Close())
	assert.Equal(t, http.StatusOK, resp.StatusCode, string(body))

	migrated, err := store.NewPool(ctx, u.String())
	require.NoError(t, err)
	defer migrated.Close()
	var users int
	require.NoError(t, migrated.QueryRow(ctx, "SELECT count(*) FROM users").Scan(&users), "users table exists")
	assert.Zero(t, users)

	stop()
	require.NoError(t, <-done)
}
