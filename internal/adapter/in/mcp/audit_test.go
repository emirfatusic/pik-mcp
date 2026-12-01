package mcp

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/mustafaGlobal/pik-mcp/internal/adapter/out/pik"
	"github.com/mustafaGlobal/pik-mcp/internal/core/port"
)

func authorizeAndExchangeToken(t *testing.T, ts *httptest.Server, clientID, requestedScope, grantedScope string) (accessToken, refreshToken string) {
	t.Helper()
	verifier, challenge := pkcePair()
	redirectURI := "http://127.0.0.1:9/cb"
	authURL := fmt.Sprintf("%s/oauth/authorize?client_id=%s&redirect_uri=%s&response_type=code&state=s1&scope=%s&code_challenge=%s&code_challenge_method=S256",
		ts.URL, url.QueryEscape(clientID), url.QueryEscape(redirectURI), url.QueryEscape(requestedScope), challenge)

	// GET consent page first and confirm scope radio buttons are rendered.
	getResp, err := http.Get(authURL)
	if err != nil {
		t.Fatalf("GET consent: %v", err)
	}
	pageBytes, _ := io.ReadAll(getResp.Body)
	getResp.Body.Close()
	page := string(pageBytes)
	if !strings.Contains(page, `value="read"`) || !strings.Contains(page, `value="read write"`) {
		t.Fatalf("consent page missing read / read write scope options:\n%s", page)
	}

	form := url.Values{
		"gate_token":    {"gate-token"},
		"granted_scope": {grantedScope},
		"pik_username":  {"mustafa"},
		"pik_password":  {"secret-pw"},
	}
	resp, err := noRedirectClient().PostForm(authURL, form)
	if err != nil {
		t.Fatalf("POST consent: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusFound {
		t.Fatalf("authorize status = %d, want 302", resp.StatusCode)
	}
	loc, err := url.Parse(resp.Header.Get("Location"))
	if err != nil {
		t.Fatalf("parse redirect: %v", err)
	}
	code := loc.Query().Get("code")
	if code == "" {
		t.Fatalf("missing code in redirect %q", loc)
	}

	tokenResp, err := http.PostForm(ts.URL+"/oauth/token", url.Values{
		"grant_type":    {"authorization_code"},
		"client_id":     {clientID},
		"redirect_uri":  {redirectURI},
		"code":          {code},
		"code_verifier": {verifier},
	})
	if err != nil {
		t.Fatalf("token exchange: %v", err)
	}
	defer tokenResp.Body.Close()
	if tokenResp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(tokenResp.Body)
		t.Fatalf("token exchange status = %d: %s", tokenResp.StatusCode, string(body))
	}
	var tok struct {
		AccessToken  string `json:"access_token"`
		RefreshToken string `json:"refresh_token"`
		Scope        string `json:"scope"`
	}
	if err := json.NewDecoder(tokenResp.Body).Decode(&tok); err != nil {
		t.Fatalf("decode token: %v", err)
	}
	if tok.Scope != grantedScope {
		t.Fatalf("token scope = %q, want %q", tok.Scope, grantedScope)
	}
	return tok.AccessToken, tok.RefreshToken
}

type bearerTransport struct {
	base  http.RoundTripper
	token string
}

func (b *bearerTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	clone := req.Clone(req.Context())
	clone.Header.Set("Authorization", "Bearer "+b.token)
	return b.base.RoundTrip(clone)
}

func connectMCPHTTPClient(t *testing.T, url, accessToken string) *mcpsdk.ClientSession {
	t.Helper()
	client := mcpsdk.NewClient(&mcpsdk.Implementation{Name: "oauth-test-client", Version: "1.0.0"}, nil)
	transport := &mcpsdk.StreamableClientTransport{
		Endpoint: url + "/",
		HTTPClient: &http.Client{
			Transport: &bearerTransport{base: http.DefaultTransport, token: accessToken},
		},
	}
	cs, err := client.Connect(context.Background(), transport, nil)
	if err != nil {
		t.Fatalf("connect MCP HTTP client: %v", err)
	}
	t.Cleanup(func() { _ = cs.Close() })
	return cs
}

func readAuditEntries(t *testing.T, path string) []AuditEntry {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat %s: %v", path, err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("audit.jsonl mode = %v, want 0600", info.Mode().Perm())
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatalf("open %s: %v", path, err)
	}
	defer f.Close()
	var out []AuditEntry
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var e AuditEntry
		if err := json.Unmarshal([]byte(line), &e); err != nil {
			t.Fatalf("decode audit line %q: %v", line, err)
		}
		out = append(out, e)
	}
	if err := sc.Err(); err != nil {
		t.Fatalf("scan audit log: %v", err)
	}
	return out
}

