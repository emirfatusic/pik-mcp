package mcp

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestTokenOK(t *testing.T) {
	req := func(headers map[string]string) *http.Request {
		r := httptest.NewRequest(http.MethodPost, "/", nil)
		for k, v := range headers {
			r.Header.Set(k, v)
		}
		return r
	}

	const want = "secret-token"

	cases := []struct {
		name    string
		headers map[string]string
		ok      bool
	}{
		{"bearer exact", map[string]string{"Authorization": "Bearer secret-token"}, true},
		{"bearer trimmed", map[string]string{"Authorization": "Bearer  secret-token "}, true},
		{"bearer wrong", map[string]string{"Authorization": "Bearer nope"}, false},
		{"bearer empty", map[string]string{"Authorization": "Bearer "}, false},
		{"custom header", map[string]string{"X-MCP-Token": "secret-token"}, true},
		{"custom wrong", map[string]string{"X-MCP-Token": "nope"}, false},
		{"no auth", map[string]string{}, false},
		{"wrong scheme", map[string]string{"Authorization": "Basic secret-token"}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := tokenOK(req(tc.headers), want); got != tc.ok {
				t.Errorf("tokenOK(%v) = %v, want %v", tc.headers, got, tc.ok)
			}
		})
	}
}

func TestRequireToken(t *testing.T) {
	ok := func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) }
	h := requireToken(http.HandlerFunc(ok), "secret-token")

	// Missing token -> 401, body does not pass through.
	r := httptest.NewRequest(http.MethodPost, "/", nil)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("missing token: code = %d, want %d", w.Code, http.StatusUnauthorized)
	}
	if got := w.Header().Get("WWW-Authenticate"); got == "" {
		t.Error("missing token: no WWW-Authenticate challenge")
	}

	// Correct token -> handler runs.
	r = httptest.NewRequest(http.MethodPost, "/", nil)
	r.Header.Set("X-MCP-Token", "secret-token")
	w = httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != http.StatusNoContent {
		t.Fatalf("valid token: code = %d, want %d", w.Code, http.StatusNoContent)
	}
}

func TestLocalTarget(t *testing.T) {
	cases := []struct {
		addr string
		want string
		err  bool
	}{
		{":8080", "http://127.0.0.1:8080", false},
		{"127.0.0.1:9000", "http://127.0.0.1:9000", false},
		{"0.0.0.0:80", "http://127.0.0.1:80", false},
		{"8080", "", true},
		{"", "", true},
	}
	for _, tc := range cases {
		got, err := localTarget(tc.addr)
		if (err != nil) != tc.err {
			t.Errorf("localTarget(%q) err = %v, want err=%v", tc.addr, err, tc.err)
		}
		if err == nil && got != tc.want {
			t.Errorf("localTarget(%q) = %q, want %q", tc.addr, got, tc.want)
		}
	}
}

func TestQuickTunnelURL(t *testing.T) {
	// Sample output from `cloudflared tunnel --url ...` (version dependent).
	sample := `INF Registering tunnel connection connIndex=0
INF Requesting a quick tunnel...
INF Your quick tunnel has been created! Visit it at (it may take some time to be reachable): https://random-words-1234.trycloudflare.com
INF +--------------------------------------------------------------------------------------------+`
	m := quickTunnelURL.FindString(sample)
	if m != "https://random-words-1234.trycloudflare.com" {
		t.Errorf("quickTunnelURL.FindString = %q, want the trycloudflare.com URL", m)
	}
	if quickTunnelURL.FindString("no tunnel here") != "" {
		t.Error("quickTunnelURL matched non-tunnel text")
	}
}

func TestRandomToken(t *testing.T) {
	a, err := randomToken()
	if err != nil {
		t.Fatal(err)
	}
	b, err := randomToken()
	if err != nil {
		t.Fatal(err)
	}
	if len(a) != 48 { // 24 random bytes, hex-encoded
		t.Errorf("token length = %d, want 48", len(a))
	}
	if a == b {
		t.Error("two tokens are identical")
	}
}

func TestIsLoopbackListenAddr(t *testing.T) {
	cases := map[string]bool{
		"127.0.0.1:8080": true,
		"localhost:8080": true,
		"[::1]:8080":     true,
		":8080":          false,
		"0.0.0.0:8080":   false,
		"[::]:8080":      false,
		"192.168.1.5:80": false,
		"example.com:80": false,
		"bad":            false,
	}
	for addr, want := range cases {
		if got := isLoopbackListenAddr(addr); got != want {
			t.Errorf("isLoopbackListenAddr(%q) = %v, want %v", addr, got, want)
		}
	}
}

func TestNormalizePublicURL(t *testing.T) {
	cases := []struct {
		raw  string
		want string
		err  bool
	}{
		{"", "", false},
		{"  ", "", false},
		{"https://pik-mcp.example.com/", "https://pik-mcp.example.com", false},
		{"http://127.0.0.1:8080", "http://127.0.0.1:8080", false},
		{"ftp://example.com", "", true},
		{"pik-mcp.example.com", "", true},
		{"https://", "", true},
	}
	for _, tc := range cases {
		got, err := normalizePublicURL(tc.raw)
		if (err != nil) != tc.err {
			t.Errorf("normalizePublicURL(%q) err = %v, want err=%v", tc.raw, err, tc.err)
		}
		if err == nil && got != tc.want {
			t.Errorf("normalizePublicURL(%q) = %q, want %q", tc.raw, got, tc.want)
		}
	}
}
