package auth_test

import (
	"context"
	"encoding/base64"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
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

// gate is an HTTP transport that can hold key fetches until the test releases them. It asks the
// JWKS directly, without the network, so it works inside a synctest bubble.
type gate struct {
	jwks    *authtest.JWKS
	mu      sync.Mutex
	release chan struct{} // nil: requests pass
	entered chan struct{} // one value per held request
}

func (g *gate) RoundTrip(r *http.Request) (*http.Response, error) {
	g.mu.Lock()
	release := g.release
	g.mu.Unlock()
	if release != nil {
		g.entered <- struct{}{}
		select {
		case <-release:
		case <-r.Context().Done():
			return nil, r.Context().Err()
		}
	}
	rec := httptest.NewRecorder()
	g.jwks.ServeHTTP(rec, r)
	return rec.Result(), nil
}

// hold makes the next fetches wait until the returned function is called.
func (g *gate) hold(t *testing.T) (release func()) {
	t.Helper()
	ch := make(chan struct{})
	g.mu.Lock()
	g.release = ch
	g.mu.Unlock()
	release = sync.OnceFunc(func() {
		g.mu.Lock()
		g.release = nil
		g.mu.Unlock()
		close(ch)
	})
	t.Cleanup(release)
	return release
}

func (g *gate) waitForFetch(t *testing.T) {
	t.Helper()
	select {
	case <-g.entered:
	case <-time.After(2 * time.Second):
		require.Fail(t, "no key fetch started")
	}
}

// gated runs test in a synctest bubble: time is simulated, and synctest.Wait returns when every
// request is waiting.
func gated(t *testing.T, test func(t *testing.T, f *fixture, g *gate)) {
	t.Helper()
	f := newFixture(t) // outside the bubble, because its server uses the network
	synctest.Test(t, func(t *testing.T) {
		g := &gate{jwks: f.jwks, entered: make(chan struct{}, 100)}
		v, err := auth.NewVerifier(auth.Config{
			Issuer:     authtest.Issuer,
			Audience:   authtest.Audience,
			JWKSURL:    f.jwks.URL(),
			HTTPClient: &http.Client{Transport: g}, // no timeout of its own
			Now:        f.clock.Now,
		})
		require.NoError(t, err)
		f.v = v
		test(t, f, g)
	})
}

// start verifies raw in the background; the channel gets the result.
func (f *fixture) start(ctx context.Context, raw string) <-chan error {
	errc := make(chan error, 1)
	go func() {
		_, err := f.v.Verify(ctx, raw)
		errc <- err
	}()
	return errc
}

// result waits for a started verification, for less time than a held fetch may take.
func result(t *testing.T, errc <-chan error, msg string) error {
	t.Helper()
	select {
	case err := <-errc:
		return err
	case <-time.After(2 * time.Second):
		require.Fail(t, "still waiting: "+msg)
		return nil
	}
}

func TestVerifyCachedKeyDoesNotWaitForAFetch(t *testing.T) {
	tests := []struct {
		name    string
		advance time.Duration
		starter func(t *testing.T, f *fixture) string // the token whose request starts the fetch
		want    error                                 // that request's own result
	}{
		{"unknown kid", 16 * time.Second, func(t *testing.T, f *fixture) string {
			return authtest.Sign(t, authtest.NewKey(t, "unknown"), f.claims())
		}, errs.ErrUnauthorized},
		{"periodic refresh", 11 * time.Minute, func(t *testing.T, f *fixture) string {
			return authtest.Sign(t, f.key, f.claims())
		}, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			gated(t, func(t *testing.T, f *fixture, g *gate) {
				_, err := f.verify(t, authtest.Sign(t, f.key, f.claims()))
				require.NoError(t, err)
				f.clock.Advance(tt.advance)
				good, starter := authtest.Sign(t, f.key, f.claims()), tt.starter(t, f)

				release := g.hold(t)
				first := f.start(context.Background(), starter)
				g.waitForFetch(t)

				require.NoError(t, result(t, f.start(context.Background(), good), "a request with a cached key"))

				release()
				require.ErrorIs(t, result(t, first, "the request that started the fetch"), tt.want)
				assert.Equal(t, 2, f.jwks.Fetches())
			})
		})
	}
}

// startAll sends n requests with the same token while fetches are held, and returns once the
// first one is fetching and the others wait for it.
func (f *fixture) startAll(t *testing.T, g *gate, n int, raw string) []<-chan error {
	t.Helper()
	started := []<-chan error{f.start(context.Background(), raw)}
	g.waitForFetch(t)
	for range n - 1 {
		started = append(started, f.start(context.Background(), raw))
	}
	synctest.Wait()
	assert.Empty(t, g.entered, "only one request may fetch")
	return started
}

