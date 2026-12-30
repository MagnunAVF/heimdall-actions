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
// failed refresh keeps the cached keys. There is no background goroutine: the caller that finds
// a fetch is due runs it. Others use the cached keys meanwhile, and wait only when their key is
// not cached.
type keySource struct {
	url        string
	client     *http.Client
	now        func() time.Time
	refresh    time.Duration
	minRefresh time.Duration
	log        *slog.Logger

	mu        sync.Mutex // never held during a fetch
	set       jwk.Set
	fetchedAt time.Time // last successful fetch
	attemptAt time.Time // last fetch attempt
	attempted bool
	fetching  chan struct{} // closed when the running fetch ends; nil when none runs
}

// key returns the RSA public key with id kid. errNoKeys means no key set could be fetched, or
// ctx ended while waiting for one; errUnknownKid means the set has no usable key with that id.
func (s *keySource) key(ctx context.Context, kid string) (jwk.Key, error) {
	now := s.now()

	s.mu.Lock()
	k, err := s.lookup(kid)
	fetching := s.fetching
	due := err != nil || now.Sub(s.fetchedAt) >= s.refresh
	allowed := !s.attempted || now.Sub(s.attemptAt) >= s.minRefresh
	start := due && allowed && fetching == nil
	if start {
		s.attempted, s.attemptAt = true, now
		s.fetching = make(chan struct{})
	}
	s.mu.Unlock()

	switch {
	case start:
		s.update(ctx, now)
	case err != nil && fetching != nil:
		select {
		case <-fetching:
		case <-ctx.Done():
			return nil, fmt.Errorf("%w: %w", errNoKeys, ctx.Err())
		}
	default:
		return k, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	return s.lookup(kid)
}

// lookup finds kid in the cached set. Call with s.mu held.
func (s *keySource) lookup(kid string) (jwk.Key, error) {
	if s.set == nil {
		return nil, errNoKeys
	}
	if kid == "" {
		return nil, errUnknownKid
	}
	k, ok := s.set.LookupKeyID(kid)
	if !ok || k.KeyType() != jwa.RSA() {
		return nil, errUnknownKid
	}
	if use, ok := k.KeyUsage(); ok && use != "" && use != jwk.ForSignature.String() {
		return nil, errUnknownKid
	}
	return k, nil
}

// update fetches the key set, keeps the old one on failure, and wakes the waiting callers. The
// caller must have set s.fetching.
func (s *keySource) update(ctx context.Context, now time.Time) {
	var set jwk.Set
	defer func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		if set != nil {
			s.set, s.fetchedAt = set, now
		}
		close(s.fetching)
		s.fetching = nil
	}()

	// Not ctx: other callers wait for this fetch, so it must outlive the one that started it.
	fetchCtx, cancel := context.WithTimeout(context.Background(), defaultHTTPTimeout)
	defer cancel()
	fetched, err := s.fetch(fetchCtx)
	if err != nil {
		s.mu.Lock()
		cached := s.set != nil
		s.mu.Unlock()
		s.log.WarnContext(ctx, "jwks fetch failed", "url", s.url, "error", err.Error(), "cached_keys", cached)
		return
	}
	set = fetched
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
