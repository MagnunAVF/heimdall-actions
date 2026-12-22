package auth_test

import (
	"context"
	"encoding/base64"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/MagnunAVF/heimdall-actions/internal/api/auth"
	"github.com/MagnunAVF/heimdall-actions/internal/api/auth/authtest"
	"github.com/MagnunAVF/heimdall-actions/internal/platform/errs"
)

// clock is a settable time source shared by the verifier and the test.
type clock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *clock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *clock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

type fixture struct {
	key   authtest.Key
	jwks  *authtest.JWKS
	clock *clock
	v     *auth.Verifier
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	key := authtest.NewKey(t, "k1")
	jwks := authtest.NewJWKS(t, key)
	clk := &clock{now: time.Unix(1_800_000_000, 0)}
	v, err := auth.NewVerifier(auth.Config{
		Issuer:   authtest.Issuer,
		Audience: authtest.Audience,
		JWKSURL:  jwks.URL(),
		Now:      clk.Now,
	})
	require.NoError(t, err)
	return &fixture{key: key, jwks: jwks, clock: clk, v: v}
}

func (f *fixture) claims() map[string]any { return authtest.Claims(f.clock.Now().Unix()) }

func (f *fixture) verify(t *testing.T, raw string) (auth.Claims, error) {
	t.Helper()
	return f.v.Verify(context.Background(), raw)
}

func requireUnauthorized(t *testing.T, err error, reason string) {
	t.Helper()
	require.Error(t, err)
	require.ErrorIs(t, err, errs.ErrUnauthorized)
	assert.Contains(t, err.Error(), reason)
}

func b64(s string) string { return base64.RawURLEncoding.EncodeToString([]byte(s)) }

func TestVerifyValidToken(t *testing.T) {
	f := newFixture(t)

	got, err := f.verify(t, authtest.Sign(t, f.key, f.claims()))

	require.NoError(t, err)
	now := f.clock.Now()
	assert.Equal(t, authtest.Subject, got.Subject)
	assert.Equal(t, authtest.Issuer, got.Issuer)
	assert.ElementsMatch(t, []string{authtest.Audience, "account"}, got.Audience)
	assert.Equal(t, "heimdall-web", got.AuthorizedParty)
	assert.Equal(t, "alice", got.PreferredUsername)
	assert.Equal(t, "alice-secret-mail@example.test", got.Email)
	assert.Equal(t, "Alice Secretname", got.Name)
	assert.ElementsMatch(t, []string{"admin", "developer"}, got.Roles)
	assert.True(t, got.IssuedAt.Equal(now), "iat: %v", got.IssuedAt)
	assert.True(t, got.ExpiresAt.Equal(now.Add(300*time.Second)), "exp: %v", got.ExpiresAt)
}

func TestVerifyClaims(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(c map[string]any, now int64)
		reason string // empty: the token is valid
	}{
		{"aud as a single string", func(c map[string]any, _ int64) { c["aud"] = authtest.Audience }, ""},
		{"no roles claim", func(c map[string]any, _ int64) { delete(c, "realm_access") }, ""},
		{"expired beyond skew", func(c map[string]any, now int64) { c["exp"] = now - 60 }, "expired"},
		{"expired within skew", func(c map[string]any, now int64) { c["exp"] = now - 10 }, ""},
		{"nbf beyond skew", func(c map[string]any, now int64) { c["nbf"] = now + 60 }, "not yet valid"},
		{"nbf within skew", func(c map[string]any, now int64) { c["nbf"] = now + 10 }, ""},
		{"wrong issuer", func(c map[string]any, _ int64) { c["iss"] = "http://evil.test/realms/heimdall" }, "issuer"},
		{"missing issuer", func(c map[string]any, _ int64) { delete(c, "iss") }, "issuer"},
		{"wrong audience", func(c map[string]any, _ int64) { c["aud"] = []string{"account", "other"} }, "audience"},
		{"missing audience", func(c map[string]any, _ int64) { delete(c, "aud") }, "audience"},
		{"missing exp", func(c map[string]any, _ int64) { delete(c, "exp") }, "missing exp"},
		{"missing sub", func(c map[string]any, _ int64) { delete(c, "sub") }, "missing sub"},
		{"empty sub", func(c map[string]any, _ int64) { c["sub"] = "" }, "missing sub"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newFixture(t)
			c := f.claims()
			tt.mutate(c, f.clock.Now().Unix())

			got, err := f.verify(t, authtest.Sign(t, f.key, c))

			if tt.reason == "" {
				require.NoError(t, err)
				assert.Equal(t, authtest.Subject, got.Subject)
				return
			}
			requireUnauthorized(t, err, tt.reason)
			assert.Empty(t, got.Subject)
		})
	}
}

