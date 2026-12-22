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

func TestLoadConfigOIDCDefaults(t *testing.T) {
	cfg, err := loadConfig(nil, env(nil), io.Discard)

	require.NoError(t, err)
	assert.Equal(t, "http://localhost:8080/realms/heimdall", cfg.OIDCIssuer)
	assert.Equal(t, "heimdall-api", cfg.OIDCAudience)
	assert.Empty(t, cfg.OIDCJWKSURL, "empty means derived from the issuer")
	assert.Equal(t, 30*time.Second, cfg.OIDCClockSkew)
}

func TestLoadConfigOIDCFromEnv(t *testing.T) {
	cfg, err := loadConfig(nil, env(map[string]string{
		"HEIMDALL_OIDC_ISSUER":     "https://sso.example.test/realms/heimdall",
		"HEIMDALL_OIDC_AUDIENCE":   "other-api",
		"HEIMDALL_OIDC_JWKS_URL":   "http://keycloak:8080/realms/heimdall/protocol/openid-connect/certs",
		"HEIMDALL_OIDC_CLOCK_SKEW": "5s",
	}), io.Discard)

	require.NoError(t, err)
	assert.Equal(t, "https://sso.example.test/realms/heimdall", cfg.OIDCIssuer)
	assert.Equal(t, "other-api", cfg.OIDCAudience)
	assert.Equal(t, "http://keycloak:8080/realms/heimdall/protocol/openid-connect/certs", cfg.OIDCJWKSURL)
	assert.Equal(t, 5*time.Second, cfg.OIDCClockSkew)
}

func TestRunRejectsBadOIDCConfig(t *testing.T) {
	tests := []struct {
		name    string
		vars    map[string]string
		wantMsg string
	}{
		{"bad clock skew", map[string]string{"HEIMDALL_OIDC_CLOCK_SKEW": "soon"}, "HEIMDALL_OIDC_CLOCK_SKEW"},
		{"negative clock skew", map[string]string{"HEIMDALL_OIDC_CLOCK_SKEW": "-1s"}, "HEIMDALL_OIDC_CLOCK_SKEW"},
		{"relative issuer", map[string]string{"HEIMDALL_OIDC_ISSUER": "realms/heimdall"}, "HEIMDALL_OIDC_ISSUER"},
		{"bad JWKS URL", map[string]string{"HEIMDALL_OIDC_JWKS_URL": "ftp://keycloak/certs"}, "HEIMDALL_OIDC_JWKS_URL"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
			defer cancel()
			logs := &syncBuffer{}

			err := run(ctx, []string{"-addr", "127.0.0.1:0"}, env(tt.vars), logs)

			require.Error(t, err)
			require.ErrorIs(t, err, errs.ErrInvalidInput)
			assert.Contains(t, err.Error(), tt.wantMsg)
			_, listened := logs.record("listening")
			assert.False(t, listened, "run must fail before serving: %s", logs.String())
		})
	}
}

func TestRunProtectsAPIRoutes(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	logs := &syncBuffer{}
	done := make(chan error, 1)
	// The issuer points nowhere: startup must not wait for Keycloak.
	vars := map[string]string{"HEIMDALL_OIDC_ISSUER": "http://127.0.0.1:1/realms/heimdall"}
	go func() { done <- run(ctx, []string{"-addr", "127.0.0.1:0"}, env(vars), logs) }()

	var addr string
	require.Eventually(t, func() bool {
		rec, ok := logs.record("listening")
		if ok {
			addr, _ = rec["addr"].(string)
		}
		return addr != ""
	}, 2*time.Second, 10*time.Millisecond, "no listening record: %s", logs.String())

	for target, want := range map[string]int{
		"/healthz":    http.StatusOK,
		"/api/v1/me":  http.StatusUnauthorized,
		"/api/v1/any": http.StatusUnauthorized,
	} {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+addr+target, nil)
		require.NoError(t, err)
		resp, err := http.DefaultClient.Do(req)
		require.NoError(t, err)
		_, _ = io.Copy(io.Discard, resp.Body)
		require.NoError(t, resp.Body.Close())
		assert.Equal(t, want, resp.StatusCode, target)
	}

	cancel()
	select {
	case err := <-done:
		require.NoError(t, err)
	case <-time.After(6 * time.Second):
		t.Fatal("run did not return after cancel")
	}
}
