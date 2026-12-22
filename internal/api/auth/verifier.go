// Package auth verifies Keycloak access tokens: RS256 signatures against the realm's JWKS,
// issuer, audience, expiry and not-before. It has no HTTP framework dependency; the Fiber
// middleware lives in internal/api.
package auth

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/lestrrat-go/jwx/v3/jwa"
	"github.com/lestrrat-go/jwx/v3/jws"
	"github.com/lestrrat-go/jwx/v3/jwt"

	"github.com/MagnunAVF/heimdall-actions/internal/platform/errs"
)

// Defaults for zero Config fields.
const (
	DefaultClockSkew          = 30 * time.Second
	DefaultRefreshInterval    = 10 * time.Minute
	DefaultMinRefreshInterval = 15 * time.Second
	defaultHTTPTimeout        = 5 * time.Second

	// maxTokenBytes bounds the raw token; Keycloak access tokens are a few KiB.
	maxTokenBytes = 16 << 10
)

// Rejection reasons. They are the only token-related text in Verify's errors, so errors and
// logs never carry token or claim contents.
const (
	reasonMalformed    = "malformed"
	reasonAlgorithm    = "algorithm"
	reasonUnknownKid   = "unknown kid"
	reasonSignature    = "signature"
	reasonExpired      = "expired"
	reasonNotYetValid  = "not yet valid"
	reasonIssuer       = "issuer"
	reasonAudience     = "audience"
	reasonMissingExp   = "missing exp"
	reasonMissingSub   = "missing sub"
	reasonInvalidClaim = "invalid claims"
)

// Config configures NewVerifier. Issuer and Audience are required; zero values elsewhere take
// the defaults.
type Config struct {
	Issuer             string           // exact `iss` to accept
	Audience           string           // `aud` must contain it
	JWKSURL            string           // default DefaultJWKSURL(Issuer)
	ClockSkew          time.Duration    // leeway for exp/nbf/iat; default DefaultClockSkew
	RefreshInterval    time.Duration    // re-fetch the JWKS on use once older; default 10m
	MinRefreshInterval time.Duration    // at most one JWKS fetch per interval; default 15s
	HTTPClient         *http.Client     // default: 5s timeout
	Now                func() time.Time // default time.Now
	Logger             *slog.Logger     // warnings on failed JWKS fetches; default discards
}

// Claims are the verified claims of an access token.
type Claims struct {
	Subject           string    `json:"sub"`
	Issuer            string    `json:"iss"`
	Audience          []string  `json:"aud"`
	AuthorizedParty   string    `json:"azp,omitempty"`
	ExpiresAt         time.Time `json:"exp"`
	IssuedAt          time.Time `json:"iat"`
	PreferredUsername string    `json:"preferred_username,omitempty"`
	Email             string    `json:"email,omitempty"`
	Name              string    `json:"name,omitempty"`
	Roles             []string  `json:"roles"` // realm_access.roles
}

// Verifier verifies access tokens. It is safe for concurrent use.
type Verifier struct {
	issuer   string
	audience string
	skew     time.Duration
	now      func() time.Time
	keys     *keySource
}

// DefaultJWKSURL is Keycloak's JWKS endpoint for a realm issuer URL.
func DefaultJWKSURL(issuer string) string {
	return strings.TrimSuffix(issuer, "/") + "/protocol/openid-connect/certs"
}

// NewVerifier validates cfg and builds a Verifier. It does no I/O: the JWKS is fetched on
// first use. Errors wrap errs.ErrInvalidInput.
func NewVerifier(cfg Config) (*Verifier, error) {
	if err := validate(&cfg); err != nil {
		return nil, fmt.Errorf("configuring token verifier: %w", err)
	}
	return &Verifier{
		issuer:   cfg.Issuer,
		audience: cfg.Audience,
		skew:     cfg.ClockSkew,
		now:      cfg.Now,
		keys: &keySource{
			url:        cfg.JWKSURL,
			client:     cfg.HTTPClient,
			now:        cfg.Now,
			refresh:    cfg.RefreshInterval,
			minRefresh: cfg.MinRefreshInterval,
			log:        cfg.Logger,
		},
	}, nil
}