func TestVerifyRejectsForgedTokens(t *testing.T) {
	f := newFixture(t)
	other := authtest.NewKey(t, "k1") // same kid, different key
	pemKey := f.key.PublicPEM(t)
	c := f.claims()
	valid := authtest.Sign(t, f.key, c)
	parts := strings.Split(valid, ".")
	none := authtest.SignWith(t, map[string]any{"alg": "none", "kid": "k1"}, c, nil, nil)

	tests := []struct {
		name   string
		token  string
		reason string
	}{
		{"bad signature", authtest.Sign(t, other, c), "signature"},
		{"tampered payload", parts[0] + "." + b64(`{"sub":"x"}`) + "." + parts[2], "signature"},
		{"alg none", none, "algorithm"},
		{"alg none without signature segment", strings.TrimSuffix(none, "."), "malformed"},
		{"HS256 with the public key as secret", authtest.SignWith(t, map[string]any{"alg": "HS256", "kid": "k1"}, c, nil, pemKey), "algorithm"},
		{"RS512", authtest.SignWith(t, map[string]any{"alg": "RS512", "kid": "k1"}, c, f.key.Private, nil), "algorithm"},
		{"no alg", b64(`{"kid":"k1"}`) + "." + parts[1] + "." + parts[2], "algorithm"},
		{"empty", "", "malformed"},
		{"one segment", "abc", "malformed"},
		{"two segments", parts[0] + "." + parts[1], "malformed"},
		{"four segments", valid + ".x", "malformed"},
		{"bad base64 header", "!!!." + parts[1] + "." + parts[2], "malformed"},
		{"header not JSON", b64("nope") + "." + parts[1] + "." + parts[2], "malformed"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := f.verify(t, tt.token)
			requireUnauthorized(t, err, tt.reason)
			assert.Empty(t, got.Subject)
		})
	}
}

func TestVerifyUnknownKidRefreshesOnce(t *testing.T) {
	f := newFixture(t)
	_, err := f.verify(t, authtest.Sign(t, f.key, f.claims()))
	require.NoError(t, err)
	require.Equal(t, 1, f.jwks.Fetches())

	f.clock.Advance(16 * time.Second)
	stranger := authtest.NewKey(t, "unknown")
	_, err = f.verify(t, authtest.Sign(t, stranger, f.claims()))
	requireUnauthorized(t, err, "unknown kid")
	assert.Equal(t, 2, f.jwks.Fetches(), "an unknown kid forces exactly one refresh")

	_, err = f.verify(t, authtest.Sign(t, stranger, f.claims()))
	requireUnauthorized(t, err, "unknown kid")
	assert.Equal(t, 2, f.jwks.Fetches(), "a second unknown kid within MinRefreshInterval does not refetch")

	f.clock.Advance(16 * time.Second)
	_, err = f.verify(t, authtest.Sign(t, stranger, f.claims()))
	requireUnauthorized(t, err, "unknown kid")
	assert.Equal(t, 3, f.jwks.Fetches(), "after MinRefreshInterval an unknown kid may refresh again")
}

func TestVerifyKeyRotation(t *testing.T) {
	f := newFixture(t)
	_, err := f.verify(t, authtest.Sign(t, f.key, f.claims()))
	require.NoError(t, err)

	f.clock.Advance(20 * time.Second) // past MinRefreshInterval since the first fetch
	rotated := authtest.NewKey(t, "k2")
	f.jwks.SetKeys(f.key, rotated)

	got, err := f.verify(t, authtest.Sign(t, rotated, f.claims()))
	require.NoError(t, err)
	assert.Equal(t, authtest.Subject, got.Subject)
	assert.Equal(t, 2, f.jwks.Fetches())
}

