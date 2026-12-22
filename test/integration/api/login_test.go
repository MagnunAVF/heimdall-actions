//go:build integration

package api_test

// The PKCE login below is copied from test/integration/keycloak (deploy lane) on purpose, so
// the api lane does not edit that package; see docs/plans/ENG-8-keycloak-jwt-middleware.md.

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"html"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

const (
	clientID    = "heimdall-web"
	redirectURI = "http://localhost:5173/callback"
)

var loginAction = regexp.MustCompile(`action="([^"]*/login-actions/authenticate[^"]*)"`)

// realmURL is the heimdall realm on the Keycloak from `make up`; KEYCLOAK_URL overrides the
// default http://localhost:8080.
func realmURL() string {
	base := os.Getenv("KEYCLOAK_URL")
	if base == "" {
		base = "http://localhost:8080"
	}
	return strings.TrimSuffix(base, "/") + "/realms/heimdall"
}

// accessToken logs user in through the authorization code flow with PKCE, as the web app
// does, and returns the access token.
func accessToken(t *testing.T, user, password string) string {
	t.Helper()
	jar, err := cookiejar.New(nil)
	require.NoError(t, err)
	client := &http.Client{
		Jar: jar,
		CheckRedirect: func(req *http.Request, _ []*http.Request) error {
			if strings.HasPrefix(req.URL.String(), redirectURI) {
				return http.ErrUseLastResponse
			}
			return nil
		},
	}

	b := make([]byte, 32)
	_, err = rand.Read(b)
	require.NoError(t, err)
	verifier := base64.RawURLEncoding.EncodeToString(b)
	sum := sha256.Sum256([]byte(verifier))

	resp := send(t, client, http.MethodGet, realmURL()+"/protocol/openid-connect/auth?"+url.Values{
		"client_id":             {clientID},
		"response_type":         {"code"},
		"scope":                 {"openid"},
		"redirect_uri":          {redirectURI},
		"state":                 {"integration-test"},
		"code_challenge":        {base64.RawURLEncoding.EncodeToString(sum[:])},
		"code_challenge_method": {"S256"},
	}.Encode(), nil)
	page, err := io.ReadAll(resp.Body)
	require.NoError(t, resp.Body.Close())
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, resp.StatusCode, "login page: %s", page)
	m := loginAction.FindSubmatch(page)
	require.NotNil(t, m, "no login form in the login page")

	resp = send(t, client, http.MethodPost, html.UnescapeString(string(m[1])), url.Values{
		"username": {user},
		"password": {password},
	})
	require.NoError(t, resp.Body.Close())
	require.Equal(t, http.StatusFound, resp.StatusCode, "login did not redirect to the web app")
	loc, err := url.Parse(resp.Header.Get("Location"))
	require.NoError(t, err)
	code := loc.Query().Get("code")
	require.NotEmpty(t, code, "no code in the redirect")

	resp = send(t, http.DefaultClient, http.MethodPost, realmURL()+"/protocol/openid-connect/token", url.Values{
		"grant_type":    {"authorization_code"},
		"client_id":     {clientID},
		"code":          {code},
		"redirect_uri":  {redirectURI},
		"code_verifier": {verifier},
	})
	defer func() { require.NoError(t, resp.Body.Close()) }()
	var tok struct {
		AccessToken string `json:"access_token"`
		Error       string `json:"error"`
	}
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&tok))
	require.Equal(t, http.StatusOK, resp.StatusCode, "token error: %s", tok.Error)
	require.NotEmpty(t, tok.AccessToken)
	return tok.AccessToken
}

// send issues a request; a non-nil form is posted url-encoded.
func send(t *testing.T, client *http.Client, method, u string, form url.Values) *http.Response {
	t.Helper()
	var body io.Reader
	if form != nil {
		body = strings.NewReader(form.Encode())
	}
	req, err := http.NewRequestWithContext(t.Context(), method, u, body)
	require.NoError(t, err)
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	resp, err := client.Do(req)
	var uerr *url.Error
	if errors.As(err, &uerr) && strings.Contains(uerr.Err.Error(), "connection refused") {
		t.Fatalf("Keycloak not reachable at %s: run `make up` first", realmURL())
	}
	require.NoError(t, err)
	return resp
}
