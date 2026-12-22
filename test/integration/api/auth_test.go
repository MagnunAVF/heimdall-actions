//go:build integration

// Package api_test checks the API's JWT protection against the Keycloak started by `make up`:
// a real token for a dev user gets 200 on /api/v1/me and anything else gets 401.
package api_test

import (
	"encoding/base64"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gofiber/fiber/v3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/MagnunAVF/heimdall-actions/internal/api"
	"github.com/MagnunAVF/heimdall-actions/internal/api/auth"
	"github.com/MagnunAVF/heimdall-actions/internal/platform/obs"
)

func newApp(t *testing.T) *fiber.App {
	t.Helper()
	log := obs.NewLogger(io.Discard, slog.LevelError)
	v, err := auth.NewVerifier(auth.Config{Issuer: realmURL(), Audience: "heimdall-api", Logger: log})
	require.NoError(t, err)
	return api.New(api.Options{Logger: log, Verifier: v})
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
	app := newApp(t)
	token := accessToken(t, "alice", "alice")

	t.Run("valid token gets its claims", func(t *testing.T) {
		status, body := call(t, app, "/api/v1/me", token)
		require.Equal(t, http.StatusOK, status, body)
		var claims auth.Claims
		require.NoError(t, json.Unmarshal([]byte(body), &claims))
		assert.NotEmpty(t, claims.Subject)
		assert.Equal(t, realmURL(), claims.Issuer)
		assert.Contains(t, claims.Audience, "heimdall-api")
		assert.Equal(t, "alice", claims.PreferredUsername)
		assert.Contains(t, claims.Roles, "admin")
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