func TestVerifyPeriodicRefresh(t *testing.T) {
	f := newFixture(t)
	_, err := f.verify(t, authtest.Sign(t, f.key, f.claims()))
	require.NoError(t, err)

	f.clock.Advance(5 * time.Minute)
	_, err = f.verify(t, authtest.Sign(t, f.key, f.claims()))
	require.NoError(t, err)
	assert.Equal(t, 1, f.jwks.Fetches(), "fresh keys are reused")

	f.clock.Advance(6 * time.Minute) // 11 min since the fetch, past RefreshInterval
	_, err = f.verify(t, authtest.Sign(t, f.key, f.claims()))
	require.NoError(t, err)
	assert.Equal(t, 2, f.jwks.Fetches(), "stale keys are re-fetched on next use")
}

func TestVerifyJWKSUnavailable(t *testing.T) {
	f := newFixture(t)
	f.jwks.SetDown(true)

	_, err := f.verify(t, authtest.Sign(t, f.key, f.claims()))

	require.Error(t, err)
	require.ErrorIs(t, err, errs.ErrUnavailable)
	assert.NotErrorIs(t, err, errs.ErrUnauthorized)
}

func TestVerifyKeepsStaleKeysWhenRefreshFails(t *testing.T) {
	f := newFixture(t)
	_, err := f.verify(t, authtest.Sign(t, f.key, f.claims()))
	require.NoError(t, err)

	f.jwks.SetDown(true)
	f.clock.Advance(11 * time.Minute)

	got, err := f.verify(t, authtest.Sign(t, f.key, f.claims()))
	require.NoError(t, err)
	assert.Equal(t, authtest.Subject, got.Subject)
	assert.Equal(t, 2, f.jwks.Fetches(), "the refresh was attempted")
}

func TestVerifyRecoversAfterJWKSComesBack(t *testing.T) {
	f := newFixture(t)
	f.jwks.SetDown(true)
	_, err := f.verify(t, authtest.Sign(t, f.key, f.claims()))
	require.ErrorIs(t, err, errs.ErrUnavailable)

	f.jwks.SetDown(false)
	f.clock.Advance(16 * time.Second)
	_, err = f.verify(t, authtest.Sign(t, f.key, f.claims()))
	require.NoError(t, err)
}

func TestVerifyConcurrent(t *testing.T) {
	f := newFixture(t)
	token := authtest.Sign(t, f.key, f.claims())

	var wg sync.WaitGroup
	errc := make(chan error, 20)
	for range 20 {
		wg.Go(func() {
			_, err := f.v.Verify(context.Background(), token)
			errc <- err
		})
	}
	wg.Wait()
	close(errc)
	for err := range errc {
		require.NoError(t, err)
	}
	assert.Equal(t, 1, f.jwks.Fetches(), "concurrent first use fetches once")
}

func TestNewVerifierValidatesConfig(t *testing.T) {
	tests := []struct {
		name string
		cfg  auth.Config
	}{
		{"missing issuer", auth.Config{Audience: authtest.Audience}},
		{"missing audience", auth.Config{Issuer: authtest.Issuer}},
		{"relative issuer", auth.Config{Issuer: "realms/heimdall", Audience: authtest.Audience}},
		{"bad JWKS URL", auth.Config{Issuer: authtest.Issuer, Audience: authtest.Audience, JWKSURL: "ftp://x/certs"}},
		{"negative skew", auth.Config{Issuer: authtest.Issuer, Audience: authtest.Audience, ClockSkew: -time.Second}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			v, err := auth.NewVerifier(tt.cfg)
			require.ErrorIs(t, err, errs.ErrInvalidInput)
			assert.Nil(t, v)
		})
	}
}

func TestDefaultJWKSURL(t *testing.T) {
	assert.Equal(t,
		"http://keycloak.test/realms/heimdall/protocol/openid-connect/certs",
		auth.DefaultJWKSURL("http://keycloak.test/realms/heimdall/"),
	)
}
