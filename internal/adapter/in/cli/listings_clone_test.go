package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/mustafaGlobal/pik-mcp/internal/adapter/out/pik"
	"github.com/mustafaGlobal/pik-mcp/internal/core/port"
	"github.com/mustafaGlobal/pik-mcp/internal/core/service"
)

func TestCLIListingsCloneAndRelist(t *testing.T) {
	t.Setenv("PIK_CONFIG_DIR", t.TempDir())
	t.Setenv("PIK_TOKEN", "tok-cli-clone")
	t.Setenv("XDG_CACHE_HOME", t.TempDir())

	origIsTerm := isTermFn
	isTermFn = func() bool { return false }
	t.Cleanup(func() { isTermFn = origIsTerm })

	var createCalls atomic.Int32
	var uploadCalls atomic.Int32
	var publishCalls atomic.Int32
	var unhideCalls atomic.Int32

	// Tiny 1x1 JPEG bytes for image download/re-upload.
	tinyJPEG := []byte{0xFF, 0xD8, 0xFF, 0xE0, 0x00, 0x10, 'J', 'F', 'I', 'F', 0x00, 0x01, 0x01, 0x00, 0x00, 0x01, 0x00, 0x01, 0x00, 0x00, 0xFF, 0xD9}

	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/img/car1.jpg":
			w.Header().Set("Content-Type", "image/jpeg")
			_, _ = w.Write(tinyJPEG)
		case r.Method == http.MethodGet && r.URL.Path == "/listings/501":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":          501,
				"title":       "Golf 7 TDI",
				"category_id": 18,
				"category":    map[string]any{"id": 18, "name": "Automobili"},
				"brand":       map[string]any{"id": 5, "name": "Volkswagen"},
				"model_id":    42,
				"price":       19500,
				"show_price":  true,
				"status":      "expired",
				"state":       "used",
				"images":      []string{srv.URL + "/img/car1.jpg"},
				"attributes": []map[string]any{
					{"id": 7, "attr_code": "gorivo", "type": "string", "value": "Dizel"},
				},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/listings/502":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":          502,
				"title":       "Hidden Mouse",
				"category_id": 20,
				"category":    map[string]any{"id": 20, "name": "Racunari"},
				"price":       50,
				"show_price":  true,
				"status":      "hidden",
				"state":       "new",
			})
		case r.Method == http.MethodGet && r.URL.Path == "/category/18":
			_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"id": 18, "name": "Automobili", "listing_fee": 15.0}})
		case r.Method == http.MethodGet && r.URL.Path == "/category/20":
			_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"id": 20, "name": "Racunari", "listing_fee": 0}})
		case r.Method == http.MethodGet && r.URL.Path == "/categories/18/attributes":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{
					{"id": 7, "type": "enum", "name": "gorivo", "display_name": "Gorivo", "options": []string{"Dizel", "Benzin"}},
				},
			})
		case r.Method == http.MethodPost && r.URL.Path == "/listings":
			createCalls.Add(1)
			_ = json.NewEncoder(w).Encode(map[string]any{"id": 7001, "status": "draft"})
		case r.Method == http.MethodPost && r.URL.Path == "/listings/7001/image-upload":
			uploadCalls.Add(1)
			_ = json.NewEncoder(w).Encode(map[string]any{"images": []string{"uploaded1.jpg"}})
		case r.Method == http.MethodPost && r.URL.Path == "/listings/7001/publish":
			publishCalls.Add(1)
			_ = json.NewEncoder(w).Encode(map[string]any{"id": 7001, "status": "active"})
		case r.Method == http.MethodPost && r.URL.Path == "/listings/502/unhide":
			unhideCalls.Add(1)
			_ = json.NewEncoder(w).Encode(map[string]any{"id": 502, "status": "active"})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()
	t.Setenv("PIK_BASE_URL", srv.URL)

	gw := pik.NewClientWithOptions(port.HTTPOptions{
		BaseURL:     srv.URL,
		NoCache:     true,
		RPS:         200,
		Concurrency: 4,
	})

	runCLI := func(args ...string) (int, string) {
		var buf bytes.Buffer
		code := Run(context.Background(), append([]string{"pik"}, args...), gw, &buf)
		return code, buf.String()
	}

	// 1. Dry-run clone shows mapped input and paid category fee without mutating.
	code, out := runCLI("listings", "clone", "501", "--title", "Golf 7 Clone", "--price", "18900", "--attr", "gorivo:Benzin", "--copy-images", "--dry-run", "--json")
	if code != 0 {
		t.Fatalf("clone dry-run failed: code=%d out=%s", code, out)
	}
	var dryRes service.CloneListingResult
	if err := json.Unmarshal([]byte(out), &dryRes); err != nil {
		t.Fatalf("decode dry-run JSON: %v\n%s", err, out)
	}
	if !dryRes.DryRun || !dryRes.Fee.IsPaid || dryRes.Fee.EstimatedFee != 15.0 {
		t.Fatalf("unexpected dry-run fee/state: %+v", dryRes)
	}
	if dryRes.MappedInput.Title != "Golf 7 Clone" || *dryRes.MappedInput.Price != 18900 {
		t.Fatalf("unexpected overrides: %+v", dryRes.MappedInput)
	}
	if createCalls.Load() != 0 {
		t.Fatalf("dry-run mutated PIK")
	}

	// 2. Paid category clone without --yes fails in non-TTY mode.
	if code, _ := runCLI("listings", "clone", "501", "--copy-images"); code == 0 {
		t.Fatalf("expected non-zero exit for unconfirmed paid category clone")
	}
	if createCalls.Load() != 0 {
		t.Fatalf("unconfirmed paid clone mutated PIK")
	}

	// 3. Paid category clone with --yes creates, copies images, and publishes.
	code, out = runCLI("listings", "clone", "501", "--copy-images", "--publish", "--yes")
	if code != 0 {
		t.Fatalf("clone live failed: code=%d out=%s", code, out)
	}
	if !strings.Contains(out, "Cloned listing 501 -> 7001") {
		t.Fatalf("unexpected clone output: %s", out)
	}
	if createCalls.Load() != 1 || uploadCalls.Load() != 1 || publishCalls.Load() != 1 {
		t.Fatalf("expected 1 create, 1 upload, 1 publish; got %d/%d/%d", createCalls.Load(), uploadCalls.Load(), publishCalls.Load())
	}

	// 4. Relist expired paid listing dry-run.
	code, out = runCLI("listings", "relist", "501", "--dry-run", "--json")
	if code != 0 {
		t.Fatalf("relist dry-run failed: code=%d out=%s", code, out)
	}
	var relistDry service.RelistListingResult
	if err := json.Unmarshal([]byte(out), &relistDry); err != nil {
		t.Fatalf("decode relist dry-run JSON: %v", err)
	}
	if relistDry.Strategy != service.RelistStrategyCloneAndPublish || !relistDry.Fee.IsPaid {
		t.Fatalf("unexpected relist dry-run: %+v", relistDry)
	}

	// 5. Relist expired paid listing without --yes fails.
	if code, _ := runCLI("listings", "relist", "501"); code == 0 {
		t.Fatalf("expected non-zero exit for unconfirmed paid relist")
	}

	// 6. Relist hidden listing uses unhide directly (no --yes needed).
	code, out = runCLI("listings", "relist", "502")
	if code != 0 {
		t.Fatalf("relist hidden failed: code=%d out=%s", code, out)
	}
	if !strings.Contains(out, "strategy: unhide") || unhideCalls.Load() != 1 {
		t.Fatalf("unexpected hidden relist output=%q unhideCalls=%d", out, unhideCalls.Load())
	}
}