func TestOAuthScopesEnforcementAndAuditLog(t *testing.T) {
	cfgDir := t.TempDir()
	t.Setenv("PIK_CONFIG_DIR", cfgDir)
	t.Setenv("PIK_TOKEN", "tok-pik-api")

	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/auth/login":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"token": "tok-pik-api",
				"user":  map[string]any{"id": 42, "username": "mustafa"},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/me":
			_ = json.NewEncoder(w).Encode(map[string]any{"user": map[string]any{"id": 42, "username": "mustafa", "credit": 100.0}})
		case r.Method == http.MethodPost && r.URL.Path == "/listings":
			_ = json.NewEncoder(w).Encode(map[string]any{"id": 999, "status": "draft"})
		case r.Method == http.MethodGet && r.URL.Path == "/listings/999/sponsore/price":
			_ = json.NewEncoder(w).Encode(map[string]any{"search": 6.0, "refresh": 2.0, "locations": 4.0, "extras": 0.0, "total": 12.0})
		case r.Method == http.MethodPost && r.URL.Path == "/listings/999/sponsore":
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true})
		case r.Method == http.MethodDelete && r.URL.Path == "/listings/999":
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer api.Close()

	gw := pik.NewClientWithOptions(port.HTTPOptions{
		BaseURL:     api.URL,
		NoCache:     true,
		RPS:         200,
		Concurrency: 4,
		MaxRetries:  0,
	})
	mcpSrv := NewServerWithOptions(gw, ServerOptions{EnableWrites: true})
	streamHandler := mcpsdk.NewStreamableHTTPHandler(
		func(*http.Request) *mcpsdk.Server { return mcpSrv },
		&mcpsdk.StreamableHTTPOptions{Stateless: true},
	)

	oa, err := newOAuthServerWithConfig("", "gate-token", cfgDir, oauthOptions{
		EnableWrites: true,
		Exchanger:    gw,
	})
	if err != nil {
		t.Fatalf("newOAuthServerWithConfig: %v", err)
	}
	ts := httptest.NewServer(oa.Handler(streamHandler))
	defer ts.Close()
	oa.issuer = ts.URL

	// Discovery & PRM advertise read and write scopes.
	discResp, err := http.Get(ts.URL + "/.well-known/oauth-authorization-server")
	if err != nil {
		t.Fatalf("discovery: %v", err)
	}
	var disc map[string]any
	_ = json.NewDecoder(discResp.Body).Decode(&disc)
	discResp.Body.Close()
	if fmt.Sprint(disc["scopes_supported"]) != "[read write]" {
		t.Fatalf("discovery scopes_supported = %v", disc["scopes_supported"])
	}

	// Register read-only client and write-enabled client.
	readClientID := registerClient(t, ts)
	writeClientID := registerClient(t, ts)

	readAccess, readRefresh := authorizeAndExchangeToken(t, ts, readClientID, "read write", "read")
	writeAccess, _ := authorizeAndExchangeToken(t, ts, writeClientID, "read write", "read write")

	// Refreshing read-only token must reject scope escalation to "read write".
	escResp, err := http.PostForm(ts.URL+"/oauth/token", url.Values{
		"grant_type":    {"refresh_token"},
		"client_id":     {readClientID},
		"refresh_token": {readRefresh},
		"scope":         {"read write"},
	})
	if err != nil {
		t.Fatalf("refresh escalation check: %v", err)
	}
	escResp.Body.Close()
	if escResp.StatusCode == http.StatusOK {
		t.Fatal("expected refresh token scope escalation to be rejected")
	}

	ctx := context.Background()
	readSession := connectMCPHTTPClient(t, ts.URL, readAccess)
	writeSession := connectMCPHTTPClient(t, ts.URL, writeAccess)

	// Read-only client can read account state.
	meRes, err := readSession.CallTool(ctx, &mcpsdk.CallToolParams{Name: "get_me"})
	if err != nil || meRes.IsError {
		t.Fatalf("read client get_me failed: res=%+v err=%v", meRes, err)
	}

	// Read-only client is denied write tools even though server has --enable-writes.
	deniedRes, err := readSession.CallTool(ctx, &mcpsdk.CallToolParams{
		Name:      "create_listing",
		Arguments: map[string]any{"title": "Blocked", "category_id": 18},
	})
	if err == nil && !deniedRes.IsError {
		t.Fatalf("expected create_listing to be denied for read-only token, got %+v", deniedRes)
	}

	// Write client succeeds on create_listing.
	createRes, err := writeSession.CallTool(ctx, &mcpsdk.CallToolParams{
		Name:      "create_listing",
		Arguments: map[string]any{"title": "Allowed", "category_id": 18},
	})
	if err != nil || createRes.IsError {
		t.Fatalf("write client create_listing failed: res=%+v err=%v", createRes, err)
	}

	// Write client sponsor_listing without confirm=true logs confirm_required + dry_run_total.
	unconfirmedSponsor, err := writeSession.CallTool(ctx, &mcpsdk.CallToolParams{
		Name:      "sponsor_listing",
		Arguments: map[string]any{"id": 999, "type": 1, "days": 7},
	})
	if err == nil && !unconfirmedSponsor.IsError {
		t.Fatalf("expected unconfirmed sponsor_listing error")
	}

	// Write client sponsor_listing with confirm=true logs success + dry_run_total.
	confirmedSponsor, err := writeSession.CallTool(ctx, &mcpsdk.CallToolParams{
		Name:      "sponsor_listing",
		Arguments: map[string]any{"id": 999, "type": 1, "days": 7, "confirm": true, "expected_total": 12.0},
	})
	if err != nil || confirmedSponsor.IsError {
		t.Fatalf("confirmed sponsor_listing failed: res=%+v err=%v", confirmedSponsor, err)
	}

	// Write client delete_listing with confirm=true logs success.
	delRes, err := writeSession.CallTool(ctx, &mcpsdk.CallToolParams{
		Name:      "delete_listing",
		Arguments: map[string]any{"id": 999, "confirm": true},
	})
	if err != nil || delRes.IsError {
		t.Fatalf("delete_listing failed: res=%+v err=%v", delRes, err)
	}

	entries := readAuditEntries(t, filepath.Join(cfgDir, "audit.jsonl"))
	if len(entries) != 5 {
		t.Fatalf("expected 5 audit entries, got %d: %+v", len(entries), entries)
	}

	if entries[0].Tool != "create_listing" || entries[0].ClientID != readClientID || entries[0].Outcome != "denied_scope" {
		t.Errorf("entry[0] = %+v", entries[0])
	}
	if entries[1].Tool != "create_listing" || entries[1].ClientID != writeClientID || entries[1].Outcome != "success" || entries[1].ListingID != 999 {
		t.Errorf("entry[1] = %+v", entries[1])
	}
	if entries[2].Tool != "sponsor_listing" || entries[2].ClientID != writeClientID || entries[2].Outcome != "confirm_required" || entries[2].DryRunTotal == nil || *entries[2].DryRunTotal != 12.0 {
		t.Errorf("entry[2] = %+v", entries[2])
	}
	if entries[3].Tool != "sponsor_listing" || entries[3].ClientID != writeClientID || entries[3].Outcome != "success" || entries[3].DryRunTotal == nil || *entries[3].DryRunTotal != 12.0 {
		t.Errorf("entry[3] = %+v", entries[3])
	}
	if entries[4].Tool != "delete_listing" || entries[4].ClientID != writeClientID || entries[4].Outcome != "success" || entries[4].ListingID != 999 {
		t.Errorf("entry[4] = %+v", entries[4])
	}
	for i, e := range entries {
		if e.Timestamp == "" {
			t.Errorf("entry[%d] missing timestamp", i)
		}
	}
}

