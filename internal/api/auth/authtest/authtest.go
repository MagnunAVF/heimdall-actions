// Package authtest provides test helpers for code that verifies Keycloak tokens: an httptest
// JWKS server with local RSA keys and a token minter that writes compact JWS by hand, so tests
// can produce any header, algorithm or signature, valid or not. It is imported only by tests.
package authtest

import (
	"crypto"
	"crypto/hmac"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/sha512"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"math/big"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
)

// Default values for tokens minted by Claims.
const (
	Issuer   = "http://keycloak.test/realms/heimdall"
	Audience = "heimdall-api"
	Subject  = "8d3c5a8e-2b7f-4f5e-9a51-6f0f3b0b2c11"
)

// Key is an RSA signing key with its key id.
type Key struct {
	ID      string
	Private *rsa.PrivateKey
}

// NewKey generates a 2048-bit RSA key.
func NewKey(t testing.TB, id string) Key {
	t.Helper()
	k, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generating RSA key: %v", err)
	}
	return Key{ID: id, Private: k}
}

// PublicPEM is the PKIX PEM encoding of the public key, used in algorithm-confusion attacks.
func (k Key) PublicPEM(t testing.TB) []byte {
	t.Helper()
	der, err := x509.MarshalPKIXPublicKey(&k.Private.PublicKey)
	if err != nil {
		t.Fatalf("marshaling public key: %v", err)
	}
	return pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der})
}

// JWKS is an httptest server that publishes a key set and counts fetches.
type JWKS struct {
	srv     *httptest.Server
	mu      sync.Mutex
	keys    []Key
	fetches atomic.Int64
	down    atomic.Bool
}

// NewJWKS starts a JWKS server publishing keys; it is closed when the test ends.
func NewJWKS(t testing.TB, keys ...Key) *JWKS {
	t.Helper()
	j := &JWKS{keys: keys}
	j.srv = httptest.NewServer(j)
	t.Cleanup(j.srv.Close)
	return j
}

// URL is the JWKS endpoint.
func (j *JWKS) URL() string { return j.srv.URL + "/certs" }

// Fetches is the number of requests served so far, failed ones included.
func (j *JWKS) Fetches() int { return int(j.fetches.Load()) }

// SetKeys replaces the published keys (key rotation).
func (j *JWKS) SetKeys(keys ...Key) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.keys = keys
}

// SetDown makes the server answer 503 (true) or serve the keys again (false).
func (j *JWKS) SetDown(down bool) { j.down.Store(down) }

// ServeHTTP answers like the server, for tests that must not use the network.
func (j *JWKS) ServeHTTP(w http.ResponseWriter, _ *http.Request) {
	j.fetches.Add(1)
	if j.down.Load() {
		http.Error(w, "down", http.StatusServiceUnavailable)
		return
	}
	j.mu.Lock()
	keys := make([]map[string]string, 0, len(j.keys))
	for _, k := range j.keys {
		pub := k.Private.PublicKey
		keys = append(keys, map[string]string{
			"kty": "RSA",
			"kid": k.ID,
			"use": "sig",
			"alg": "RS256",
			"n":   b64(pub.N.Bytes()),
			"e":   b64(big.NewInt(int64(pub.E)).Bytes()),
		})
	}
	j.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"keys": keys})
}

// Claims returns a valid claim set for Issuer, Audience and Subject, issued at now and
// expiring five minutes later, with Keycloak-style profile and role claims.
func Claims(nowUnix int64) map[string]any {
	return map[string]any{
		"iss":                Issuer,
		"aud":                []string{Audience, "account"},
		"sub":                Subject,
		"azp":                "heimdall-web",
		"iat":                nowUnix,
		"nbf":                nowUnix,
		"exp":                nowUnix + 300,
		"preferred_username": "alice",
		"email":              "alice-secret-mail@example.test",
		"name":               "Alice Secretname",
		"realm_access":       map[string]any{"roles": []string{"admin", "developer"}},
	}
}

// Sign returns a compact RS256 JWS of claims signed by k, with kid k.ID.
func Sign(t testing.TB, k Key, claims map[string]any) string {
	t.Helper()
	return SignWith(t, map[string]any{"alg": "RS256", "typ": "JWT", "kid": k.ID}, claims, k.Private, nil)
}

// SignWith builds a compact JWS with the given header. The signature follows header["alg"]:
// RS256/RS512 use rsaKey, HS256 uses hmacKey, "none" leaves the signature empty.
func SignWith(t testing.TB, header, claims map[string]any, rsaKey *rsa.PrivateKey, hmacKey []byte) string {
	t.Helper()
	input := b64(mustJSON(t, header)) + "." + b64(mustJSON(t, claims))
	var sig []byte
	switch header["alg"] {
	case "RS256":
		sig = rsaSign(t, rsaKey, crypto.SHA256, input)
	case "RS512":
		sig = rsaSign(t, rsaKey, crypto.SHA512, input)
	case "HS256":
		m := hmac.New(sha256.New, hmacKey)
		m.Write([]byte(input))
		sig = m.Sum(nil)
	case "none":
	default:
		t.Fatalf("authtest: unsupported alg %v", header["alg"])
	}
	return input + "." + b64(sig)
}

func rsaSign(t testing.TB, k *rsa.PrivateKey, h crypto.Hash, input string) []byte {
	t.Helper()
	var digest []byte
	switch h {
	case crypto.SHA256:
		d := sha256.Sum256([]byte(input))
		digest = d[:]
	case crypto.SHA512:
		d := sha512.Sum512([]byte(input))
		digest = d[:]
	default:
		t.Fatalf("authtest: unsupported hash %v", h)
	}
	sig, err := rsa.SignPKCS1v15(rand.Reader, k, h, digest)
	if err != nil {
		t.Fatalf("signing: %v", err)
	}
	return sig
}

func mustJSON(t testing.TB, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshaling: %v", err)
	}
	return b
}

func b64(b []byte) string { return base64.RawURLEncoding.EncodeToString(b) }
