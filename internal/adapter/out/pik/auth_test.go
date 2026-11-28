package pik

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mustafaGlobal/pik-mcp/internal/core/domain"
	"github.com/mustafaGlobal/pik-mcp/internal/core/port"
	"unicode/utf8"
)

func newTestClient(baseURL string) *Client {
	return NewClientWithOptions(port.HTTPOptions{
		BaseURL:     baseURL,
		NoCache:     true,
		RPS:         200,
		Concurrency: 16,
		MaxRetries:  2,
		Timeout:     500 * time.Millisecond,
	})
}

func TestAuthFilePermissionsAndHandling(t *testing.T) {
	cfgDir := t.TempDir()
	t.Setenv("PIK_CONFIG_DIR", cfgDir)
	path := filepath.Join(cfgDir, "auth.json")

	// Missing file -> not found, no error.
	if _, ok, err := readAuthFile(path); err != nil || ok {
		t.Fatalf("missing file: ok=%v err=%v", ok, err)
	}

	// Pre-create with permissive 0644 to verify overwrite enforces 0600.
	if err := os.WriteFile(path, []byte("old"), 0o644); err != nil {
		t.Fatalf("seed file: %v", err)
	}
	now := time.Now().UTC().Truncate(time.Second)
	if err := writeAuthFile(path, storedAuth{Token: "tok-1", Username: "mustafa", SavedAt: now}); err != nil {
		t.Fatalf("writeAuthFile: %v", err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat auth.json: %v", err)
	}
	if mode := info.Mode().Perm(); mode != 0o600 {
		t.Fatalf("auth.json mode = %o, want 0600", mode)
	}

	got, ok, err := readAuthFile(path)
	if err != nil || !ok || got.Token != "tok-1" || got.Username != "mustafa" {
		t.Fatalf("readAuthFile = %+v, ok=%v, err=%v", got, ok, err)
	}

	// Corrupt JSON must surface an error instead of panicking or silently passing.
	if err := os.WriteFile(path, []byte("{bad json"), 0o600); err != nil {
		t.Fatalf("write corrupt file: %v", err)
	}
	if _, ok, err := readAuthFile(path); err == nil || ok {
		t.Fatalf("expected corrupt JSON error, got ok=%v err=%v", ok, err)
	}
}

func TestCredentialPrecedenceAndPublicReadLaziness(t *testing.T) {
	cfgDir := t.TempDir()
	t.Setenv("PIK_CONFIG_DIR", cfgDir)

	var lastAuthHeader atomic.Value
	var lastClientID atomic.Value
	var lastClientTok atomic.Value
	var loginCalls atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		lastAuthHeader.Store(r.Header.Get("Authorization"))
		lastClientID.Store(r.Header.Get("OLX-CLIENT-ID"))
		lastClientTok.Store(r.Header.Get("OLX-CLIENT-TOKEN"))
		switch r.URL.Path {
		case "/search":
			_ = json.NewEncoder(w).Encode(map[string]any{"data": []any{}, "meta": map[string]any{"total": 0}})
		case "/me":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"user": map[string]any{"id": 7, "username": "alice", "type": "private", "credit": 12.5},
			})
		case "/auth/login":
			loginCalls.Add(1)
			var req loginRequest
			_ = json.NewDecoder(r.Body).Decode(&req)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"token": "env-exchanged-" + req.Username,
				"user":  map[string]any{"id": 7, "username": req.Username},
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	// 1. Legacy headers when nothing else is set.
	// With PIK_AUTH_PUBLIC=0, public search must stay anonymous even with credentials configured.
	t.Setenv("PIK_AUTH_PUBLIC", "0")
	t.Setenv("PIK_CLIENT_ID", "cid")
	t.Setenv("PIK_CLIENT_TOKEN", "ctok")
	c := newTestClient(srv.URL)
	ctx := context.Background()

	if _, err := c.SearchAds(ctx, domain.SearchQuery{Keyword: "golf"}); err != nil {
		t.Fatalf("SearchAds: %v", err)
	}
	if h, _ := lastAuthHeader.Load().(string); h != "" {
		t.Fatalf("public SearchAds leaked Authorization header: %q", h)
	}
	if cid, _ := lastClientID.Load().(string); cid != "" {
		t.Fatalf("public SearchAds leaked OLX-CLIENT-ID header: %q", cid)
	}

	if _, err := c.Me(ctx); err != nil {
		t.Fatalf("Me with legacy headers: %v", err)
	}
	if cid, _ := lastClientID.Load().(string); cid != "cid" {
		t.Fatalf("expected OLX-CLIENT-ID=cid, got %q", cid)
	}

	// 2. PIK_USERNAME + PIK_PASSWORD beats legacy headers and does NOT write auth.json.
	t.Setenv("PIK_USERNAME", "bob")
	t.Setenv("PIK_PASSWORD", "secret")
	if _, err := c.Me(ctx); err != nil {
		t.Fatalf("Me with env credentials: %v", err)
	}
	if h, _ := lastAuthHeader.Load().(string); h != "Bearer env-exchanged-bob" {
		t.Fatalf("expected env-exchanged bearer, got %q", h)
	}
	if _, err := os.Stat(filepath.Join(cfgDir, "auth.json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("env login must NOT write auth.json, stat err=%v", err)
	}

	// 3. auth.json beats PIK_USERNAME/PIK_PASSWORD when no runtime token is held.
	c = newTestClient(srv.URL)
	if err := writeAuthFile(filepath.Join(cfgDir, "auth.json"), storedAuth{
		Token: "file-tok", Username: "fromfile", SavedAt: time.Now().UTC(),
	}); err != nil {
		t.Fatalf("writeAuthFile: %v", err)
	}
	if _, err := c.Me(ctx); err != nil {
		t.Fatalf("Me with auth.json: %v", err)
	}
	if h, _ := lastAuthHeader.Load().(string); h != "Bearer file-tok" {
		t.Fatalf("expected file-tok, got %q", h)
	}

	// 4. PIK_TOKEN beats auth.json.
	t.Setenv("PIK_TOKEN", "env-tok")
	if _, err := c.Me(ctx); err != nil {
		t.Fatalf("Me with PIK_TOKEN: %v", err)
	}
	if h, _ := lastAuthHeader.Load().(string); h != "Bearer env-tok" {
		t.Fatalf("expected env-tok, got %q", h)
	}

	// 5. Runtime Login() sets in-memory token (beats PIK_TOKEN) and writes auth.json.
	st, err := c.Login(ctx, "runtime-user", "pw", "pik-mcp")
	if err != nil || !st.Authenticated {
		t.Fatalf("Login: st=%+v err=%v", st, err)
	}
	if _, err := c.Me(ctx); err != nil {
		t.Fatalf("Me after runtime Login: %v", err)
	}
	if h, _ := lastAuthHeader.Load().(string); h != "Bearer env-exchanged-runtime-user" {
		t.Fatalf("expected runtime login token, got %q", h)
	}
}

func TestLazyAuthFilePickupAndLogout(t *testing.T) {
	cfgDir := t.TempDir()
	t.Setenv("PIK_CONFIG_DIR", cfgDir)

	var seenToken atomic.Value
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/me" {
			tok := r.Header.Get("Authorization")
			seenToken.Store(tok)
			if tok == "" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"user": map[string]any{"id": 1, "username": "u"}})
		}
	}))
	defer srv.Close()

	c := newTestClient(srv.URL)
	ctx := context.Background()

	// Initially unauthenticated.
	if _, err := c.Me(ctx); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("expected ErrUnauthorized before login, got %v", err)
	}

	// Simulate `pik login` in another terminal writing auth.json.
	if err := writeAuthFile(filepath.Join(cfgDir, "auth.json"), storedAuth{
		Token: "external-tok", Username: "u", SavedAt: time.Now().UTC(),
	}); err != nil {
		t.Fatalf("writeAuthFile: %v", err)
	}
	if _, err := c.Me(ctx); err != nil {
		t.Fatalf("expected live client to pick up external auth.json: %v", err)
	}
	if got, _ := seenToken.Load().(string); got != "Bearer external-tok" {
		t.Fatalf("seenToken = %q, want Bearer external-tok", got)
	}

	// Logout clears memory and deletes auth.json without falling back.
	if err := c.Logout(ctx); err != nil {
		t.Fatalf("Logout: %v", err)
	}
	if _, err := os.Stat(filepath.Join(cfgDir, "auth.json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected auth.json removed, err=%v", err)
	}
	if _, err := c.Me(ctx); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("expected ErrUnauthorized after Logout, got %v", err)
	}
}

