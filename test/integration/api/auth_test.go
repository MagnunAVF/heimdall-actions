//go:build integration

// Package api_test checks the API against the Keycloak and PostgreSQL started by `make up`: a
// real token for a dev user gets that user, stored once, on /api/v1/me and anything else gets 401.
package api_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"

	"github.com/gofiber/fiber/v3"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/MagnunAVF/heimdall-actions/internal/api"
	"github.com/MagnunAVF/heimdall-actions/internal/api/auth"
	"github.com/MagnunAVF/heimdall-actions/internal/platform/obs"
	"github.com/MagnunAVF/heimdall-actions/internal/store"
)

// testDB creates a migrated throwaway database, so the dev database is never touched.
// DATABASE_URL (URL form) overrides the Compose default.
func testDB(t *testing.T) *pgxpool.Pool {
	t.Helper()
	base := os.Getenv("DATABASE_URL")
	if base == "" {
		base = "postgres://heimdall:heimdall@localhost:5432/heimdall?sslmode=disable" //nolint:gosec // dev-only Compose default
	}
	admin, err := store.NewPool(t.Context(), base)
	require.NoError(t, err, "is the stack up? run make up")
	t.Cleanup(admin.Close)
	_, err = admin.Exec(t.Context(), "DROP DATABASE IF EXISTS heimdall_api_test WITH (FORCE)")
	require.NoError(t, err)
	_, err = admin.Exec(t.Context(), "CREATE DATABASE heimdall_api_test")
	require.NoError(t, err)
	t.Cleanup(func() {
		_, _ = admin.Exec(context.Background(), "DROP DATABASE IF EXISTS heimdall_api_test WITH (FORCE)")
	})

	u, err := url.Parse(base)
	require.NoError(t, err)
	u.Path = "/heimdall_api_test"
	require.NoError(t, store.Migrate(t.Context(), u.String()))
	pool, err := store.NewPool(t.Context(), u.String())
	require.NoError(t, err)
	t.Cleanup(pool.Close)
	return pool
}

func newApp(t *testing.T, st store.Store) *fiber.App {
	t.Helper()
	log := obs.NewLogger(io.Discard, slog.LevelError)
	v, err := auth.NewVerifier(auth.Config{Issuer: realmURL(), Audience: "heimdall-api", Logger: log})
	require.NoError(t, err)
	return api.New(api.Options{Logger: log, Verifier: v, Store: st})
}

func call(t *testing.T, app *fiber.App, target, token string) (int, string) {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, target, nil)
	if token != "" {
		req.Header.Set(fiber.HeaderAuthorization, "Bearer "+token)
	}
	resp, err := app.Test(req, fiber.TestConfig{Timeout: 0})
	require.NoError(t, err)
	defer func() { require.NoError(t, resp.Body.Close()) }()
	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	return resp.StatusCode, string(body)
}

// tamper flips one byte of the signature.
func tamper(t *testing.T, token string) string {
	t.Helper()
	parts := strings.Split(token, ".")
	require.Len(t, parts, 3)
	sig, err := base64.RawURLEncoding.DecodeString(parts[2])
	require.NoError(t, err)
	sig[len(sig)/2] ^= 0xff
	return parts[0] + "." + parts[1] + "." + base64.RawURLEncoding.EncodeToString(sig)
}

func TestRealKeycloakToken(t *testing.T) {
	pool := testDB(t)
	app := newApp(t, store.New(pool))
	token := accessToken(t, "alice", "alice")

	t.Run("valid token gets the stored user, created once", func(t *testing.T) {
		type user struct {
			ID       string  `json:"id"`
			Sub      string  `json:"sub"`
			Username string  `json:"username"`
			Email    *string `json:"email"`
		}
		var calls [2]user
		for i := range calls {
			status, body := call(t, app, "/api/v1/me", token)
			require.Equal(t, http.StatusOK, status, body)
			require.NoError(t, json.Unmarshal([]byte(body), &calls[i]))
		}
		assert.NotEmpty(t, calls[0].ID)
		assert.NotEmpty(t, calls[0].Sub)
		assert.Equal(t, "alice", calls[0].Username)
		assert.Equal(t, calls[0], calls[1])

		var rows int
		require.NoError(t, pool.QueryRow(t.Context(), "SELECT count(*) FROM users WHERE sub = $1", calls[0].Sub).Scan(&rows))
		assert.Equal(t, 1, rows)
	})

	t.Run("no token", func(t *testing.T) {
		status, _ := call(t, app, "/api/v1/me", "")
		assert.Equal(t, http.StatusUnauthorized, status)
	})

	t.Run("tampered signature", func(t *testing.T) {
		status, _ := call(t, app, "/api/v1/me", tamper(t, token))
		assert.Equal(t, http.StatusUnauthorized, status)
	})

	t.Run("healthz needs no token", func(t *testing.T) {
		status, _ := call(t, app, "/healthz", "")
		assert.Equal(t, http.StatusOK, status)
	})
}
