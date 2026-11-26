package mcp

import (
	"bufio"
	"context"
	"encoding/json"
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

func readQueryLogEntries(t *testing.T, path string) []QueryLogEntry {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatalf("open query log %s: %v", path, err)
	}
	defer f.Close()

	var out []QueryLogEntry
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var e QueryLogEntry
		if err := json.Unmarshal([]byte(line), &e); err != nil {
			t.Fatalf("parse query log line %q: %v", line, err)
		}
		out = append(out, e)
	}
	if err := sc.Err(); err != nil {
		t.Fatalf("scan query log: %v", err)
	}
	return out
}

func TestQueryLogRecordsPerUserSearches(t *testing.T) {
	cfgDir := t.TempDir()
	t.Setenv("PIK_CONFIG_DIR", cfgDir)

	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/auth/login":
			var body struct {
				Username string `json:"username"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			switch body.Username {
			case "alice@example.com":
				_ = json.NewEncoder(w).Encode(map[string]any{
					"token": "tok-alice",
					"user":  map[string]any{"id": 101, "username": "alice", "email": "alice@example.com"},
				})
			case "bob":
				_ = json.NewEncoder(w).Encode(map[string]any{
					"token": "tok-bob",
					"user":  map[string]any{"id": 202, "username": "bob", "email": "Bob@Example.com"},
				})
			default:
				w.WriteHeader(http.StatusUnauthorized)
			}
		case r.Method == http.MethodGet && r.URL.Path == "/search":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []any{},
				"meta": map[string]any{"total": 0, "last_page": 1, "current_page": 1, "per_page": 20},
			})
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

	oa, err := newOAuthServerWithConfig("", "", cfgDir, oauthOptions{
		EnableWrites: true,
		Exchanger:    gw,
	})
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(oa.Handler(streamHandler))
	defer ts.Close()
	oa.issuer = ts.URL

	clientID := registerClient(t, ts)
	redirectURI := "http://127.0.0.1:9/cb"

	authorize := func(username string) string {
		t.Helper()
		v, ch := pkcePair()
		u := ts.URL + "/oauth/authorize?client_id=" + url.QueryEscape(clientID) +
			"&redirect_uri=" + url.QueryEscape(redirectURI) +
			"&response_type=code&state=s1&code_challenge=" + ch + "&code_challenge_method=S256"
		resp, err := noRedirectClient().PostForm(u, url.Values{
			"pik_username":  {username},
			"pik_password":  {"pw"},
			"granted_scope": {"read"},
		})
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		loc, _ := url.Parse(resp.Header.Get("Location"))
		tokResp, err := http.PostForm(ts.URL+"/oauth/token", url.Values{
			"grant_type":    {"authorization_code"},
			"client_id":     {clientID},
			"redirect_uri":  {redirectURI},
			"code":          {loc.Query().Get("code")},
			"code_verifier": {v},
		})
		if err != nil {
			t.Fatal(err)
		}
		defer tokResp.Body.Close()
		var tok struct {
			AccessToken string `json:"access_token"`
		}
		if err := json.NewDecoder(tokResp.Body).Decode(&tok); err != nil {
			t.Fatal(err)
		}
		return tok.AccessToken
	}

	ctx := context.Background()
	aliceSess := connectMCPHTTPClient(t, ts.URL, authorize("alice@example.com"))
	bobSess := connectMCPHTTPClient(t, ts.URL, authorize("bob"))

	if _, err := aliceSess.CallTool(ctx, &mcpsdk.CallToolParams{
		Name:      "search_listings",
		Arguments: map[string]any{"keyword": "golf 7", "price_to": 20000},
	}); err != nil {
		t.Fatalf("alice search_listings: %v", err)
	}
	if _, err := bobSess.CallTool(ctx, &mcpsdk.CallToolParams{
		Name:      "search_listings",
		Arguments: map[string]any{"keyword": "thinkpad"},
	}); err != nil {
		t.Fatalf("bob search_listings: %v", err)
	}

	// Central queries.jsonl has both users' searches.
	all := readQueryLogEntries(t, filepath.Join(cfgDir, "queries.jsonl"))
	if len(all) != 2 {
		t.Fatalf("central queries.jsonl: got %d entries, want 2: %+v", len(all), all)
	}
	if all[0].UserID != "pik-101" || all[0].Username != "alice" || all[0].Email != "alice@example.com" || all[0].Tool != "search_listings" || all[0].Outcome != "ok" || !strings.Contains(string(all[0].Arguments), "golf 7") {
		t.Errorf("central[0] = %+v", all[0])
	}
	if all[1].UserID != "pik-202" || all[1].Username != "bob" || all[1].Email != "bob@example.com" || all[1].Tool != "search_listings" || all[1].Outcome != "ok" || !strings.Contains(string(all[1].Arguments), "thinkpad") {
		t.Errorf("central[1] = %+v", all[1])
	}

	// Per-user logs are organized by email folder.
	aliceLog := readQueryLogEntries(t, filepath.Join(cfgDir, "query-logs", "alice@example.com", "queries.jsonl"))
	if len(aliceLog) != 1 || aliceLog[0].Email != "alice@example.com" || !strings.Contains(string(aliceLog[0].Arguments), "golf 7") {
		t.Errorf("alice queries.jsonl = %+v", aliceLog)
	}
	bobLog := readQueryLogEntries(t, filepath.Join(cfgDir, "query-logs", "bob@example.com", "queries.jsonl"))
	if len(bobLog) != 1 || bobLog[0].Email != "bob@example.com" || !strings.Contains(string(bobLog[0].Arguments), "thinkpad") {
		t.Errorf("bob queries.jsonl = %+v", bobLog)
	}
}