func TestSingleFlightLoginAnd401RenewalStateMachine(t *testing.T) {
	cfgDir := t.TempDir()
	t.Setenv("PIK_CONFIG_DIR", cfgDir)
	t.Setenv("PIK_USERNAME", "concurrent-user")
	t.Setenv("PIK_PASSWORD", "secret")

	var loginCalls atomic.Int32
	var rejectAll atomic.Bool

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/auth/login":
			n := loginCalls.Add(1)
			time.Sleep(30 * time.Millisecond) // overlap concurrent callers
			_ = json.NewEncoder(w).Encode(map[string]any{
				"token": "fresh-tok-" + string(rune('0'+n)),
				"user":  map[string]any{"id": 2, "username": "concurrent-user"},
			})
		case "/me":
			if rejectAll.Load() || r.Header.Get("Authorization") == "Bearer stale-tok" || r.Header.Get("Authorization") == "" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"user": map[string]any{"id": 2, "username": "concurrent-user"}})
		}
	}))
	defer srv.Close()

	c := newTestClient(srv.URL)
	ctx := context.Background()

	// 8 concurrent Me calls should trigger exactly 1 POST /auth/login.
	var wg sync.WaitGroup
	errs := make(chan error, 8)
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := c.Me(ctx)
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent Me failed: %v", err)
		}
	}
	if got := loginCalls.Load(); got != 1 {
		t.Fatalf("expected 1 single-flight login call, got %d", got)
	}

	// Simulate stale token in memory -> 401 -> renew once -> succeeds.
	c.auth.setMemory("stale-tok", domain.AuthSourceEnvCreds, "u", nil)
	if _, err := c.Me(ctx); err != nil {
		t.Fatalf("expected 401 recovery to succeed, got %v", err)
	}
	if got := loginCalls.Load(); got != 2 {
		t.Fatalf("expected 1 renewal login call (total 2), got %d", got)
	}

	// If renewal ALSO gets 401, cap at 1 renewal per request and preserve rejected token.
	rejectAll.Store(true)
	c.auth.setMemory("stale-tok", domain.AuthSourceEnvCreds, "u", nil)
	if _, err := c.Me(ctx); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("expected ErrUnauthorized when renewed token is also rejected, got %v", err)
	}
	if got := loginCalls.Load(); got != 3 {
		t.Fatalf("expected exactly 1 renewal attempt (total 3), got %d", got)
	}
	tok, _, _, _ := c.auth.snapshot()
	if tok == "" {
		t.Fatal("rejected token must not be cleared on failed re-auth")
	}
}

