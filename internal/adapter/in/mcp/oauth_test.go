package mcp

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

// okHandler is the stand-in for the streamable MCP handler behind OAuth.
func okHandler(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) }

// pkcePair returns a code_verifier and its S256 challenge.
func pkcePair() (verifier, challenge string) {
	verifier = strings.Repeat("a", 43) + "b" // 44 chars, valid 43-128
	sum := sha256.Sum256([]byte(verifier))
	challenge = base64.RawURLEncoding.EncodeToString(sum[:])
	return verifier, challenge
}

func newOAuthTestServer(t *testing.T) (*httptest.Server, *oauthServer) {
	t.Helper()
	oa, err := newOAuthServer("", "gate-token", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(oa.Handler(http.HandlerFunc(okHandler)))
	t.Cleanup(ts.Close)
	// Issuer must match the live server URL (it was empty at construction).
	oa.issuer = ts.URL
	return ts, oa
}

// noRedirectClient returns an HTTP client that surfaces redirects instead of
// following them, so tests can inspect the Location header.
func noRedirectClient() *http.Client {
	return &http.Client{
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

func registerClient(t *testing.T, ts *httptest.Server) string {
	t.Helper()
	body := strings.NewReader(`{"client_name":"chatgpt","redirect_uris":["http://127.0.0.1:9/cb"]}`)
	req, err := http.NewRequest(http.MethodPost, ts.URL+"/oauth/register", body)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("register: status %d", resp.StatusCode)
	}
	var out struct {
		ClientID string `json:"client_id"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatal(err)
	}
	if out.ClientID == "" {
		t.Fatal("register: empty client_id")
	}
	return out.ClientID
}

func TestOAuthFullFlow(t *testing.T) {
	ts, _ := newOAuthTestServer(t)
	clientID := registerClient(t, ts)
	verifier, challenge := pkcePair()
	redirectURI := "http://127.0.0.1:9/cb"

	// 1. MCP endpoint without a token: 401 + resource_metadata challenge.
	resp, err := http.Post(ts.URL+"/", "application/json", strings.NewReader("{}"))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("no token: status %d, want 401", resp.StatusCode)
	}
	if wa := resp.Header.Get("WWW-Authenticate"); !strings.Contains(wa, "resource_metadata=") {
		t.Fatalf("no token: WWW-Authenticate %q lacks resource_metadata", wa)
	}

	// 2. Authorize: wrong gate token re-renders the consent page.
	authURL := fmt.Sprintf("%s/oauth/authorize?client_id=%s&redirect_uri=%s&response_type=code&state=s1&code_challenge=%s&code_challenge_method=S256",
		ts.URL, url.QueryEscape(clientID), url.QueryEscape(redirectURI), challenge)
	form := url.Values{"gate_token": {"wrong"}}
	resp, err = noRedirectClient().PostForm(authURL, form)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("wrong gate token: status %d, want 200 consent page", resp.StatusCode)
	}

	// 3. Authorize with the correct gate token: redirect with code + state.
	form = url.Values{"gate_token": {"gate-token"}}
	resp, err = noRedirectClient().PostForm(authURL, form)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusFound {
		t.Fatalf("authorize: status %d, want 302", resp.StatusCode)
	}
	loc, err := url.Parse(resp.Header.Get("Location"))
	if err != nil {
		t.Fatal(err)
	}
	if loc.Host != "127.0.0.1:9" || loc.Path != "/cb" {
		t.Fatalf("authorize: redirect %q", loc)
	}
	if loc.Query().Get("state") != "s1" || loc.Query().Get("code") == "" {
		t.Fatalf("authorize: missing state/code in %q", loc)
	}
	code := loc.Query().Get("code")

	// 4. Exchange the code (PKCE S256) for an access token.
	tokenForm := url.Values{
		"grant_type":    {"authorization_code"},
		"client_id":     {clientID},
		"redirect_uri":  {redirectURI},
		"code":          {code},
		"code_verifier": {verifier},
	}
	resp, err = http.PostForm(ts.URL+"/oauth/token", tokenForm)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("token: status %d, want 200", resp.StatusCode)
	}
	var tok struct {
		AccessToken string `json:"access_token"`
		TokenType   string `json:"token_type"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&tok); err != nil {
		t.Fatal(err)
	}
	if tok.AccessToken == "" || tok.TokenType != "Bearer" {
		t.Fatalf("token: %+v", tok)
	}

	// 5. MCP endpoint with the token: reaches the handler.
	req, _ := http.NewRequest(http.MethodPost, ts.URL+"/", strings.NewReader("{}"))
	req.Header.Set("Authorization", "Bearer "+tok.AccessToken)
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("authorized request: status %d, want 204", resp.StatusCode)
	}

	// 6. Wrong token still rejected.
	req, _ = http.NewRequest(http.MethodPost, ts.URL+"/", strings.NewReader("{}"))
	req.Header.Set("Authorization", "Bearer garbage")
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("garbage token: status %d, want 401", resp.StatusCode)
	}
}