// validate checks cfg and fills in defaults.
func validate(cfg *Config) error {
	if cfg.Audience == "" {
		return fmt.Errorf("%w: audience is required", errs.ErrInvalidInput)
	}
	if err := checkURL("issuer", cfg.Issuer); err != nil {
		return err
	}
	if cfg.JWKSURL == "" {
		cfg.JWKSURL = DefaultJWKSURL(cfg.Issuer)
	}
	if err := checkURL("JWKS URL", cfg.JWKSURL); err != nil {
		return err
	}
	if cfg.ClockSkew < 0 || cfg.RefreshInterval < 0 || cfg.MinRefreshInterval < 0 {
		return fmt.Errorf("%w: durations must not be negative", errs.ErrInvalidInput)
	}
	if cfg.ClockSkew == 0 {
		cfg.ClockSkew = DefaultClockSkew
	}
	if cfg.RefreshInterval == 0 {
		cfg.RefreshInterval = DefaultRefreshInterval
	}
	if cfg.MinRefreshInterval == 0 {
		cfg.MinRefreshInterval = DefaultMinRefreshInterval
	}
	if cfg.HTTPClient == nil {
		cfg.HTTPClient = &http.Client{Timeout: defaultHTTPTimeout}
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	if cfg.Logger == nil {
		cfg.Logger = slog.New(slog.DiscardHandler)
	}
	return nil
}

func checkURL(name, raw string) error {
	if raw == "" {
		return fmt.Errorf("%w: %s is required", errs.ErrInvalidInput, name)
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return fmt.Errorf("%w: %s must be an absolute http(s) URL", errs.ErrInvalidInput, name)
	}
	return nil
}

// Verify checks a compact JWS access token and returns its claims. Rejections wrap
// errs.ErrUnauthorized with a fixed reason; errs.ErrUnavailable means no signing keys could be
// fetched, so the token could not be checked at all.
func (v *Verifier) Verify(ctx context.Context, raw string) (Claims, error) {
	if raw == "" || len(raw) > maxTokenBytes || strings.Count(raw, ".") != 2 {
		return Claims{}, unauthorized(reasonMalformed)
	}
	msg, err := jws.Parse([]byte(raw), jws.WithCompact())
	if err != nil || len(msg.Signatures()) != 1 {
		return Claims{}, unauthorized(reasonMalformed)
	}
	hdr := msg.Signatures()[0].ProtectedHeaders()
	if alg, ok := hdr.Algorithm(); !ok || alg != jwa.RS256() {
		return Claims{}, unauthorized(reasonAlgorithm)
	}
	kid, _ := hdr.KeyID()

	key, err := v.keys.key(ctx, kid)
	switch {
	case errors.Is(err, errNoKeys):
		return Claims{}, fmt.Errorf("verifying token: %w: %w", errs.ErrUnavailable, err)
	case err != nil:
		return Claims{}, unauthorized(reasonUnknownKid)
	}
	if _, err := jws.Verify([]byte(raw), jws.WithKey(jwa.RS256(), key), jws.WithCompact()); err != nil {
		return Claims{}, unauthorized(reasonSignature)
	}

	// The signature is verified above; parse the payload without verifying it again.
	tok, err := jwt.Parse([]byte(raw), jwt.WithVerify(false), jwt.WithValidate(false))
	if err != nil {
		return Claims{}, unauthorized(reasonInvalidClaim)
	}
	if err := v.validate(tok); err != nil {
		return Claims{}, err
	}
	return claimsOf(tok), nil
}

func (v *Verifier) validate(tok jwt.Token) error {
	if iss, _ := tok.Issuer(); iss != v.issuer {
		return unauthorized(reasonIssuer)
	}
	if aud, _ := tok.Audience(); !slices.Contains(aud, v.audience) {
		return unauthorized(reasonAudience)
	}
	if _, ok := tok.Expiration(); !ok {
		return unauthorized(reasonMissingExp)
	}
	if sub, _ := tok.Subject(); sub == "" {
		return unauthorized(reasonMissingSub)
	}
	err := jwt.Validate(tok,
		jwt.WithClock(jwt.ClockFunc(v.now)),
		jwt.WithAcceptableSkew(v.skew),
	)
	switch {
	case err == nil:
		return nil
	case errors.Is(err, jwt.TokenExpiredError()):
		return unauthorized(reasonExpired)
	case errors.Is(err, jwt.TokenNotYetValidError()), errors.Is(err, jwt.InvalidIssuedAtError()):
		return unauthorized(reasonNotYetValid)
	default:
		return unauthorized(reasonInvalidClaim)
	}
}

// claimsOf copies the claims the API uses. Optional claims of the wrong type are left empty.
func claimsOf(tok jwt.Token) Claims {
	var c Claims
	c.Subject, _ = tok.Subject()
	c.Issuer, _ = tok.Issuer()
	c.Audience, _ = tok.Audience()
	c.ExpiresAt, _ = tok.Expiration()
	c.IssuedAt, _ = tok.IssuedAt()
	c.AuthorizedParty = stringClaim(tok, "azp")
	c.PreferredUsername = stringClaim(tok, "preferred_username")
	c.Email = stringClaim(tok, "email")
	c.Name = stringClaim(tok, "name")
	c.Roles = []string{}

	var realm map[string]any
	if err := tok.Get("realm_access", &realm); err == nil {
		roles, _ := realm["roles"].([]any)
		for _, r := range roles {
			if s, ok := r.(string); ok {
				c.Roles = append(c.Roles, s)
			}
		}
	}
	return c
}

func stringClaim(tok jwt.Token, name string) string {
	var s string
	if err := tok.Get(name, &s); err != nil {
		return ""
	}
	return s
}

func unauthorized(reason string) error {
	return fmt.Errorf("verifying token: %w: %s", errs.ErrUnauthorized, reason)
}
