package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mustafaGlobal/pik-mcp/internal/adapter/out/pik"
	"github.com/mustafaGlobal/pik-mcp/internal/core/port"
	"github.com/mustafaGlobal/pik-mcp/internal/core/service"
)

func TestCLIListingsAutoRefresh(t *testing.T) {
	cfgDir := t.TempDir()
	t.Setenv("PIK_CONFIG_DIR", cfgDir)
	t.Setenv("PIK_TOKEN", "tok-cli-autorefresh")
	t.Setenv("XDG_CACHE_HOME", t.TempDir())

	origStderr := authStderr
	defer func() { authStderr = origStderr }()
	authStderr = &bytes.Buffer{}

	now := time.Now()
	var refreshCalls atomic.Int32
	var webhookCalls atomic.Int32
	var lastWebhookBody string

	webhookSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		webhookCalls.Add(1)
		b, _ := io.ReadAll(r.Body)
		lastWebhookBody = string(b)
		w.WriteHeader(http.StatusOK)
	}))
	defer webhookSrv.Close()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/me":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"user": map[string]any{"id": 77, "username": "autoseller", "type": "shop", "credit": 100.0},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/listing/refresh/limits":
			_ = json.NewEncoder(w).Encode(map[string]any{"free_limit": 5, "free_count": 2, "paid_count": 0, "listing_count": 3})
		case r.Method == http.MethodGet && r.URL.Path == "/users/autoseller/listings":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{
					{"id": 501, "title": "Recent Listing", "category_id": 18, "price": 1000, "date": now.Add(-6 * time.Hour).Unix(), "available": true, "status": "active"},
					{"id": 502, "title": "Oldest Listing", "category_id": 18, "price": 2000, "date": now.Add(-96 * time.Hour).Unix(), "available": true, "status": "active"},
					{"id": 503, "title": "Second Oldest", "category_id": 18, "price": 3000, "date": now.Add(-60 * time.Hour).Unix(), "available": true, "status": "active"},
				},
				"meta": map[string]any{"total": 3, "last_page": 1, "current_page": 1, "per_page": 20},
			})
		case r.Method == http.MethodPut && strings.HasSuffix(r.URL.Path, "/refresh"):
			refreshCalls.Add(1)
			_ = json.NewEncoder(w).Encode(map[string]any{"status": "active", "message": "ok"})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	t.Setenv("PIK_BASE_URL", srv.URL)
	newGateway := func() *pik.Client {
		opts := port.DefaultHTTPOptions()
		opts.BaseURL = srv.URL
		opts.NoCache = true
		opts.RPS = 50
		c := pik.NewClient()
		c.Configure(opts)
		return c
	}

	// 1. Dry-run preview
	var out bytes.Buffer
	code := Run(context.Background(), []string{
		"pik", "listings", "auto-refresh", "--once", "--dry-run", "--reserve-free", "1", "--min-age", "48h", "--json", "--no-cache",
	}, newGateway(), &out)
	if code != 0 {
		t.Fatalf("dry-run exited %d: %s", code, out.String())
	}
	var dryRes service.AutoRefreshRunResult
	if err := json.Unmarshal(out.Bytes(), &dryRes); err != nil {
		t.Fatalf("parse dry-run json: %v\n%s", err, out.String())
	}
	if !dryRes.DryRun || dryRes.Budget != 2 || len(dryRes.Refreshed) != 2 {
		t.Fatalf("unexpected dry-run result: %+v", dryRes)
	}
	if dryRes.Refreshed[0].ListingID != 502 || dryRes.Refreshed[1].ListingID != 503 {
		t.Fatalf("unexpected dry-run order: %+v", dryRes.Refreshed)
	}
	if refreshCalls.Load() != 0 {
		t.Fatalf("expected 0 refresh calls in dry-run, got %d", refreshCalls.Load())
	}

	// 2. Live run with --reserve-free 2 (budget=1), --webhook, and --profile shop
	out.Reset()
	code = Run(context.Background(), []string{
		"pik", "--profile", "shop", "listings", "auto-refresh", "--once",
		"--reserve-free", "2", "--min-age", "48h", "--json", "--no-cache",
		"--webhook", webhookSrv.URL, "--webhook-format", "json",
	}, newGateway(), &out)
	if code != 0 {
		t.Fatalf("live run exited %d: %s", code, out.String())
	}
	var liveRes service.AutoRefreshRunResult
	if err := json.Unmarshal(out.Bytes(), &liveRes); err != nil {
		t.Fatalf("parse live json: %v\n%s", err, out.String())
	}
	if liveRes.Profile != "shop" || liveRes.Budget != 1 || len(liveRes.Refreshed) != 1 || liveRes.Refreshed[0].ListingID != 502 {
		t.Fatalf("unexpected live result: %+v", liveRes)
	}
	if refreshCalls.Load() != 1 {
		t.Fatalf("expected 1 refresh call, got %d", refreshCalls.Load())
	}
	if webhookCalls.Load() != 1 || !strings.Contains(lastWebhookBody, `"auto_refresh"`) {
		t.Fatalf("expected 1 webhook call with auto_refresh payload, got calls=%d body=%s", webhookCalls.Load(), lastWebhookBody)
	}
	shopStatePath := filepath.Join(cfgDir, "autorefresh-state-shop.json")
	if _, err := os.Stat(shopStatePath); err != nil {
		t.Fatalf("expected per-profile state file %s: %v", shopStatePath, err)
	}

	// 3. Invalid flags (--once + --interval)
	out.Reset()
	code = Run(context.Background(), []string{
		"pik", "listings", "auto-refresh", "--once", "--interval", "1h",
	}, newGateway(), &out)
	if code == 0 {
		t.Fatal("expected non-zero exit when both --once and --interval are provided")
	}

	// 4. Daemon mode (--interval) runs a pass and shuts down cleanly on context cancellation.
	out.Reset()
	dctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cancelOnWrite := &cancelWriter{w: &out, cancel: cancel}
	code = Run(dctx, []string{
		"pik", "listings", "auto-refresh", "--interval", "50ms", "--dry-run", "--no-cache",
	}, newGateway(), cancelOnWrite)
	if code != 0 {
		t.Fatalf("daemon mode exited %d: %s", code, out.String())
	}
	if !strings.Contains(out.String(), "DRY RUN: auto-refresh") {
		t.Fatalf("expected daemon output to contain dry-run summary, got:\n%s", out.String())
	}
}

type cancelWriter struct {
	w      io.Writer
	cancel context.CancelFunc
}

func (c *cancelWriter) Write(p []byte) (int, error) {
	n, err := c.w.Write(p)
	if strings.Contains(string(p), "DRY RUN: auto-refresh") {
		c.cancel()
	}
	return n, err
}