func TestOAuthDiscovery(t *testing.T) {
	ts, _ := newOAuthTestServer(t)

	resp, err := http.Get(ts.URL + "/.well-known/oauth-authorization-server")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("discovery: status %d", resp.StatusCode)
	}
	var meta map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&meta); err != nil {
		t.Fatal(err)
	}
	if meta["issuer"] != ts.URL {
		t.Fatalf("discovery issuer = %v, want %s", meta["issuer"], ts.URL)
	}
	if meta["authorization_endpoint"] != ts.URL+"/oauth/authorize" {
		t.Fatalf("discovery: %v", meta["authorization_endpoint"])
	}
	if meta["registration_endpoint"] != ts.URL+"/oauth/register" {
		t.Fatalf("discovery: %v", meta["registration_endpoint"])
	}

	// Protected resource metadata.
	resp, err = http.Get(ts.URL + "/oauth/resource_metadata")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("prm: status %d", resp.StatusCode)
	}
	var prm map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&prm); err != nil {
		t.Fatal(err)
	}
	if prm["resource"] != ts.URL+"/" {
		t.Fatalf("prm resource = %v", prm["resource"])
	}
}

func TestOAuthRejectsConfidentialClients(t *testing.T) {
	ts, _ := newOAuthTestServer(t)
	body := strings.NewReader(`{"client_name":"x","redirect_uris":["http://127.0.0.1:9/cb"],"token_endpoint_auth_method":"client_secret_basic"}`)
	req, _ := http.NewRequest(http.MethodPost, ts.URL+"/oauth/register", body)
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("confidential client: status %d, want 400", resp.StatusCode)
	}
}

func TestOAuthVerifierRejectsGarbage(t *testing.T) {
	_, oa := newOAuthTestServer(t)
	r := httptest.NewRequest(http.MethodPost, "/", nil)
	if _, err := oa.verifier(r.Context(), "not-a-token", r); err == nil {
		t.Fatal("verifier accepted a garbage token")
	}
}

func TestOAuthClientStorePersistence(t *testing.T) {
	dir := t.TempDir()
	s, err := newFileClientStore(dir + "/clients.json")
	if err != nil {
		t.Fatal(err)
	}
	c, err := s.Create("app", []string{"http://127.0.0.1:9/cb"})
	if err != nil {
		t.Fatal(err)
	}
	// Reload from disk.
	s2, err := newFileClientStore(dir + "/clients.json")
	if err != nil {
		t.Fatal(err)
	}
	got, err := s2.GetByID(t.Context(), c.ID)
	if err != nil {
		t.Fatalf("reloaded client missing: %v", err)
	}
	if got.GetID() != c.ID || got.GetDomain() != "http://127.0.0.1:9/cb" {
		t.Fatalf("reloaded client mismatch: %+v", got)
	}
	if !got.IsPublic() {
		t.Fatal("reloaded client not public")
	}
}

func TestOAuthAuthorizeRequiresExactRegisteredRedirectURI(t *testing.T) {
	ts, _ := newOAuthTestServer(t)
	clientID := registerClient(t, ts) // registered: http://127.0.0.1:9/cb
	_, challenge := pkcePair()

	for _, redirect := range []string{
		"http://127.0.0.1:9/evil",       // same host, different path
		"http://evil127.0.0.1:9/cb",     // host suffix match
		"https://attacker.example/cb#x", // unrelated host
	} {
		form := url.Values{
			"client_id":             {clientID},
			"redirect_uri":          {redirect},
			"response_type":         {"code"},
			"state":                 {"s"},
			"code_challenge":        {challenge},
			"code_challenge_method": {"S256"},
			"gate_token":            {"gate-token"},
		}
		resp, err := noRedirectClient().PostForm(ts.URL+"/oauth/authorize", form)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusBadRequest {
			t.Errorf("redirect_uri %q: status %d, want 400 (Location %q)", redirect, resp.StatusCode, resp.Header.Get("Location"))
		}
	}
}

func TestOAuthRegisterValidatesRedirectURIs(t *testing.T) {
	ts, _ := newOAuthTestServer(t)
	for _, body := range []string{
		`{"redirect_uris":["/relative/cb"]}`,
		`{"redirect_uris":["https://example.com/cb#frag"]}`,
	} {
		resp, err := http.Post(ts.URL+"/oauth/register", "application/json", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusBadRequest {
			t.Errorf("register %s: status %d, want 400", body, resp.StatusCode)
		}
	}
}

func TestOAuthClientStoreCapsRegistrations(t *testing.T) {
	s, err := newFileClientStore(t.TempDir() + "/clients.json")
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < maxRegisteredClients; i++ {
		if _, err := s.Create("c", []string{"http://127.0.0.1/cb"}); err != nil {
			t.Fatalf("Create #%d: %v", i, err)
		}
	}
	if _, err := s.Create("c", []string{"http://127.0.0.1/cb"}); err != errTooManyClients {
		t.Fatalf("expected errTooManyClients, got %v", err)
	}
}

func TestOAuthStaticBearerTokenFallback(t *testing.T) {
	ts, oa := newOAuthTestServer(t)
	oa.bearerToken = "cli-bearer-secret"

	// Static Bearer token works via Authorization header.
	req, _ := http.NewRequest(http.MethodPost, ts.URL+"/", strings.NewReader("{}"))
	req.Header.Set("Authorization", "Bearer cli-bearer-secret")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("bearer token: status %d, want 204", resp.StatusCode)
	}

	// Static Bearer token also works via X-MCP-Token header.
	req, _ = http.NewRequest(http.MethodPost, ts.URL+"/", strings.NewReader("{}"))
	req.Header.Set("X-MCP-Token", "cli-bearer-secret")
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("X-MCP-Token: status %d, want 204", resp.StatusCode)
	}

	// Gate token alone is NOT accepted as a bearer token on /.
	req, _ = http.NewRequest(http.MethodPost, ts.URL+"/", strings.NewReader("{}"))
	req.Header.Set("Authorization", "Bearer gate-token")
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("gate token on /: status %d, want 401", resp.StatusCode)
	}
}
