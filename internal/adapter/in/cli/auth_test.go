package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mustafaGlobal/pik-mcp/internal/adapter/out/olx"
	"github.com/mustafaGlobal/pik-mcp/internal/core/domain"
	"github.com/mustafaGlobal/pik-mcp/internal/core/port"
)

func TestCLIAuthCommands(t *testing.T) {
	cfgDir := t.TempDir()
	t.Setenv("OLX_CONFIG_DIR", cfgDir)

	var rejectMe bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/auth/login":
			var req map[string]string
			_ = json.NewDecoder(r.Body).Decode(&req)
			if req["username"] != "mustafa" || req["password"] != "s3cr3t" || req["device_name"] == "" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"token": "cli-tok-123",
				"user":  map[string]any{"id": 42, "username": "mustafa", "type": "private", "email": "m@example.ba", "credit": 15.5},
			})
		case "/me":
			if rejectMe || r.Header.Get("Authorization") != "Bearer cli-tok-123" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			verified := true
			_ = json.NewEncoder(w).Encode(map[string]any{
				"user": map[string]any{
					"id": 42, "username": "mustafa", "type": "private",
					"email": "m@example.ba", "credit": 15.5, "verified": verified,
				},
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()
	t.Setenv("OLX_BASE_URL", srv.URL)

	gw := olx.NewClientWithOptions(port.HTTPOptions{
		BaseURL:     srv.URL,
		NoCache:     true,
		RPS:         100,
		Concurrency: 2,
		MaxRetries:  0,
	})

	// Save and restore package-level terminal hooks.
	origStdin, origStderr, origTerm, origPass := authStdin, authStderr, isTermFn, readPassFn
	defer func() {
		authStdin, authStderr, isTermFn, readPassFn = origStdin, origStderr, origTerm, origPass
	}()

	// 1. Non-TTY login must fail clearly.
	isTermFn = func() bool { return false }
	var out bytes.Buffer
	if code := Run(context.Background(), []string{"olx", "login"}, gw, &out); code == 0 {
		t.Fatal("expected non-zero exit for non-TTY login")
	}

	// 2. Auth status before login -> unauthenticated, exit 0.
	out.Reset()
	if code := Run(context.Background(), []string{"olx", "auth", "status", "--json"}, gw, &out); code != 0 {
		t.Fatalf("auth status before login exited %d: %s", code, out.String())
	}
	var status domain.AuthStatus
	if err := json.Unmarshal(out.Bytes(), &status); err != nil {
		t.Fatalf("decode auth status: %v (%s)", err, out.String())
	}
	if status.Authenticated || status.Source != domain.AuthSourceNone {
		t.Fatalf("expected unauthenticated status, got %+v", status)
	}

	// 3. Interactive login with TTY mocked.
	isTermFn = func() bool { return true }
	authStdin = strings.NewReader("mustafa\n")
	var promptBuf bytes.Buffer
	authStderr = &promptBuf
	readPassFn = func() ([]byte, error) { return []byte("s3cr3t"), nil }

	out.Reset()
	if code := Run(context.Background(), []string{"olx", "login", "--json"}, gw, &out); code != 0 {
		t.Fatalf("olx login exited %d: %s", code, out.String())
	}
	if err := json.Unmarshal(out.Bytes(), &status); err != nil {
		t.Fatalf("decode login JSON: %v (%s)", err, out.String())
	}
	if !status.Authenticated || status.Username != "mustafa" {
		t.Fatalf("unexpected login status: %+v", status)
	}
	info, err := os.Stat(filepath.Join(cfgDir, "auth.json"))
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("auth.json stat err=%v mode=%v", err, info)
	}

	// 4. `pik auth status` verifies live against GET /me.
	out.Reset()
	if code := Run(context.Background(), []string{"olx", "auth", "status"}, gw, &out); code != 0 {
		t.Fatalf("olx auth status exited %d: %s", code, out.String())
	}
	for _, want := range []string{"authenticated", "mustafa", "15.50 KM", "m@example.ba"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("auth status output missing %q:\n%s", want, out.String())
		}
	}

	// 5. Rejected token surfaces error cleanly.
	rejectMe = true
	out.Reset()
	if code := Run(context.Background(), []string{"olx", "auth", "status", "--json"}, gw, &out); code == 0 {
		t.Fatal("expected non-zero exit when GET /me rejects token")
	}
	if err := json.Unmarshal(out.Bytes(), &status); err != nil {
		t.Fatalf("decode rejected status JSON: %v", err)
	}
	if status.Authenticated || status.Error == "" {
		t.Fatalf("expected unauthenticated with error, got %+v", status)
	}

	// 6. `pik logout` removes auth.json and warns about server-side revocation.
	out.Reset()
	if code := Run(context.Background(), []string{"olx", "logout"}, gw, &out); code != 0 {
		t.Fatalf("olx logout exited %d: %s", code, out.String())
	}
	if !strings.Contains(out.String(), "account settings") {
		t.Errorf("expected revocation note in logout output, got %q", out.String())
	}
	if _, err := os.Stat(filepath.Join(cfgDir, "auth.json")); !os.IsNotExist(err) {
		t.Fatalf("expected auth.json deleted after logout, err=%v", err)
	}
}

func TestDefaultToSearchPreservesAuthCommands(t *testing.T) {
	for _, cmd := range []string{"login", "logout", "auth"} {
		got := defaultToSearch([]string{"olx", cmd})
		if len(got) != 2 || got[1] != cmd {
			t.Errorf("defaultToSearch(%q) rewrote command to %v", cmd, got)
		}
	}
}