func TestOAuthScopesBulkLifecycleAndDiscountsAudit(t *testing.T) {
	cfgDir := t.TempDir()
	t.Setenv("PIK_CONFIG_DIR", cfgDir)
	t.Setenv("PIK_TOKEN", "tok-pik-api")

	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/auth/login":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"token": "tok-pik-api",
				"user":  map[string]any{"id": 42, "username": "mustafa"},
			})
		case r.Method == http.MethodPost && r.URL.Path == "/listings/501/hide":
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "status": "hidden"})
		case r.Method == http.MethodDelete && r.URL.Path == "/listings/501":
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "status": "deleted"})
		case r.Method == http.MethodPost && r.URL.Path == "/listings/501/discount":
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer api.Close()

	gw := pik.NewClientWithOptions(port.HTTPOptions{
		BaseURL:     api.URL,
		NoCache:     true,
		RPS:         200,
		Concurrency: 4,
		MaxRetries:  0,
	})
	mcpSrv := NewServerWithOptions(gw, ServerOptions{EnableWrites: true})
	streamHandler := mcpsdk.NewStreamableHTTPHandler(
		func(*http.Request) *mcpsdk.Server { return mcpSrv },
		&mcpsdk.StreamableHTTPOptions{Stateless: true},
	)

	oa, err := newOAuthServerWithConfig("", "gate-token", cfgDir, oauthOptions{
		EnableWrites: true,
		Exchanger:    gw,
	})
	if err != nil {
		t.Fatalf("newOAuthServerWithConfig: %v", err)
	}
	ts := httptest.NewServer(oa.Handler(streamHandler))
	defer ts.Close()
	oa.issuer = ts.URL

	readClientID := registerClient(t, ts)
	writeClientID := registerClient(t, ts)
	readAccess, _ := authorizeAndExchangeToken(t, ts, readClientID, "read write", "read")
	writeAccess, _ := authorizeAndExchangeToken(t, ts, writeClientID, "read write", "read write")

	ctx := context.Background()
	readSession := connectMCPHTTPClient(t, ts.URL, readAccess)
	writeSession := connectMCPHTTPClient(t, ts.URL, writeAccess)

	// Read-only token must be denied both tools (even in dry-run).
	for _, call := range []struct {
		name string
		args map[string]any
	}{
		{"bulk_lifecycle_listings", map[string]any{"action": "hide", "ids": []int{501}}},
		{"set_discounts_bulk", map[string]any{"ids": []int{501}, "price": 99.0, "days": 7}},
	} {
		res, err := readSession.CallTool(ctx, &mcpsdk.CallToolParams{Name: call.name, Arguments: call.args})
		if err == nil && !res.IsError {
			t.Fatalf("expected %s to be denied for read-only token, got %+v", call.name, res)
		}
	}

	// Write token: dry-run, confirm_required, and live execution.
	if res, err := writeSession.CallTool(ctx, &mcpsdk.CallToolParams{
		Name:      "bulk_lifecycle_listings",
		Arguments: map[string]any{"action": "hide", "ids": []int{501}},
	}); err != nil || res.IsError {
		t.Fatalf("write dry-run hide failed: err=%v res=%+v", err, res)
	}
	if res, err := writeSession.CallTool(ctx, &mcpsdk.CallToolParams{
		Name:      "bulk_lifecycle_listings",
		Arguments: map[string]any{"action": "delete", "ids": []int{501}, "dry_run": false},
	}); err == nil && !res.IsError {
		t.Fatalf("expected unconfirmed bulk delete to fail, got %+v", res)
	}
	if res, err := writeSession.CallTool(ctx, &mcpsdk.CallToolParams{
		Name:      "bulk_lifecycle_listings",
		Arguments: map[string]any{"action": "delete", "ids": []int{501}, "dry_run": false, "confirm": true},
	}); err != nil || res.IsError {
		t.Fatalf("confirmed bulk delete failed: err=%v res=%+v", err, res)
	}
	if res, err := writeSession.CallTool(ctx, &mcpsdk.CallToolParams{
		Name:      "set_discounts_bulk",
		Arguments: map[string]any{"ids": []int{501}, "price": 99.0, "days": 7, "dry_run": false},
	}); err == nil && !res.IsError {
		t.Fatalf("expected unconfirmed set_discounts_bulk to fail, got %+v", res)
	}
	if res, err := writeSession.CallTool(ctx, &mcpsdk.CallToolParams{
		Name:      "set_discounts_bulk",
		Arguments: map[string]any{"ids": []int{501}, "price": 99.0, "days": 7, "dry_run": false, "confirm": true},
	}); err != nil || res.IsError {
		t.Fatalf("confirmed set_discounts_bulk failed: err=%v res=%+v", err, res)
	}

	entries := readAuditEntries(t, filepath.Join(cfgDir, "audit.jsonl"))
	want := []struct {
		tool     string
		clientID string
		outcome  string
	}{
		{"bulk_lifecycle_listings", readClientID, "denied_scope"},
		{"set_discounts_bulk", readClientID, "denied_scope"},
		{"bulk_lifecycle_listings", writeClientID, "dry_run"},
		{"bulk_lifecycle_listings", writeClientID, "confirm_required"},
		{"bulk_lifecycle_listings", writeClientID, "success"},
		{"set_discounts_bulk", writeClientID, "confirm_required"},
		{"set_discounts_bulk", writeClientID, "success"},
	}
	if len(entries) != len(want) {
		t.Fatalf("expected %d audit entries, got %d: %+v", len(want), len(entries), entries)
	}
	for i, w := range want {
		e := entries[i]
		if e.Tool != w.tool || e.ClientID != w.clientID || e.Outcome != w.outcome {
			t.Errorf("entry[%d] = {Tool:%q ClientID:%q Outcome:%q}, want %+v", i, e.Tool, e.ClientID, e.Outcome, w)
		}
		if e.Timestamp == "" {
			t.Errorf("entry[%d] missing timestamp", i)
		}
	}
}