func Test401ExternalAuthFileRefresh(t *testing.T) {
	cfgDir := t.TempDir()
	t.Setenv("PIK_CONFIG_DIR", cfgDir)

	var meCalls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/me" {
			meCalls.Add(1)
			if r.Header.Get("Authorization") != "Bearer updated-file-tok" {
				// Simulate another terminal updating auth.json while first token is in-flight.
				_ = writeAuthFile(filepath.Join(cfgDir, "auth.json"), storedAuth{
					Token: "updated-file-tok", Username: "u", SavedAt: time.Now().UTC(),
				})
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"user": map[string]any{"id": 9, "username": "u"}})
		}
	}))
	defer srv.Close()

	if err := writeAuthFile(filepath.Join(cfgDir, "auth.json"), storedAuth{
		Token: "old-file-tok", Username: "u", SavedAt: time.Now().UTC(),
	}); err != nil {
		t.Fatalf("seed auth.json: %v", err)
	}

	c := newTestClient(srv.URL)
	p, err := c.Me(context.Background())
	if err != nil {
		t.Fatalf("Me after external auth.json refresh: %v", err)
	}
	if p.Username != "u" || meCalls.Load() != 2 {
		t.Fatalf("profile=%+v meCalls=%d", p, meCalls.Load())
	}
}

