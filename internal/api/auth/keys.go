package auth

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/lestrrat-go/jwx/v3/jwa"
	"github.com/lestrrat-go/jwx/v3/jwk"
)

// maxJWKSBytes bounds the JWKS response body.
const maxJWKSBytes = 1 << 20

var (
	errNoKeys     = errors.New("no signing keys")
	errUnknownKid = errors.New("unknown kid")
)

// keySource is a lazy JWKS cache. Keys are fetched on first use and re-fetched on use once
// older than refresh; a lookup for an unknown kid forces a fetch. Fetch attempts, failed or
// not, are at most one per minRefresh, so bad tokens cannot make the API hammer Keycloak. A
// failed refresh keeps the cached keys. There is no background goroutine.
type keySource struct {
	url        string
	client     *http.Client
	now        func() time.Time
	refresh    time.Duration
	minRefresh time.Duration
	log        *slog.Logger

	mu        sync.Mutex
	set       jwk.Set
	fetchedAt time.Time // last successful fetch
	attemptAt time.Time // last fetch attempt
	attempted bool
}

// key returns the RSA public key with id kid. errNoKeys means no key set could be fetched;
// errUnknownKid means the set has no usable key with that id.
func (s *keySource) key(ctx context.Context, kid string) (jwk.Key, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	now := s.now()
	switch {
	case s.set == nil:
		s.tryFetch(ctx, now)
		if s.set == nil {
			return nil, errNoKeys
		}
	case now.Sub(s.fetchedAt) >= s.refresh:
		s.tryFetch(ctx, now)
	}

	if k, ok := s.lookup(kid); ok {
		return k, nil
	}
	if s.tryFetch(ctx, now) {
		if k, ok := s.lookup(kid); ok {
			return k, nil
		}
	}
	return nil, errUnknownKid
}

func (s *keySource) lookup(kid string) (jwk.Key, bool) {
	if kid == "" {
		return nil, false
	}
	k, ok := s.set.LookupKeyID(kid)
	if !ok || k.KeyType() != jwa.RSA() {
		return nil, false
	}
	if use, ok := k.KeyUsage(); ok && use != "" && use != jwk.ForSignature.String() {
		return nil, false
	}
	return k, true
}

// tryFetch fetches the key set unless the last attempt was less than minRefresh ago. It
// reports whether it fetched a new set. Call with s.mu held.
func (s *keySource) tryFetch(ctx context.Context, now time.Time) bool {
	if s.attempted && now.Sub(s.attemptAt) < s.minRefresh {
		return false
	}
	s.attempted, s.attemptAt = true, now
	set, err := s.fetch(ctx)
	if err != nil {
		s.log.WarnContext(ctx, "jwks fetch failed", "url", s.url, "error", err.Error(), "cached_keys", s.set != nil)
		return false
	}
	s.set, s.fetchedAt = set, now
	return true
}

func (s *keySource) fetch(ctx context.Context) (jwk.Set, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.url, nil)
	if err != nil {
		return nil, fmt.Errorf("building JWKS request: %w", err)
	}
	req.Header.Set("Accept", "application/json")
	resp, err := s.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("requesting JWKS: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("requesting JWKS: status %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxJWKSBytes+1))
	if err != nil {
		return nil, fmt.Errorf("reading JWKS: %w", err)
	}
	if len(body) > maxJWKSBytes {
		return nil, fmt.Errorf("reading JWKS: body larger than %d bytes", maxJWKSBytes)
	}
	set, err := jwk.Parse(body)
	if err != nil {
		return nil, fmt.Errorf("parsing JWKS: %w", err)
	}
	return set, nil
}
