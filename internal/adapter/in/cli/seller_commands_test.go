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

func TestCLIListingsPriceSuggestAndInteractiveWizard(t *testing.T) {
	t.Setenv("OLX_CONFIG_DIR", t.TempDir())
	t.Setenv("OLX_TOKEN", "tok-cli-wizard")
	t.Setenv("XDG_CACHE_HOME", t.TempDir())

	var createdPayload map[string]any
	var uploadCalls atomic.Int32
	var publishCalls atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/listings/555":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":          555,
				"title":       "Audi A4 2.0 TDI",
				"category_id": 18,
				"price":       22000,
				"status":      "inactive",
				"state":       "used",
				"brand":       map[string]any{"id": 2, "name": "Audi"},
				"model_id":    20,
				"model":       map[string]any{"id": 20, "name": "A4"},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/search":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{
					{"id": 1, "title": "Audi A4 2016", "category_id": 18, "brand_id": 2, "model_id": 20, "price": 17000, "available": true, "status": "active"},
					{"id": 2, "title": "Audi A4 2017", "category_id": 18, "brand_id": 2, "model_id": 20, "price": 18000, "available": true, "status": "active"},
					{"id": 3, "title": "Audi A4 2017", "category_id": 18, "brand_id": 2, "model_id": 20, "price": 19000, "available": true, "status": "active"},
					{"id": 4, "title": "Audi A4 2018", "category_id": 18, "brand_id": 2, "model_id": 20, "price": 20000, "available": true, "status": "active"},
				},
				"meta": map[string]any{"total": 4, "last_page": 1, "current_page": 1, "per_page": 40},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/categories/suggest":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{{"id": 18, "name": "Automobili", "count": 100, "parent_categories": []string{"Vozila"}}},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/category/18":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": map[string]any{
					"id":             18,
					"name":           "Automobili",
					"show_price":     true,
					"show_brand":     true,
					"brand_required": true,
					"model_required": true,
					"has_models":     true,
					"show_condition": true,
				},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/categories/18/brands":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"brands":         []map[string]any{{"id": 2, "name": "Audi"}},
				"brand_required": true,
				"model_required": true,
				"has_models":     true,
			})
		case r.Method == http.MethodGet && r.URL.Path == "/categories/18/brands/2/models":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{{"id": 20, "name": "A4"}},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/categories/18/attributes":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{
					{"id": 7, "type": "enum", "input_type": "select", "name": "gorivo", "display_name": "Gorivo", "options": []string{"Dizel", "Benzin"}, "required": true},
					{"id": 8, "type": "bool", "input_type": "checkbox", "name": "klima", "display_name": "Klima", "required": false},
				},
			})
		case r.Method == http.MethodPost && r.URL.Path == "/listings":
			_ = json.NewDecoder(r.Body).Decode(&createdPayload)
			_ = json.NewEncoder(w).Encode(map[string]any{"id": 999, "status": "draft"})
		case r.Method == http.MethodPost && r.URL.Path == "/listings/999/image-upload":
			uploadCalls.Add(1)
			_ = json.NewEncoder(w).Encode(map[string]any{"images": []string{"img1.jpg"}})
		case r.Method == http.MethodPost && r.URL.Path == "/listings/999/publish":
			publishCalls.Add(1)
			_ = json.NewEncoder(w).Encode(map[string]any{"id": 999, "status": "active"})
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
		Concurrency: 4,
		MaxRetries:  0,
	})
	ctx := context.Background()

	runCLI := func(args ...string) (int, string) {
		var out bytes.Buffer
		code := Run(ctx, append([]string{"olx"}, args...), gw, &out)
		return code, out.String()
	}

	// 1. price-suggest by listing ID (JSON + human)
	code, out := runCLI("listings", "price-suggest", "555", "--json")
	if code != 0 {
		t.Fatalf("price-suggest json failed: code=%d out=%s", code, out)
	}
	var sugg domain.PriceSuggestion
	if err := json.Unmarshal([]byte(out), &sugg); err != nil {
		t.Fatalf("decode price-suggest json: %v\nout=%s", err, out)
	}
	if sugg.SampleSize != 4 || sugg.Stats == nil || sugg.Stats.Median != 18500 {
		t.Fatalf("unexpected price suggestion stats: %+v", sugg)
	}
	if sugg.Comparison == nil || sugg.Comparison.Position != "overpriced" {
		t.Fatalf("expected overpriced comparison for 22000 vs 18500 median, got %+v", sugg.Comparison)
	}

	code, human := runCLI("listings", "price-suggest", "--title", "Audi A4", "-c", "18", "--price", "18500")
	if code != 0 || !strings.Contains(human, "Competitive:") || !strings.Contains(human, "Fast-sale:") {
		t.Fatalf("price-suggest human failed: code=%d out=%s", code, human)
	}

	// 2. interactive wizard requires TTY
	origTerm := isTermFn
	origStdin := authStdin
	origStderr := authStderr
	defer func() {
		isTermFn = origTerm
		authStdin = origStdin
		authStderr = origStderr
	}()

	isTermFn = func() bool { return false }
	if code, _ := runCLI("listings", "create", "--interactive"); code == 0 {
		t.Fatal("expected non-TTY interactive wizard to fail")
	}

	// 3. run full interactive wizard with simulated TTY + stdin
	imgPath := filepath.Join(t.TempDir(), "car.jpg")
	_ = os.WriteFile(imgPath, []byte{0xFF, 0xD8, 0xFF, 0xE0}, 0o600)

	inputLines := strings.Join([]string{
		"Audi A4 2.0 TDI", // title
		"1",               // category pick #1 (18)
		"1",               // brand pick #1 (2)
		"1",               // model pick #1 (20)
		"sell",            // listing type
		"used",            // condition
		"19500",           // price
		"Odlicno stanje",  // short description
		"Uredno odrzavan", // description
		"",                // skip city
		"invalid-fuel",    // rejected required attribute -> re-prompt
		"Dizel",           // accepted required attribute
		"n",               // skip optional attributes
		"y",               // confirm create DRAFT
		imgPath,           // attach image
		"y",               // publish now
	}, "\n") + "\n"

	var stderrBuf bytes.Buffer
	isTermFn = func() bool { return true }
	authStdin = strings.NewReader(inputLines)
	authStderr = &stderrBuf

	code, wizOut := runCLI("listings", "create", "--interactive", "--json")
	if code != 0 {
		t.Fatalf("interactive wizard failed: code=%d out=%s\nstderr=%s", code, wizOut, stderrBuf.String())
	}
	if createdPayload == nil {
		t.Fatalf("expected POST /listings to be called")
	}
	if createdPayload["title"] != "Audi A4 2.0 TDI" {
		t.Fatalf("unexpected created title: %v", createdPayload["title"])
	}
	if createdPayload["price"] != float64(19500) {
		t.Fatalf("unexpected created price: %v", createdPayload["price"])
	}
	if uploadCalls.Load() != 1 || publishCalls.Load() != 1 {
		t.Fatalf("expected 1 upload and 1 publish call, got upload=%d publish=%d", uploadCalls.Load(), publishCalls.Load())
	}
	if !strings.Contains(stderrBuf.String(), "Invalid") && !strings.Contains(stderrBuf.String(), "invalid value") {
		t.Fatalf("expected attribute validation re-prompt on stderr:\n%s", stderrBuf.String())
	}
	if !strings.Contains(wizOut, `"published": true`) {
		t.Fatalf("expected published=true in wizard json output:\n%s", wizOut)
	}
}