func TestMethodSafeRetriesAndTypedErrors(t *testing.T) {
	cfgDir := t.TempDir()
	t.Setenv("PIK_CONFIG_DIR", cfgDir)

	var postCalls atomic.Int32
	var getCalls atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/auth/login":
			postCalls.Add(1)
			w.WriteHeader(http.StatusBadGateway)
			_, _ = w.Write([]byte("<html><body>502 Bad Gateway</body></html>"))
		case "/listings/502":
			getCalls.Add(1)
			w.WriteHeader(http.StatusBadGateway)
			_, _ = w.Write([]byte("<html>502 upstream down</html>"))
		case "/listings/422":
			w.WriteHeader(http.StatusUnprocessableEntity)
			_, _ = w.Write([]byte(`{"message":"The title field is required."}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	c := NewClientWithOptions(port.HTTPOptions{
		BaseURL:     srv.URL,
		NoCache:     true,
		RPS:         200,
		Concurrency: 4,
		MaxRetries:  2,
		Timeout:     500 * time.Millisecond,
	})

	// POST must fail immediately after 1 call on 502 (no retries on 5xx).
	_, err := c.Login(context.Background(), "alice", "pw", "pik-mcp")
	if !errors.Is(err, ErrServerError) {
		t.Fatalf("expected ErrServerError for POST 502, got %v", err)
	}
	if postCalls.Load() != 1 {
		t.Fatalf("POST must not retry on 5xx, got %d calls", postCalls.Load())
	}
	if !strings.Contains(err.Error(), "502 Bad Gateway") {
		t.Fatalf("expected non-JSON HTML error snippet in error, got %q", err.Error())
	}

	// GET retries 502 up to MaxRetries (1 + 2 = 3 calls).
	_, err = c.Listing(context.Background(), 502)
	if !errors.Is(err, ErrServerError) {
		t.Fatalf("expected ErrServerError for GET 502, got %v", err)
	}
	if getCalls.Load() != 3 {
		t.Fatalf("expected 3 GET attempts (1 + 2 retries), got %d", getCalls.Load())
	}

	// 422 maps to ErrValidation with message snippet.
	_, err = c.Listing(context.Background(), 422)
	if !errors.Is(err, ErrValidation) || !strings.Contains(err.Error(), "title field is required") {
		t.Fatalf("expected ErrValidation with message, got %v", err)
	}
}

func TestPOSTTimeoutDoesNotRetry(t *testing.T) {
	cfgDir := t.TempDir()
	t.Setenv("PIK_CONFIG_DIR", cfgDir)

	var postCalls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		postCalls.Add(1)
		time.Sleep(150 * time.Millisecond)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	c := NewClientWithOptions(port.HTTPOptions{
		BaseURL:     srv.URL,
		NoCache:     true,
		RPS:         200,
		Concurrency: 4,
		MaxRetries:  3,
		Timeout:     40 * time.Millisecond,
	})

	_, err := c.Login(context.Background(), "alice", "pw", "pik-mcp")
	if !errors.Is(err, ErrTimeout) {
		t.Fatalf("expected ErrTimeout, got %v", err)
	}
	if postCalls.Load() != 1 {
		t.Fatalf("POST timeout must NOT retry, got %d calls", postCalls.Load())
	}
}

func TestAuthProfilesIsolationAndListing(t *testing.T) {
	cfgDir := t.TempDir()
	t.Setenv("PIK_CONFIG_DIR", cfgDir)
	t.Setenv("PIK_PROFILE", "")

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/auth/login":
			var req map[string]string
			_ = json.NewDecoder(r.Body).Decode(&req)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"token": "tok-" + req["username"],
				"user":  map[string]any{"id": 1, "username": req["username"]},
			})
		case "/me":
			auth := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
			uname := strings.TrimPrefix(auth, "tok-")
			if uname == "" || uname == auth {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"user": map[string]any{"id": 1, "username": uname},
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	c := NewClientWithOptions(port.HTTPOptions{
		BaseURL:     srv.URL,
		NoCache:     true,
		RPS:         200,
		Concurrency: 4,
		MaxRetries:  0,
	})

	// Reject path-traversal or invalid profile names.
	for _, bad := range []string{"../evil", "a/b", ".hidden", "bad name"} {
		if err := c.SetProfile(bad); err == nil {
			t.Fatalf("expected invalid profile %q to be rejected", bad)
		}
	}

	// Default profile saves to auth.json (0600).
	st, err := c.Login(context.Background(), "personal", "pw", "pik-mcp")
	if err != nil {
		t.Fatalf("default login: %v", err)
	}
	if st.ActiveProfile != DefaultProfileName {
		t.Fatalf("expected ActiveProfile=%q, got %q", DefaultProfileName, st.ActiveProfile)
	}
	if info, err := os.Stat(filepath.Join(cfgDir, "auth.json")); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("auth.json stat err=%v mode=%v", err, info)
	}

	// Named profile saves to profiles/shop.json (0600) and isolates memory state.
	if err := c.SetProfile("shop"); err != nil {
		t.Fatalf("SetProfile(shop): %v", err)
	}
	stBefore, err := c.AuthStatus(context.Background(), false)
	if err != nil {
		t.Fatalf("AuthStatus(shop) before login: %v", err)
	}
	if stBefore.Authenticated || stBefore.ActiveProfile != "shop" {
		t.Fatalf("expected unauthenticated shop profile, got %+v", stBefore)
	}
	stShop, err := c.Login(context.Background(), "myshop", "pw", "pik-mcp")
	if err != nil {
		t.Fatalf("shop login: %v", err)
	}
	if stShop.ActiveProfile != "shop" {
		t.Fatalf("expected ActiveProfile=shop, got %q", stShop.ActiveProfile)
	}
	shopPath := filepath.Join(cfgDir, "profiles", "shop.json")
	if info, err := os.Stat(shopPath); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("shop.json stat err=%v mode=%v", err, info)
	}

	// Switching via PIK_PROFILE works when explicit override is cleared.
	if err := c.SetProfile(""); err != nil {
		t.Fatalf("SetProfile(\"\"): %v", err)
	}
	t.Setenv("PIK_PROFILE", "shop")
	me, err := c.Me(context.Background())
	if err != nil || me.Username != "myshop" {
		t.Fatalf("Me with PIK_PROFILE=shop: me=%+v err=%v", me, err)
	}

	profiles, err := c.ListProfiles()
	if err != nil {
		t.Fatalf("ListProfiles: %v", err)
	}
	if len(profiles) != 2 {
		t.Fatalf("expected 2 profiles, got %+v", profiles)
	}
	if profiles[0].Name != "default" || profiles[0].Active || profiles[1].Name != "shop" || !profiles[1].Active {
		t.Fatalf("unexpected ListProfiles result: %+v", profiles)
	}

	// Logout on shop only removes profiles/shop.json and leaves auth.json intact.
	if err := c.Logout(context.Background()); err != nil {
		t.Fatalf("Logout(shop): %v", err)
	}
	if _, err := os.Stat(shopPath); !os.IsNotExist(err) {
		t.Fatalf("expected shop.json deleted, err=%v", err)
	}
	if _, err := os.Stat(filepath.Join(cfgDir, "auth.json")); err != nil {
		t.Fatalf("expected auth.json preserved after shop logout, err=%v", err)
	}
}

func TestExtractErrorSnippetTruncatesOnRuneBoundary(t *testing.T) {
	// 511 ASCII bytes followed by a 2-byte rune straddles the 512-byte limit.
	msg := strings.Repeat("a", 511) + "čćž"
	body, err := json.Marshal(map[string]string{"message": msg})
	if err != nil {
		t.Fatal(err)
	}
	for _, got := range []string{extractErrorSnippet(body), extractErrorSnippet([]byte(msg))} {
		if !utf8.ValidString(got) {
			t.Fatalf("snippet is not valid UTF-8: %q", got[len(got)-8:])
		}
		if want := strings.Repeat("a", 511) + "…"; got != want {
			t.Fatalf("snippet = %q…, want 511 a's and an ellipsis", got[:16])
		}
	}
	if got := truncateUTF8("čevapi", 64); got != "čevapi" {
		t.Fatalf("short string changed: %q", got)
	}
}

func TestPublicSearchUsesConfiguredAuthByDefault(t *testing.T) {
	cfgDir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", cfgDir)
	t.Setenv("PIK_AUTH_PUBLIC", "")
	t.Setenv("PIK_TOKEN", "")
	t.Setenv("PIK_USERNAME", "")
	t.Setenv("PIK_PASSWORD", "")

	var sawAuth []string
	var rejectToken atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth := r.Header.Get("Authorization")
		sawAuth = append(sawAuth, auth)
		if rejectToken.Load() && auth == "Bearer tok-public" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"data": []any{},
			"meta": map[string]any{"total": 0, "last_page": 1, "current_page": 1, "per_page": 40},
		})
	}))
	defer srv.Close()

	c := newTestClient(srv.URL)
	ctx := context.Background()

	// 1. Without credentials configured, public search still works anonymously.
	if _, err := c.SearchAds(ctx, domain.SearchQuery{Keyword: "golf"}); err != nil {
		t.Fatalf("anonymous SearchAds with PIK_AUTH_PUBLIC=1: %v", err)
	}
	if len(sawAuth) != 1 || sawAuth[0] != "" {
		t.Fatalf("expected anonymous request when no creds exist, got %v", sawAuth)
	}

	// 2. With auth.json saved, public search sends Authorization: Bearer.
	if err := writeAuthFile(filepath.Join(cfgDir, "pik", "auth.json"), storedAuth{
		Token:    "tok-public",
		Username: "mustafa",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.SearchAds(ctx, domain.SearchQuery{Keyword: "audi"}); err != nil {
		t.Fatalf("authenticated SearchAds with PIK_AUTH_PUBLIC=1: %v", err)
	}
	if len(sawAuth) != 2 || sawAuth[1] != "Bearer tok-public" {
		t.Fatalf("expected Bearer tok-public on SearchAds, got %v", sawAuth)
	}

	// 3. If saved token expires (401), public search falls back to anonymous.
	rejectToken.Store(true)
	if _, err := c.SearchAds(ctx, domain.SearchQuery{Keyword: "bmw"}); err != nil {
		t.Fatalf("SearchAds fallback after 401: %v", err)
	}
	if len(sawAuth) < 4 || sawAuth[len(sawAuth)-1] != "" {
		t.Fatalf("expected anonymous fallback after 401, got %v", sawAuth)
	}
}

func TestLoginAndProfileDecodeNumericCreatedAt(t *testing.T) {
	cfgDir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", cfgDir)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/auth/login":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"token": "tok-num",
				"user": map[string]any{
					"id":         12,
					"username":   "mustafa",
					"created_at": 1700000000,
				},
			})
		case "/me":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": map[string]any{
					"id":         12,
					"username":   "mustafa",
					"created_at": 1700000000000,
				},
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	c := newTestClient(srv.URL)
	st, err := c.Login(context.Background(), "mustafa@example.com", "pw", "cli")
	if err != nil {
		t.Fatalf("Login with numeric created_at: %v", err)
	}
	if st.Username != "mustafa" {
		t.Fatalf("username = %q, want mustafa", st.Username)
	}
	me, err := c.Me(context.Background())
	if err != nil {
		t.Fatalf("Me with ms numeric created_at: %v", err)
	}
	if me.CreatedAt != "2023-11-14T22:13:20Z" {
		t.Fatalf("CreatedAt = %q, want 2023-11-14T22:13:20Z", me.CreatedAt)
	}
}

func TestExchangeCredentialsDoesNotMutateGlobalAuth(t *testing.T) {
	cfgDir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", cfgDir)
	t.Setenv("PIK_TOKEN", "")
	t.Setenv("PIK_USERNAME", "")
	t.Setenv("PIK_PASSWORD", "")

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/auth/login" {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"token": "tok-friend",
				"user": map[string]any{
					"id":       42,
					"username": "friend1",
				},
			})
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()

	c := newTestClient(srv.URL)
	tok, prof, err := c.ExchangeCredentials(context.Background(), "friend1", "secret", "pik-mcp")
	if err != nil {
		t.Fatalf("ExchangeCredentials: %v", err)
	}
	if tok != "tok-friend" || prof.ID != 42 || prof.Username != "friend1" {
		t.Fatalf("got tok=%q prof=%+v, want tok-friend / id=42 / friend1", tok, prof)
	}

	// Global auth state and disk auth.json must remain untouched.
	st, err := c.AuthStatus(context.Background(), false)
	if err != nil {
		t.Fatalf("AuthStatus: %v", err)
	}
	if st.Authenticated || st.Source != domain.AuthSourceNone {
		t.Fatalf("expected global auth to stay empty, got %+v", st)
	}
	if _, err := os.Stat(filepath.Join(cfgDir, "pik", "auth.json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected no global auth.json written, stat err=%v", err)
	}
}

func TestStrictRequestAuthIsolation(t *testing.T) {
	cfgDir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", cfgDir)
	t.Setenv("PIK_AUTH_PUBLIC", "1")
	t.Setenv("PIK_TOKEN", "host-secret-token")
	t.Setenv("PIK_USERNAME", "host-user")
	t.Setenv("PIK_PASSWORD", "host-pass")

	var sawAuth []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth := r.Header.Get("Authorization")
		sawAuth = append(sawAuth, r.URL.Path+":"+auth)
		switch r.URL.Path {
		case "/search":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []any{},
				"meta": map[string]any{"total": 0, "last_page": 1, "current_page": 1, "per_page": 40},
			})
		case "/me":
			if auth != "Bearer friend-token" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": map[string]any{"id": 99, "username": "alice"},
			})
		case "/listings/555":
			if auth == "Bearer friend-token" {
				_ = json.NewEncoder(w).Encode(map[string]any{"id": 555, "title": "Alice Draft"})
				return
			}
			w.WriteHeader(http.StatusNotFound)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	c := newTestClient(srv.URL)

	// 1. Strict request auth uses friend-token (never host-secret-token) for search, /me, and draft fallback.
	aliceCtx := port.WithRequestAuth(context.Background(), port.RequestAuth{
		UserID:      "pik-99",
		BearerToken: "friend-token",
		Username:    "alice",
		Strict:      true,
	})
	if _, err := c.SearchAds(aliceCtx, domain.SearchQuery{Keyword: "golf"}); err != nil {
		t.Fatalf("alice SearchAds: %v", err)
	}
	me, err := c.Me(aliceCtx)
	if err != nil {
		t.Fatalf("alice Me: %v", err)
	}
	if me.Username != "alice" {
		t.Fatalf("me.Username = %q, want alice", me.Username)
	}
	d, err := c.Listing(aliceCtx, 555)
	if err != nil || d.Title != "Alice Draft" {
		t.Fatalf("alice draft Listing: %+v, err=%v", d, err)
	}

	// 2. Empty strict request auth must NEVER fall back to host-secret-token or PIK_USERNAME/PASSWORD.
	emptyStrictCtx := port.WithRequestAuth(context.Background(), port.RequestAuth{
		UserID: "pik-100",
		Strict: true,
	})
	if _, err := c.Me(emptyStrictCtx); !errors.Is(err, port.ErrUnauthorized) {
		t.Fatalf("empty strict Me: err=%v, want ErrUnauthorized", err)
	}
	if _, err := c.Listing(emptyStrictCtx, 555); !errors.Is(err, port.ErrNotFound) {
		t.Fatalf("empty strict draft Listing: err=%v, want ErrNotFound", err)
	}

	// 3. Expired strict token gets 401 on /me and never renews using host env creds.
	expiredStrictCtx := port.WithRequestAuth(context.Background(), port.RequestAuth{
		UserID:      "pik-101",
		BearerToken: "expired-token",
		Strict:      true,
	})
	if _, err := c.Me(expiredStrictCtx); !errors.Is(err, port.ErrUnauthorized) {
		t.Fatalf("expired strict Me: err=%v, want ErrUnauthorized", err)
	}

	for _, entry := range sawAuth {
		if strings.Contains(entry, "host-secret-token") || strings.HasPrefix(entry, "/auth/login") {
			t.Fatalf("strict request leaked host credentials: %v", sawAuth)
		}
	}
}

func TestRequireAuthBlocksAnonymousSearchFallback(t *testing.T) {
	cfgDir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", cfgDir)
	t.Setenv("PIK_AUTH_PUBLIC", "0") // RequireAuth must ignore PIK_AUTH_PUBLIC=0
	t.Setenv("PIK_TOKEN", "")
	t.Setenv("PIK_USERNAME", "")
	t.Setenv("PIK_PASSWORD", "")

	var sawAuth []string
	var rejectToken atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth := r.Header.Get("Authorization")
		sawAuth = append(sawAuth, auth)
		if rejectToken.Load() {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"data": []any{},
			"meta": map[string]any{"total": 0, "last_page": 1, "current_page": 1, "per_page": 40},
		})
	}))
	defer srv.Close()

	c := NewClientWithOptions(port.HTTPOptions{
		BaseURL:     srv.URL,
		CacheDir:    t.TempDir(),
		RPS:         100,
		Concurrency: 2,
		MaxRetries:  1,
	})

	// 1. Valid RequireAuth token succeeds and populates cache even with PIK_AUTH_PUBLIC=0.
	validCtx := port.WithRequestAuth(context.Background(), port.RequestAuth{
		UserID:      "pik-1",
		BearerToken: "valid-tok",
		Strict:      true,
		RequireAuth: true,
	})
	if _, err := c.SearchAds(validCtx, domain.SearchQuery{Keyword: "golf"}); err != nil {
		t.Fatalf("valid RequireAuth SearchAds: %v", err)
	}
	if len(sawAuth) != 1 || sawAuth[0] != "Bearer valid-tok" {
		t.Fatalf("expected Bearer valid-tok even with PIK_AUTH_PUBLIC=0, got %v", sawAuth)
	}

	// 2. Empty RequireAuth token cannot even read the cached search result.
	emptyCtx := port.WithRequestAuth(context.Background(), port.RequestAuth{
		UserID:      "pik-2",
		Strict:      true,
		RequireAuth: true,
	})
	if _, err := c.SearchAds(emptyCtx, domain.SearchQuery{Keyword: "golf"}); !errors.Is(err, port.ErrUnauthorized) {
		t.Fatalf("empty RequireAuth SearchAds: err=%v, want ErrUnauthorized", err)
	}

	// 3. Expired RequireAuth token returns ErrUnauthorized and NEVER falls back to anonymous.
	rejectToken.Store(true)
	if _, err := c.SearchAds(validCtx, domain.SearchQuery{Keyword: "audi"}); !errors.Is(err, port.ErrUnauthorized) {
		t.Fatalf("expired RequireAuth SearchAds: err=%v, want ErrUnauthorized", err)
	}
	for _, a := range sawAuth {
		if a == "" {
			t.Fatalf("RequireAuth must never send anonymous requests, got %v", sawAuth)
		}
	}
}

func TestVerifyToken(t *testing.T) {
	cfgDir := t.TempDir()
	t.Setenv("PIK_CONFIG_DIR", cfgDir)

	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.URL.Path != "/me" || r.Method != http.MethodGet {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if r.Header.Get("Authorization") != "Bearer 163|valid-token" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"message":"Unauthenticated."}`))
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"user": map[string]any{
				"id":       42,
				"username": "socialuser",
				"email":    "social@example.com",
			},
		})
	}))
	defer srv.Close()

	c := newTestClient(srv.URL)
	ctx := context.Background()

	// Empty token fails fast without hitting the server.
	if _, err := c.VerifyToken(ctx, "   "); err == nil {
		t.Fatal("expected error for empty token")
	}
	if calls.Load() != 0 {
		t.Fatalf("empty token should not call server, got %d calls", calls.Load())
	}

	// Leading "Bearer " prefix is stripped before sending.
	profile, err := c.VerifyToken(ctx, "  Bearer 163|valid-token  ")
	if err != nil {
		t.Fatalf("VerifyToken(valid): %v", err)
	}
	if profile.ID != 42 || profile.Username != "socialuser" || profile.Email != "social@example.com" {
		t.Fatalf("unexpected profile: %+v", profile)
	}

	// VerifyToken must not mutate in-memory state or write auth.json.
	if tok, _, _, _ := c.auth.snapshot(); tok != "" {
		t.Fatalf("VerifyToken mutated in-memory auth state: %q", tok)
	}
	if _, err := os.Stat(filepath.Join(cfgDir, "auth.json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("VerifyToken must not create auth.json, stat err=%v", err)
	}

	// Rejected token surfaces ErrUnauthorized.
	if _, err := c.VerifyToken(ctx, "bad-token"); !errors.Is(err, port.ErrUnauthorized) {
		t.Fatalf("VerifyToken(invalid): err=%v, want ErrUnauthorized", err)
	}
}