func TestVerifyNewKeyRequestsShareOneFetch(t *testing.T) {
	gated(t, func(t *testing.T, f *fixture, g *gate) {
		_, err := f.verify(t, authtest.Sign(t, f.key, f.claims()))
		require.NoError(t, err)
		f.clock.Advance(16 * time.Second)
		rotated := authtest.NewKey(t, "k2")
		f.jwks.SetKeys(f.key, rotated)

		release := g.hold(t)
		waiting := f.startAll(t, g, 6, authtest.Sign(t, rotated, f.claims()))
		release()

		for _, errc := range waiting {
			require.NoError(t, result(t, errc, "a request with a new key"))
		}
		assert.Equal(t, 2, f.jwks.Fetches())
	})
}

func TestVerifyCancelledRequestDoesNotAbortTheFetch(t *testing.T) {
	gated(t, func(t *testing.T, f *fixture, g *gate) {
		token := authtest.Sign(t, f.key, f.claims())

		release := g.hold(t)
		ctx, cancel := context.WithCancel(context.Background())
		first := f.start(ctx, token)
		g.waitForFetch(t)
		cancel()
		synctest.Wait() // the cancellation has had its effect
		release()
		require.NoError(t, result(t, first, "the cancelled request"))

		_, err := f.verify(t, token)
		require.NoError(t, err, "the next request must not pay for the cancelled one")
		assert.Equal(t, 1, f.jwks.Fetches())
	})
}

func TestVerifyCancelledWaiterReturns(t *testing.T) {
	for _, cached := range []bool{false, true} {
		t.Run(fmt.Sprintf("other keys cached: %t", cached), func(t *testing.T) {
			gated(t, func(t *testing.T, f *fixture, g *gate) {
				token, want := authtest.Sign(t, f.key, f.claims()), error(nil)
				if cached {
					_, err := f.verify(t, token)
					require.NoError(t, err)
					f.clock.Advance(16 * time.Second)
					token, want = authtest.Sign(t, authtest.NewKey(t, "unknown"), f.claims()), errs.ErrUnauthorized
				}

				release := g.hold(t)
				first := f.start(context.Background(), token)
				g.waitForFetch(t)
				ctx, cancel := context.WithCancel(context.Background())
				waiter := f.start(ctx, token)
				synctest.Wait()
				cancel()

				// Unavailable, not unauthorized: the key was never fully checked.
				err := result(t, waiter, "the cancelled waiter")
				require.ErrorIs(t, err, errs.ErrUnavailable)
				require.ErrorIs(t, err, context.Canceled)

				release()
				require.ErrorIs(t, result(t, first, "the request that started the fetch"), want)
			})
		})
	}
}

func TestVerifyFailedFetchAnswersEveryWaiter(t *testing.T) {
	gated(t, func(t *testing.T, f *fixture, g *gate) {
		f.jwks.SetDown(true)

		release := g.hold(t)
		waiting := f.startAll(t, g, 6, authtest.Sign(t, f.key, f.claims()))
		release()

		for _, errc := range waiting {
			require.ErrorIs(t, result(t, errc, "a request on a cold start"), errs.ErrUnavailable)
		}
		assert.Equal(t, 1, f.jwks.Fetches())
	})
}

func TestVerifyFailedFetchWithCachedKeys(t *testing.T) {
	gated(t, func(t *testing.T, f *fixture, g *gate) {
		good := authtest.Sign(t, f.key, f.claims())
		_, err := f.verify(t, good)
		require.NoError(t, err)
		f.clock.Advance(16 * time.Second)
		f.jwks.SetDown(true)

		release := g.hold(t)
		waiting := f.startAll(t, g, 6, authtest.Sign(t, authtest.NewKey(t, "unknown"), f.claims()))
		release()

		for _, errc := range waiting {
			requireUnauthorized(t, result(t, errc, "a request with an unknown key"), "unknown kid")
		}
		assert.Equal(t, 2, f.jwks.Fetches())
		_, err = f.verify(t, good)
		require.NoError(t, err, "the cached keys are kept")
	})
}

func TestVerifyFetchIsLimited(t *testing.T) {
	gated(t, func(t *testing.T, f *fixture, g *gate) {
		token := authtest.Sign(t, f.key, f.claims())
		release := g.hold(t) // Keycloak never answers
		begin := time.Now()
		waiting := f.startAll(t, g, 6, token)

		time.Sleep(5 * time.Second) // simulated
		synctest.Wait()
		for _, errc := range waiting {
			require.ErrorIs(t, result(t, errc, "a request while Keycloak hangs"), errs.ErrUnavailable)
		}
		assert.Equal(t, 5*time.Second, time.Since(begin))

		release()
		f.clock.Advance(16 * time.Second)
		_, err := f.verify(t, token)
		require.NoError(t, err, "a later request fetches again")
	})
}
