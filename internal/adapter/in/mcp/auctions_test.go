package mcp

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/mustafaGlobal/pik-mcp/internal/adapter/out/pik"
	"github.com/mustafaGlobal/pik-mcp/internal/core/port"
)

func TestMCPAuctionsGatingConfirmStateAndAudit(t *testing.T) {
	cfgDir := t.TempDir()
	t.Setenv("PIK_CONFIG_DIR", cfgDir)
	t.Setenv("PIK_TOKEN", "tok-mcp-auctions")
	prev := auctionNow
	auctionNow = func() time.Time { return time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC) }
	t.Cleanup(func() { auctionNow = prev })

	var bids atomic.Int32
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/auctions":
			_, _ = io.WriteString(w, `{"data":[{"id":55,"auction":{"current_bid":120}}]}`)
		case r.URL.Path == "/listings/55" && r.Method == http.MethodGet:
			_, _ = io.WriteString(w, `{"id":55,"auction":{"current_bid":120,"min_next_bid":125,"ends_at":"2026-12-18T09:00:00Z"}}`)
		case r.URL.Path == "/listings/56" && r.Method == http.MethodGet:
			_, _ = io.WriteString(w, `{"id":56,"auction":{"current_bid":120,"status":"Završena"}}`)
		case r.URL.Path == "/listings/57" && r.Method == http.MethodGet:
			_, _ = io.WriteString(w, `{"id":57,"title":"Plain listing","price":300}`)
		case r.URL.Path == "/listings/55/bids" && r.Method == http.MethodGet:
			_, _ = io.WriteString(w, `{"data":[]}`)
		case r.URL.Path == "/user/bids":
			_, _ = io.WriteString(w, `{"data":[]}`)
		case r.Method == http.MethodPost:
			bids.Add(1)
			_, _ = io.WriteString(w, `{"message":"OK"}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer api.Close()
	gw := pik.NewClientWithOptions(port.HTTPOptions{BaseURL: api.URL, CacheDir: t.TempDir(), NoCache: true, RPS: 100, Concurrency: 4})
	ctx := context.Background()

	ro := connectOffersTestServer(t, gw, false)
	tools, err := ro.ListTools(ctx, &mcpsdk.ListToolsParams{})
	if err != nil {
		t.Fatalf("ListTools: %v", err)
	}
	names := map[string]*mcpsdk.Tool{}
	for _, tool := range tools.Tools {
		names[tool.Name] = tool
	}
	for _, r := range []string{"list_auctions", "get_auction", "list_my_bids"} {
		if names[r] == nil || names[r].Annotations == nil || !names[r].Annotations.ReadOnlyHint {
			t.Fatalf("read-only server must expose %s as read-only", r)
		}
	}
	if names["place_bid"] != nil {
		t.Fatal("read-only server must not expose place_bid")
	}
	ok := func(sess *mcpsdk.ClientSession, name string, args map[string]any) bool {
		t.Helper()
		r, err := sess.CallTool(ctx, &mcpsdk.CallToolParams{Name: name, Arguments: args})
		return err == nil && !r.IsError
	}
	if !ok(ro, "list_auctions", map[string]any{"page": 1}) || !ok(ro, "list_my_bids", map[string]any{}) {
		t.Fatal("read tools failed")
	}
	if !ok(ro, "get_auction", map[string]any{"id_or_url": "https://olx.ba/artikal/55"}) {
		t.Fatal("get_auction by URL failed")
	}
	if ok(ro, "get_auction", map[string]any{}) {
		t.Fatal("get_auction without an ID must fail")
	}

	rw := connectOffersTestServer(t, gw, true)
	tools, err = rw.ListTools(ctx, &mcpsdk.ListToolsParams{})
	if err != nil {
		t.Fatalf("ListTools rw: %v", err)
	}
	var place *mcpsdk.Tool
	for _, tool := range tools.Tools {
		if tool.Name == "place_bid" {
			place = tool
		}
	}
	if place == nil || place.Annotations == nil || place.Annotations.ReadOnlyHint {
		t.Fatalf("write server must expose place_bid as a write tool: %+v", place)
	}

	if ok(rw, "place_bid", map[string]any{"listing_id": 55, "amount": 130}) {
		t.Fatal("place_bid without confirm must fail")
	}
	if ok(rw, "place_bid", map[string]any{"listing_id": 55, "amount": -1, "confirm": true}) {
		t.Fatal("place_bid with negative amount must fail")
	}
	if ok(rw, "place_bid", map[string]any{"listing_id": 55, "amount": 121, "confirm": true}) {
		t.Fatal("place_bid below the minimum next bid must fail")
	}
	if ok(rw, "place_bid", map[string]any{"listing_id": 56, "amount": 500, "confirm": true}) {
		t.Fatal("place_bid on an ended auction must fail")
	}
	if ok(rw, "place_bid", map[string]any{"listing_id": 57, "amount": 500, "confirm": true}) {
		t.Fatal("place_bid on a listing not confirmed as an auction must fail")
	}
	if bids.Load() != 0 {
		t.Fatalf("refused bids must not reach the API, got %d", bids.Load())
	}
	if !ok(rw, "place_bid", map[string]any{"listing_id": 55, "amount": 125, "confirm": true}) {
		t.Fatal("place_bid with confirm=true at the minimum failed")
	}
	if bids.Load() != 1 {
		t.Fatalf("want 1 bid, got %d", bids.Load())
	}

	f, err := os.Open(filepath.Join(cfgDir, "audit.jsonl"))
	if err != nil {
		t.Fatalf("open audit.jsonl: %v", err)
	}
	defer f.Close()
	var outcomes []string
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		var e AuditEntry
		if err := json.Unmarshal(sc.Bytes(), &e); err != nil {
			t.Fatalf("decode audit: %v", err)
		}
		if e.Tool != "place_bid" {
			continue
		}
		if e.Target == "" || e.ListingID == 0 {
			t.Fatalf("audit entry must name the listing: %+v", e)
		}
		outcomes = append(outcomes, e.Outcome)
	}
	want := []string{"denied_confirm", "error", "denied_state", "denied_state", "denied_state", "success"}
	if len(outcomes) != len(want) {
		t.Fatalf("audit outcomes = %v, want %v", outcomes, want)
	}
	for i := range want {
		if outcomes[i] != want[i] {
			t.Fatalf("audit outcomes = %v, want %v", outcomes, want)
		}
	}
}
