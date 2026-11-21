package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mustafaGlobal/pik-mcp/internal/adapter/out/olx"
	"github.com/mustafaGlobal/pik-mcp/internal/core/port"
	"github.com/mustafaGlobal/pik-mcp/internal/core/service"
)

func TestCLIBulkListingOperations(t *testing.T) {
	t.Setenv("OLX_CONFIG_DIR", t.TempDir())
	t.Setenv("OLX_TOKEN", "tok-cli-bulk")
	t.Setenv("XDG_CACHE_HOME", t.TempDir())

	origTerm := isTermFn
	origStdin := authStdin
	origStderr := authStderr
	defer func() {
		isTermFn = origTerm
		authStdin = origStdin
		authStderr = origStderr
	}()
	isTermFn = func() bool { return false }
	authStderr = &bytes.Buffer{}

	now := time.Now()
	var refreshCalls atomic.Int32
	var hideCalls atomic.Int32
	var deleteCalls atomic.Int32
	var discountCalls atomic.Int32
	var updateCalls atomic.Int32
	var createCalls atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/me":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"user": map[string]any{"id": 42, "username": "shopowner", "type": "shop", "credit": 50.0},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/listing/refresh/limits":
			_ = json.NewEncoder(w).Encode(map[string]any{"free_limit": 2, "free_count": 1, "paid_count": 0, "listing_count": 2})
		case r.Method == http.MethodGet && r.URL.Path == "/users/shopowner/listings":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{
					{"id": 101, "title": "Newer Ad", "category_id": 39, "price": 200, "date": now.Add(-12 * time.Hour).Unix(), "available": true, "status": "active"},
					{"id": 102, "title": "Older Ad", "category_id": 39, "price": 300, "date": now.Add(-72 * time.Hour).Unix(), "available": true, "status": "active"},
				},
				"meta": map[string]any{"total": 2, "last_page": 1, "current_page": 1, "per_page": 20},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/users/42/listings/inactive":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{
					{"id": 103, "title": "Draft Ad", "category_id": 39, "price": 400, "available": false, "status": "draft"},
				},
				"meta": map[string]any{"total": 1, "last_page": 1, "current_page": 1, "per_page": 20},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/listings/101":
			_ = json.NewEncoder(w).Encode(map[string]any{"id": 101, "title": "Newer Ad", "price": 200, "quantity": 2, "sku_number": "SKU-101", "status": "active", "available": true})
		case r.Method == http.MethodGet && r.URL.Path == "/listings/102":
			_ = json.NewEncoder(w).Encode(map[string]any{"id": 102, "title": "Older Ad", "price": 300, "quantity": 1, "sku_number": "SKU-102", "status": "active", "available": true})
		case r.Method == http.MethodGet && r.URL.Path == "/listings/103":
			_ = json.NewEncoder(w).Encode(map[string]any{"id": 103, "title": "Draft Ad", "price": 400, "quantity": 1, "sku_number": "SKU-103", "status": "draft", "available": false})
		case r.Method == http.MethodPut && r.URL.Path == "/listings/102/refresh":
			refreshCalls.Add(1)
			_ = json.NewEncoder(w).Encode(map[string]any{"id": 102, "status": "active"})
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/hide"):
			hideCalls.Add(1)
			_ = json.NewEncoder(w).Encode(map[string]any{"status": "hidden"})
		case r.Method == http.MethodDelete && strings.HasPrefix(r.URL.Path, "/listings/"):
			deleteCalls.Add(1)
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true})
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/discount"):
			discountCalls.Add(1)
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true})
		case r.Method == http.MethodPut && strings.HasPrefix(r.URL.Path, "/listings/"):
			updateCalls.Add(1)
			_ = json.NewEncoder(w).Encode(map[string]any{"status": "active"})
		case r.Method == http.MethodPost && r.URL.Path == "/listings":
			createCalls.Add(1)
			_ = json.NewEncoder(w).Encode(map[string]any{"id": 500, "status": "draft"})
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
	ctx := context.Background()

	runCLI := func(args ...string) (int, string) {
		var out bytes.Buffer
		code := Run(ctx, append([]string{"olx"}, args...), gw, &out)
		return code, out.String()
	}

	// 1. Bulk refresh --all --dry-run: 0 writes, caps at remaining free (1), picks oldest (102).
	code, out := runCLI("listings", "refresh", "--all", "--dry-run", "--json")
	if code != 0 {
		t.Fatalf("refresh --all --dry-run failed: code=%d out=%s", code, out)
	}
	if refreshCalls.Load() != 0 {
		t.Fatalf("dry-run must not call refresh")
	}
	var sum service.BulkSummary
	if err := json.Unmarshal([]byte(out), &sum); err != nil {
		t.Fatalf("decode refresh dry-run json: %v\n%s", err, out)
	}
	if sum.Succeeded != 1 || sum.Skipped != 1 || sum.Items[0].ListingID != 102 {
		t.Fatalf("unexpected refresh dry-run summary: %+v", sum)
	}

	// Execute refresh --all --yes with --report.
	reportPath := filepath.Join(t.TempDir(), "refresh-report.jsonl")
	code, out = runCLI("listings", "refresh", "--all", "--yes", "--report", reportPath)
	if code != 0 || refreshCalls.Load() != 1 {
		t.Fatalf("refresh --all --yes failed: code=%d calls=%d out=%s", code, refreshCalls.Load(), out)
	}
	repBytes, err := os.ReadFile(reportPath)
	if err != nil {
		t.Fatalf("reading report: %v", err)
	}
	if lines := strings.Split(strings.TrimSpace(string(repBytes)), "\n"); len(lines) != 2 {
		t.Fatalf("expected 2 JSONL lines in report, got %d:\n%s", len(lines), string(repBytes))
	}

	// 2. Bulk hide confirmation guard (>5 items in non-TTY without --yes must fail).
	manyIDsPath := filepath.Join(t.TempDir(), "many_ids.txt")
	_ = os.WriteFile(manyIDsPath, []byte("1\n2\n3\n4\n5\n6\n"), 0o600)
	if code, _ := runCLI("listings", "hide", "--ids-file", manyIDsPath); code == 0 || hideCalls.Load() != 0 {
		t.Fatalf("expected >5 bulk hide without --yes in non-TTY to fail with 0 writes")
	}

	// Bulk hide with 2 IDs succeeds.
	twoIDsPath := filepath.Join(t.TempDir(), "two_ids.txt")
	_ = os.WriteFile(twoIDsPath, []byte("101\nhttps://olx.ba/artikal/102\n"), 0o600)
	if code, out := runCLI("listings", "hide", "--ids-file", twoIDsPath, "--yes", "--json"); code != 0 || hideCalls.Load() != 2 {
		t.Fatalf("bulk hide failed: code=%d calls=%d out=%s", code, hideCalls.Load(), out)
	}

	// 3. Bulk delete requires --yes even for 2 IDs.
	if code, _ := runCLI("listings", "delete", "--ids-file", twoIDsPath); code == 0 || deleteCalls.Load() != 0 {
		t.Fatalf("bulk delete without --yes must fail")
	}
	if code, out := runCLI("listings", "delete", "--ids-file", twoIDsPath, "--yes"); code != 0 || deleteCalls.Load() != 2 {
		t.Fatalf("bulk delete with --yes failed: code=%d calls=%d out=%s", code, deleteCalls.Load(), out)
	}

	// 4. Bulk discount set with --percent.
	if code, out := runCLI("listings", "discount", "set", "--ids-file", twoIDsPath, "--percent", "10", "--days", "7", "--dry-run"); code != 0 || discountCalls.Load() != 0 || !strings.Contains(out, "180.00") {
		t.Fatalf("bulk discount dry-run failed: code=%d calls=%d out=%s", code, discountCalls.Load(), out)
	}
	if code, out := runCLI("listings", "discount", "set", "--ids-file", twoIDsPath, "--percent", "10", "--days", "7", "--yes"); code != 0 || discountCalls.Load() != 2 {
		t.Fatalf("bulk discount execute failed: code=%d calls=%d out=%s", code, discountCalls.Load(), out)
	}

	// 5. Bulk update --batch with DRAFT guard.
	batchPath := filepath.Join(t.TempDir(), "batch.csv")
	_ = os.WriteFile(batchPath, []byte("id,price\n103,350\n101,190\n"), 0o600)
	if code, out := runCLI("listings", "update", "--batch", batchPath, "--dry-run"); code != 0 || updateCalls.Load() != 0 || !strings.Contains(out, "DRAFT") {
		t.Fatalf("bulk update dry-run failed: code=%d calls=%d out=%s", code, updateCalls.Load(), out)
	}

	// 6. Catalog sync CSV: 1 skip (SKU-101), 1 update (SKU-102), 1 create (SKU-NEW).
	catalogPath := filepath.Join(t.TempDir(), "catalog.csv")
	_ = os.WriteFile(catalogPath, []byte(strings.Join([]string{
		"sku,title,category_id,price,quantity",
		"SKU-101,Newer Ad,39,200,2",
		"SKU-102,Older Ad,39,280,1",
		"SKU-NEW,Brand New,39,150,3",
	}, "\n")+"\n"), 0o600)
	code, out = runCLI("listings", "sync", "--file", catalogPath, "--dry-run")
	if code != 0 || createCalls.Load() != 0 || updateCalls.Load() != 0 {
		t.Fatalf("sync dry-run failed: code=%d creates=%d updates=%d out=%s", code, createCalls.Load(), updateCalls.Load(), out)
	}
	if !strings.Contains(out, "CREATE: 1, UPDATE: 1, SKIP: 1") {
		t.Fatalf("expected CREATE: 1, UPDATE: 1, SKIP: 1 in dry-run output, got:\n%s", out)
	}

	syncReport := filepath.Join(t.TempDir(), "sync-report.jsonl")
	code, out = runCLI("listings", "sync", "--file", catalogPath, "--yes", "--report", syncReport, "--json")
	if code != 0 || createCalls.Load() != 1 || updateCalls.Load() != 1 {
		t.Fatalf("sync execute failed: code=%d creates=%d updates=%d out=%s", code, createCalls.Load(), updateCalls.Load(), out)
	}
	var syncSum service.BulkSummary
	if err := json.Unmarshal([]byte(out), &syncSum); err != nil {
		t.Fatalf("decode sync summary: %v\n%s", err, out)
	}
	if syncSum.Succeeded != 2 || syncSum.Skipped != 1 || syncSum.Failed != 0 {
		t.Fatalf("unexpected sync summary: %+v", syncSum)
	}
	if _, err := os.Stat(syncReport); err != nil {
		t.Fatalf("expected sync report at %s: %v", syncReport, err)
	}
	_ = fmt.Sprint(syncSum.Total)
}