func TestStrictRequestAuthRenewal(t *testing.T) {
	cfgDir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", cfgDir)
	t.Setenv("PIK_TOKEN", "host-secret-token")
	t.Setenv("PIK_USERNAME", "host-user")
	t.Setenv("PIK_PASSWORD", "host-pass")

	var sawAuth []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth := r.Header.Get("Authorization")
		sawAuth = append(sawAuth, r.URL.Path+":"+auth)
		if auth != "Bearer fresh-user-token" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/me":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": map[string]any{"id": 99, "username": "alice"},
			})
		case "/search":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []any{},
				"meta": map[string]any{"total": 0, "last_page": 1, "current_page": 1, "per_page": 40},
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	c := newTestClient(srv.URL)

	var renewCalls atomic.Int32
	ctx := port.WithRequestAuth(context.Background(), port.RequestAuth{
		UserID:      "pik-99",
		BearerToken: "expired-user-token",
		Username:    "alice",
		Strict:      true,
		RequireAuth: true,
		Renew: func(_ context.Context, failedToken string) (string, error) {
			renewCalls.Add(1)
			if failedToken != "expired-user-token" {
				return "", fmt.Errorf("unexpected failedToken %q", failedToken)
			}
			return "fresh-user-token", nil
		},
	})

	me, err := c.Me(ctx)
	if err != nil {
		t.Fatalf("Me with strict renewal: %v", err)
	}
	if me.Username != "alice" {
		t.Fatalf("me.Username = %q, want alice", me.Username)
	}
	if renewCalls.Load() != 1 {
		t.Fatalf("renewCalls = %d, want 1", renewCalls.Load())
	}

	if _, err := c.SearchAds(ctx, domain.SearchQuery{Keyword: "golf"}); err != nil {
		t.Fatalf("SearchAds with strict renewal: %v", err)
	}
	if renewCalls.Load() != 2 {
		t.Fatalf("renewCalls after SearchAds = %d, want 2", renewCalls.Load())
	}

	// Renew error is propagated directly without falling back to host credentials.
	errCtx := port.WithRequestAuth(context.Background(), port.RequestAuth{
		UserID:      "pik-99",
		BearerToken: "expired-user-token",
		Username:    "alice",
		Strict:      true,
		RequireAuth: true,
		Renew: func(_ context.Context, _ string) (string, error) {
			return "", &port.APIError{
				Status:  http.StatusUnauthorized,
				Message: "saved credentials rejected",
				Err:     port.ErrUnauthorized,
			}
		},
	})
	if _, err := c.Me(errCtx); !errors.Is(err, port.ErrUnauthorized) || !strings.Contains(err.Error(), "saved credentials rejected") {
		t.Fatalf("Me with failing Renew: err=%v, want saved credentials rejected", err)
	}

	for _, entry := range sawAuth {
		if strings.Contains(entry, "host-secret-token") || strings.HasPrefix(entry, "/auth/login") {
			t.Fatalf("strict renewal leaked host credentials: %v", sawAuth)
		}
	}
}
