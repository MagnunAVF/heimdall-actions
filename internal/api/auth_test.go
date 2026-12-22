package api_test

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gofiber/fiber/v3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/MagnunAVF/heimdall-actions/internal/api"
	"github.com/MagnunAVF/heimdall-actions/internal/api/auth"
	"github.com/MagnunAVF/heimdall-actions/internal/api/auth/authtest"
	"github.com/MagnunAVF/heimdall-actions/internal/platform/obs"
)

// authFixture is an app wired to a real Verifier behind an httptest JWKS.
type authFixture struct {
	app  *fiber.App
	logs *logBuffer
	key  authtest.Key
	jwks *authtest.JWKS
	now  time.Time
}

func newAuthApp(t *testing.T) *authFixture {
	t.Helper()
	key := authtest.NewKey(t, "k1")
	jwks := authtest.NewJWKS(t, key)
	now := time.Unix(1_800_000_000, 0)
	v, err := auth.NewVerifier(auth.Config{
		Issuer:   authtest.Issuer,
		Audience: authtest.Audience,
		JWKSURL:  jwks.URL(),
		Now:      func() time.Time { return now },
	})
	require.NoError(t, err)
	logs := &logBuffer{}
	app := api.New(api.Options{Logger: obs.NewLogger(logs, slog.LevelDebug), Verifier: v})
	return &authFixture{app: app, logs: logs, key: key, jwks: jwks, now: now}
}

func (f *authFixture) claims() map[string]any { return authtest.Claims(f.now.Unix()) }

func (f *authFixture) token(t *testing.T) string {
	t.Helper()
	return authtest.Sign(t, f.key, f.claims())
}

// doAuth sends a GET with the given Authorization header ("" sends none).
func doAuth(t *testing.T, app *fiber.App, target, authorization string) (result, string) {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, target, nil)
	if authorization != "" {
		req.Header.Set(fiber.HeaderAuthorization, authorization)
	}
	resp, err := app.Test(req)
	require.NoError(t, err)
	defer func() { require.NoError(t, resp.Body.Close()) }()
	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	return result{StatusCode: resp.StatusCode, Header: resp.Header}, string(body)
}

func requireRejected(t *testing.T, resp result, body string) {
	t.Helper()
	require.Equal(t, http.StatusUnauthorized, resp.StatusCode, body)
	assert.JSONEq(t, `{"error":"unauthorized"}`, body)
	assert.True(t, strings.HasPrefix(resp.Header.Get(fiber.HeaderWWWAuthenticate), "Bearer"),
		"WWW-Authenticate: %q", resp.Header.Get(fiber.HeaderWWWAuthenticate))
}

func TestHealthRoutesNeedNoToken(t *testing.T) {
	f := newAuthApp(t)
	for _, target := range []string{"/healthz", "/readyz"} {
		resp, _ := doAuth(t, f.app, target, "")
		assert.Equal(t, http.StatusOK, resp.StatusCode, target)
	}
	assert.Equal(t, 0, f.jwks.Fetches(), "health routes never touch the JWKS")
}

func TestMeReturnsVerifiedClaims(t *testing.T) {
	f := newAuthApp(t)

	resp, body := doAuth(t, f.app, "/api/v1/me", "Bearer "+f.token(t))

	require.Equal(t, http.StatusOK, resp.StatusCode, body)
	assert.Contains(t, resp.Header.Get(fiber.HeaderContentType), fiber.MIMEApplicationJSON)
	var got map[string]any
	require.NoError(t, json.Unmarshal([]byte(body), &got))
	assert.Equal(t, authtest.Subject, got["sub"])
	assert.Equal(t, authtest.Issuer, got["iss"])
	assert.ElementsMatch(t, []any{authtest.Audience, "account"}, got["aud"])
	assert.Equal(t, "heimdall-web", got["azp"])
	assert.Equal(t, "alice", got["preferred_username"])
	assert.Equal(t, "alice-secret-mail@example.test", got["email"])
	assert.ElementsMatch(t, []any{"admin", "developer"}, got["roles"])
	assert.Contains(t, got, "exp")
	assert.Contains(t, got, "iat")
}

func TestBearerSchemeIsCaseInsensitive(t *testing.T) {
	f := newAuthApp(t)
	for _, scheme := range []string{"bearer", "BEARER", "Bearer"} {
		resp, body := doAuth(t, f.app, "/api/v1/me", scheme+" "+f.token(t))
		assert.Equal(t, http.StatusOK, resp.StatusCode, "%s: %s", scheme, body)
	}
}

func TestMissingOrMalformedAuthorization(t *testing.T) {
	f := newAuthApp(t)
	tok := f.token(t)
	tests := []struct {
		name          string
		authorization string
	}{
		{"no header", ""},
		{"basic scheme", "Basic YWxpY2U6YWxpY2U="},
		{"bearer without token", "Bearer"},
		{"bearer with blank token", "Bearer    "},
		{"two tokens", "Bearer " + tok + " " + tok},
		{"token without scheme", tok},
		{"not a JWT", "Bearer abc"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			resp, body := doAuth(t, f.app, "/api/v1/me", tt.authorization)
			requireRejected(t, resp, body)
		})
	}

	t.Run("no header gets a bare challenge", func(t *testing.T) {
		resp, _ := doAuth(t, f.app, "/api/v1/me", "")
		assert.Equal(t, `Bearer realm="heimdall"`, resp.Header.Get(fiber.HeaderWWWAuthenticate))
	})
	t.Run("a bad token gets invalid_token", func(t *testing.T) {
		resp, _ := doAuth(t, f.app, "/api/v1/me", "Bearer abc")
		assert.Equal(t, `Bearer realm="heimdall", error="invalid_token"`, resp.Header.Get(fiber.HeaderWWWAuthenticate))
	})
}

