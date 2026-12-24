package main

import (
	"context"
	"io"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/MagnunAVF/heimdall-actions/internal/platform/errs"
)

// Nothing listens on port 1, so these stand for services that are down.
const (
	deadDatabaseURL = "postgres://u:s3cret@127.0.0.1:1/db" //nolint:gosec // fake
	deadRedisURL    = "redis://:s3cret@127.0.0.1:1/0"
)

func TestLoadConfigDependencies(t *testing.T) {
	cfg, err := loadConfig(nil, env(nil), io.Discard)
	require.NoError(t, err)
	assert.Equal(t, "postgres://heimdall:heimdall@localhost:5432/heimdall?sslmode=disable", cfg.DatabaseURL)
	assert.Equal(t, "redis://:heimdall@localhost:6379/0", cfg.RedisURL)
	assert.False(t, cfg.Migrate)

	cfg, err = loadConfig([]string{"-migrate"}, env(map[string]string{
		"HEIMDALL_DATABASE_URL": deadDatabaseURL,
		"HEIMDALL_REDIS_URL":    deadRedisURL,
	}), io.Discard)
	require.NoError(t, err)
	assert.Equal(t, deadDatabaseURL, cfg.DatabaseURL)
	assert.Equal(t, deadRedisURL, cfg.RedisURL)
	assert.True(t, cfg.Migrate)
}

func TestRunFailsBeforeListening(t *testing.T) {
	tests := []struct {
		name    string
		args    []string
		vars    map[string]string
		wantMsg string
		wantIs  error
	}{
		{"bad database url", nil, map[string]string{"HEIMDALL_DATABASE_URL": "postgres://u:s3cret@127.0.0.1:nope/db"}, "HEIMDALL_DATABASE_URL", nil},
		{"bad redis url", nil, map[string]string{"HEIMDALL_REDIS_URL": "http://:s3cret@127.0.0.1:1"}, "HEIMDALL_REDIS_URL", errs.ErrInvalidInput},
		{"migrate with the database down", []string{"-migrate"}, map[string]string{"HEIMDALL_DATABASE_URL": deadDatabaseURL}, "migrating", errs.ErrUnavailable},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
			defer cancel()
			logs := &syncBuffer{}
			err := run(ctx, append([]string{"-addr", "127.0.0.1:0"}, tt.args...), env(tt.vars), logs)
			require.ErrorContains(t, err, tt.wantMsg)
			if tt.wantIs != nil {
				require.ErrorIs(t, err, tt.wantIs)
			}
			assert.NotContains(t, err.Error()+logs.String(), "s3cret")
			_, listened := logs.record("listening")
			assert.False(t, listened, logs.String())
		})
	}
}

func TestRunStartsWithDependenciesDown(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	logs := &syncBuffer{}
	done := make(chan error, 1)
	vars := map[string]string{"HEIMDALL_DATABASE_URL": deadDatabaseURL, "HEIMDALL_REDIS_URL": deadRedisURL}
	go func() { done <- run(ctx, []string{"-addr", "127.0.0.1:0"}, env(vars), logs) }()

	var addr string
	require.Eventually(t, func() bool {
		if rec, ok := logs.record("listening"); ok {
			addr, _ = rec["addr"].(string)
		}
		return addr != ""
	}, 2*time.Second, 10*time.Millisecond, "no listening record: %s", logs.String())

	get := func(path string) (int, string) {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+addr+path, nil)
		require.NoError(t, err)
		resp, err := http.DefaultClient.Do(req)
		require.NoError(t, err)
		body, err := io.ReadAll(resp.Body)
		require.NoError(t, err)
		require.NoError(t, resp.Body.Close())
		return resp.StatusCode, string(body)
	}
	status, _ := get("/healthz")
	assert.Equal(t, http.StatusOK, status)
	status, body := get("/readyz")
	assert.Equal(t, http.StatusServiceUnavailable, status)
	assert.JSONEq(t, `{"status":"not ready","checks":{"postgres":"down","redis":"down"}}`, body)
	assert.NotContains(t, logs.String(), "s3cret")

	cancel()
	select {
	case err := <-done:
		require.NoError(t, err)
	case <-time.After(6 * time.Second):
		t.Fatal("run did not return after cancel")
	}
}
