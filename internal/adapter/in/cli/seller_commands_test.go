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
	"sync/atomic"
	"testing"

	"github.com/mustafaGlobal/pik-mcp/internal/adapter/out/olx"
	"github.com/mustafaGlobal/pik-mcp/internal/core/domain"
	"github.com/mustafaGlobal/pik-mcp/internal/core/port"
)

func TestCLISellerAndAccountCommands(t *testing.T) {
	t.Setenv("OLX_CONFIG_DIR", t.TempDir())
	t.Setenv("OLX_TOKEN", "tok-cli-seller")

	var deleteCalls atomic.Int32
	var sponsorBuyCalls atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/me":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"user": map[string]any{"id": 42, "username": "mustafa", "type": "shop", "credit": 33.5},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/users/42/listings/expired":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{{"id": 301, "title": "Expired Bike", "price": 400, "available": false, "status": "expired"}},
				"meta": map[string]any{"total": 1, "last_page": 1, "current_page": 1, "per_page": 20},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/listing-limits":
			_ = json.NewEncoder(w).Encode(map[string]any{"cars": map[string]any{"limit": 3, "used": 1, "remaining": 2}})
		case r.Method == http.MethodGet && r.URL.Path == "/listing/refresh/limits":
			_ = json.NewEncoder(w).Encode(map[string]any{"free_limit": 5, "free_count": 1, "paid_count": 0, "listing_count": 2})
		case r.Method == http.MethodGet && r.URL.Path == "/categories/18/attributes":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{{"id": 7, "type": "enum", "name": "gorivo", "display_name": "Gorivo", "options": []string{"Dizel", "Benzin"}}},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/listings/555":
			_ = json.NewEncoder(w).Encode(map[string]any{"id": 555, "title": "Show Alias Listing", "price": 1000, "status": "active", "available": true})
		case r.Method == http.MethodPost && r.URL.Path == "/listings":
			_ = json.NewEncoder(w).Encode(map[string]any{"id": 999, "status": "draft"})
		case r.Method == http.MethodPut && r.URL.Path == "/listings/999":
			_ = json.NewEncoder(w).Encode(map[string]any{"id": 999, "status": "active"})
		case r.Method == http.MethodPost && r.URL.Path == "/listings/999/publish":
			_ = json.NewEncoder(w).Encode(map[string]any{"id": 999, "status": "active"})
		case r.Method == http.MethodPost && r.URL.Path == "/listings/999/finish":
			_ = json.NewEncoder(w).Encode(map[string]any{"id": 999, "status": "finished"})
		case r.Method == http.MethodPost && r.URL.Path == "/listings/999/hide":
			_ = json.NewEncoder(w).Encode(map[string]any{"id": 999, "status": "hidden"})
		case r.Method == http.MethodPost && r.URL.Path == "/listings/999/unhide":
			_ = json.NewEncoder(w).Encode(map[string]any{"id": 999, "status": "active"})
		case r.Method == http.MethodPut && r.URL.Path == "/listings/999/refresh":
			_ = json.NewEncoder(w).Encode(map[string]any{"id": 999, "status": "active"})
		case r.Method == http.MethodDelete && r.URL.Path == "/listings/999":
			deleteCalls.Add(1)
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true})
		case r.Method == http.MethodPost && r.URL.Path == "/listings/999/image-upload":
			_ = json.NewEncoder(w).Encode(map[string]any{"images": []string{"img1.jpg"}})
		case r.Method == http.MethodPost && r.URL.Path == "/listings/999/image-delete":
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true})
		case r.Method == http.MethodPost && r.URL.Path == "/listings/999/image-main":
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true})
		case r.Method == http.MethodPost && r.URL.Path == "/listings/999/discount":
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true})
		case r.Method == http.MethodPost && r.URL.Path == "/listings/999/discount/finish":
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true})
		case r.Method == http.MethodGet && r.URL.Path == "/listings/999/sponsore/price":
			_ = json.NewEncoder(w).Encode(map[string]any{"search": 5.0, "refresh": 2.0, "locations": 3.0, "extras": 0.0, "total": 10.0})
		case r.Method == http.MethodPost && r.URL.Path == "/listings/999/sponsore":
			sponsorBuyCalls.Add(1)
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()
	t.Setenv("OLX_BASE_URL", srv.URL)
	t.Setenv("XDG_CACHE_HOME", t.TempDir())

	gw := olx.NewClientWithOptions(port.HTTPOptions{
		BaseURL:     srv.URL,
		NoCache:     true,
		RPS:         100,
		Concurrency: 4,
		MaxRetries:  0,
	})
	ctx := context.Background()

	runCLI := func(args ...string) (int, string) {
		var out bytes.Buffer
		code := Run(ctx, append([]string{"olx"}, args...), gw, &out)
		return code, out.String()
	}

	// Verify `pik listing <id>` still routes to ShowCmd.
	if code, out := runCLI("listing", "555", "--json"); code != 0 || !strings.Contains(out, "Show Alias Listing") {
		t.Fatalf("`pik listing 555 --json` broken: code=%d out=%s", code, out)
	}

	// `pik me`
	if code, out := runCLI("me", "--json"); code != 0 || !strings.Contains(out, `"username": "mustafa"`) {
		t.Fatalf("olx me failed: code=%d out=%s", code, out)
	}
	if code, out := runCLI("me"); code != 0 || !strings.Contains(out, "33.50 KM") {
		t.Fatalf("olx me human failed: code=%d out=%s", code, out)
	}

	// `pik my-listings`
	if code, out := runCLI("my-listings", "--state", "expired", "--json"); code != 0 || !strings.Contains(out, "Expired Bike") {
		t.Fatalf("olx my-listings failed: code=%d out=%s", code, out)
	}

	// `pik limits`
	if code, out := runCLI("limits", "--json"); code != 0 || !strings.Contains(out, `"free_limit": 5`) {
		t.Fatalf("olx limits failed: code=%d out=%s", code, out)
	}

	// `pik listings create` & `update`
	if code, out := runCLI("listings", "create", "--title", "Golf 6", "-c", "18", "--attr", "gorivo:benzin", "--json"); code != 0 || !strings.Contains(out, `"id": 999`) {
		t.Fatalf("olx listings create failed: code=%d out=%s", code, out)
	}
	if code, out := runCLI("listings", "update", "https://olx.ba/artikal/999", "--title", "Golf 6 Updated", "--json"); code != 0 || !strings.Contains(out, "DRAFT") {
		t.Fatalf("olx listings update missing DRAFT warning: code=%d out=%s", code, out)
	}

	// Lifecycle verbs
	for _, sub := range []string{"publish", "finish", "hide", "unhide", "refresh"} {
		if code, out := runCLI("listings", sub, "999", "--json"); code != 0 {
			t.Fatalf("olx listings %s failed: code=%d out=%s", sub, code, out)
		}
	}

	// Confirmation guard on `listings delete`
	origTerm := isTermFn
	origStdin := authStdin
	origStderr := authStderr
	defer func() {
		isTermFn = origTerm
		authStdin = origStdin
		authStderr = origStderr
	}()
	isTermFn = func() bool { return false }
	if code, _ := runCLI("listings", "delete", "999"); code == 0 || deleteCalls.Load() != 0 {
		t.Fatalf("non-TTY delete without --yes must fail")
	}
	if code, _ := runCLI("listings", "delete", "999", "--yes", "--json"); code != 0 || deleteCalls.Load() != 1 {
		t.Fatalf("delete with --yes failed")
	}

	// Image subcommands
	imgPath := filepath.Join(t.TempDir(), "photo.jpg")
	_ = os.WriteFile(imgPath, []byte{0xFF, 0xD8, 0xFF, 0xE0}, 0o600)
	if code, out := runCLI("listings", "image", "upload", "999", imgPath, "--json"); code != 0 || !strings.Contains(out, `"uploaded": 1`) {
		t.Fatalf("image upload failed: code=%d out=%s", code, out)
	}
	if code, _ := runCLI("listings", "image", "delete", "999", "img-1", "--yes", "--json"); code != 0 {
		t.Fatalf("image delete failed")
	}
	if code, _ := runCLI("listings", "image", "main", "999", "img-2", "--json"); code != 0 {
		t.Fatalf("image main failed")
	}

	// Discount subcommands
	if code, _ := runCLI("listings", "discount", "set", "999", "--price", "6500", "--days", "7", "--json"); code != 0 {
		t.Fatalf("discount set failed")
	}
	if code, _ := runCLI("listings", "discount", "finish", "999", "--json"); code != 0 {
		t.Fatalf("discount finish failed")
	}

	// Sponsor subcommands + confirmation guard
	if code, out := runCLI("listings", "sponsor", "price", "999", "--type", "1", "--days", "7", "--location", "homepage", "--json"); code != 0 || !strings.Contains(out, `"total": 10`) {
		t.Fatalf("sponsor price failed: code=%d out=%s", code, out)
	}
	if code, _ := runCLI("listings", "sponsor", "buy", "999", "--type", "1", "--days", "7"); code == 0 || sponsorBuyCalls.Load() != 0 {
		t.Fatalf("sponsor buy without --yes in non-TTY must fail without spending credits")
	}
	if code, _ := runCLI("listings", "sponsor", "buy", "999", "--type", "1", "--days", "7", "--yes", "--json"); code != 0 || sponsorBuyCalls.Load() != 1 {
		t.Fatalf("sponsor buy with --yes failed")
	}

	// Ensure unused domain import check is satisfied if needed.
	_ = domain.ListingStateActive
}