func TestInvalidTokensGet401(t *testing.T) {
	f := newAuthApp(t)
	now := f.now.Unix()
	other := authtest.NewKey(t, "k1")
	stranger := authtest.NewKey(t, "unknown")
	with := func(mutate func(c map[string]any)) map[string]any {
		c := f.claims()
		mutate(c)
		return c
	}
	tests := []struct {
		name  string
		token string
	}{
		{"expired", authtest.Sign(t, f.key, with(func(c map[string]any) { c["exp"] = now - 3600 }))},
		{"wrong issuer", authtest.Sign(t, f.key, with(func(c map[string]any) { c["iss"] = "http://evil.test/realms/heimdall" }))},
		{"wrong audience", authtest.Sign(t, f.key, with(func(c map[string]any) { c["aud"] = "account" }))},
		{"unknown kid", authtest.Sign(t, stranger, f.claims())},
		{"bad signature", authtest.Sign(t, other, f.claims())},
		{"alg none", authtest.SignWith(t, map[string]any{"alg": "none", "kid": "k1"}, f.claims(), nil, nil)},
		{"HS256", authtest.SignWith(t, map[string]any{"alg": "HS256", "kid": "k1"}, f.claims(), nil, f.key.PublicPEM(t))},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			resp, body := doAuth(t, f.app, "/api/v1/me", "Bearer "+tt.token)
			requireRejected(t, resp, body)
		})
	}
}

func TestUnknownAPIRoute(t *testing.T) {
	f := newAuthApp(t)

	resp, body := doAuth(t, f.app, "/api/v1/nope", "")
	requireRejected(t, resp, body)

	resp, body = doAuth(t, f.app, "/api/v1/nope", "Bearer "+f.token(t))
	assert.Equal(t, http.StatusNotFound, resp.StatusCode)
	assert.JSONEq(t, `{"error":"not found"}`, body)
}

func TestJWKSUnreachableGives503(t *testing.T) {
	f := newAuthApp(t)
	f.jwks.SetDown(true)

	resp, body := doAuth(t, f.app, "/api/v1/me", "Bearer "+f.token(t))

	assert.Equal(t, http.StatusServiceUnavailable, resp.StatusCode)
	assert.JSONEq(t, `{"error":"service unavailable"}`, body)
}

func TestNilVerifierFailsClosed(t *testing.T) {
	app, _ := newApp(t) // Options without a Verifier
	f := newAuthApp(t)

	resp, body := doAuth(t, app, "/api/v1/me", "Bearer "+f.token(t))

	requireRejected(t, resp, body)
}

// stubVerifier returns fixed claims; it checks ClaimsFrom on routes added after New.
type stubVerifier struct{ claims auth.Claims }

func (s stubVerifier) Verify(context.Context, string) (auth.Claims, error) { return s.claims, nil }

func TestClaimsFrom(t *testing.T) {
	app := api.New(api.Options{
		Logger:   obs.NewLogger(io.Discard, slog.LevelError),
		Verifier: stubVerifier{claims: auth.Claims{Subject: "sub-1"}},
	})
	app.Get("/open", func(c fiber.Ctx) error {
		_, ok := api.ClaimsFrom(c)
		return c.JSON(fiber.Map{"ok": ok})
	})

	resp, body := doAuth(t, app, "/open", "")
	require.Equal(t, http.StatusOK, resp.StatusCode)
	assert.JSONEq(t, `{"ok":false}`, body, "no claims outside the protected group")

	resp, body = doAuth(t, app, "/api/v1/me", "Bearer x.y.z")
	require.Equal(t, http.StatusOK, resp.StatusCode)
	assert.Contains(t, body, `"sub":"sub-1"`)
}

func TestAuthLogsOnlyTheSubject(t *testing.T) {
	f := newAuthApp(t)
	good := f.token(t)
	expired := authtest.Sign(t, f.key, func() map[string]any {
		c := f.claims()
		c["exp"] = f.now.Unix() - 3600
		return c
	}())

	resp, _ := doAuth(t, f.app, "/api/v1/me", "Bearer "+good)
	require.Equal(t, http.StatusOK, resp.StatusCode)
	resp, _ = doAuth(t, f.app, "/api/v1/me", "Bearer "+expired)
	require.Equal(t, http.StatusUnauthorized, resp.StatusCode)

	out := f.logs.String()
	for _, secret := range []string{good, expired, strings.Split(good, ".")[1], "alice-secret-mail", "Alice Secretname", `"alice"`} {
		assert.NotContains(t, out, secret)
	}

	recs := f.logs.requestRecords(t)
	require.Len(t, recs, 2)
	assert.Equal(t, authtest.Subject, recs[0]["sub"], "successful request logs the subject")
	assert.NotContains(t, recs[1], "sub", "rejected request has no subject")

	var rejected map[string]any
	for _, rec := range f.logs.records(t) {
		if rec["msg"] == "auth rejected" {
			rejected = rec
		}
	}
	require.NotNil(t, rejected, "no auth rejected record: %s", out)
	assert.Contains(t, rejected["reason"], "expired")
	assert.NotEmpty(t, rejected["request_id"])
}
