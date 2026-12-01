package mcp

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/mustafaGlobal/pik-mcp/internal/adapter/out/pik"
	"github.com/mustafaGlobal/pik-mcp/internal/core/domain"
	"github.com/mustafaGlobal/pik-mcp/internal/core/port"
)

func TestMCPWatchToolsLifecycleAndDealBenchmark(t *testing.T) {
	t.Setenv("PIK_CONFIG_DIR", t.TempDir())

	var dropPrice atomic.Bool
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/categories" {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{{"id": 18, "name": "Automobili"}},
			})
			return
		}
		if r.URL.Path == "/cities" {
			_ = json.NewEncoder(w).Encode(map[string]any{"data": []any{}})
			return
		}
		if r.URL.Path == "/country-states" {
			_ = json.NewEncoder(w).Encode(map[string]any{"data": []any{}})
			return
		}
		if r.URL.Path == "/categories/18/brands" {
			_ = json.NewEncoder(w).Encode(map[string]any{"data": []map[string]any{{"id": 1, "name": "VW"}}})
			return
		}
		if r.URL.Path == "/search" {
			q := r.URL.Query()
			// Peer benchmark query (no price_to, has brands/models)
			if q.Get("price_to") == "" && q.Get("brands") == "1" {
				_ = json.NewEncoder(w).Encode(map[string]any{
					"data": []map[string]any{
						{"id": 101, "title": "Golf 7", "price": 20000, "available": true, "status": "active", "category_id": 18, "brand_id": 1, "model_id": 2},
						{"id": 102, "title": "Golf 7", "price": 20000, "available": true, "status": "active", "category_id": 18, "brand_id": 1, "model_id": 2},
						{"id": 103, "title": "Golf 7", "price": 20000, "available": true, "status": "active", "category_id": 18, "brand_id": 1, "model_id": 2},
					},
					"meta": map[string]any{"total": 3, "last_page": 1, "current_page": 1, "per_page": 100},
				})
				return
			}
			price := 15000.0
			if dropPrice.Load() {
				price = 13500.0
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{
					{"id": 10, "title": "Golf 7 1.6 TDI", "price": price, "available": true, "status": "active", "category_id": 18, "brand_id": 1, "model_id": 2},
				},
				"meta": map[string]any{"total": 1, "last_page": 1, "current_page": 1, "per_page": 100},
			})
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer api.Close()

	gw := pik.NewClientWithOptions(port.HTTPOptions{
		BaseURL:     api.URL,
		NoCache:     true,
		RPS:         100,
		Concurrency: 4,
		MaxRetries:  0,
	})
	srv := NewServer(gw)
	ctx := context.Background()
	st, ct := mcpsdk.NewInMemoryTransports()
	ss, err := srv.Connect(ctx, st, nil)
	if err != nil {
		t.Fatalf("server connect: %v", err)
	}
	defer ss.Close()

	client := mcpsdk.NewClient(&mcpsdk.Implementation{Name: "watch-test", Version: "1.0.0"}, nil)
	cs, err := client.Connect(ctx, ct, nil)
	if err != nil {
		t.Fatalf("client connect: %v", err)
	}
	defer cs.Close()

	// 1. Add watch with structured query + min_discount=20
	addRes, err := cs.CallTool(ctx, &mcpsdk.CallToolParams{
		Name: "watch_add",
		Arguments: map[string]any{
			"name":         "golf-watch",
			"keyword":      "golf 7",
			"category_id":  18,
			"price_to":     19000,
			"min_discount": 20,
		},
	})
	if err != nil || addRes.IsError {
		t.Fatalf("watch_add: err=%v res=%+v", err, addRes)
	}
	var addedInfo domain.WatchInfo
	if err := json.Unmarshal([]byte(assertToolText(t, addRes)), &addedInfo); err != nil {
		t.Fatalf("decode watch_add: %v", err)
	}
	if addedInfo.Name != "golf-watch" || addedInfo.MinDiscount != 20 {
		t.Fatalf("unexpected watch_add info: %+v", addedInfo)
	}

	// 2. Add second watch via CLI-style search string
	addRes2, err := cs.CallTool(ctx, &mcpsdk.CallToolParams{
		Name: "watch_add",
		Arguments: map[string]any{
			"name":   "cli-style",
			"search": `"golf 7" -c 18 --price-to 18000`,
		},
	})
	if err != nil || addRes2.IsError {
		t.Fatalf("watch_add cli-style: err=%v res=%+v", err, addRes2)
	}

	// 3. watch_run on single watch -> 1 new + flagged as deal (15000 vs 20000 = 25% off >= 20%)
	runRes, err := cs.CallTool(ctx, &mcpsdk.CallToolParams{
		Name:      "watch_run",
		Arguments: map[string]any{"name": "golf-watch"},
	})
	if err != nil || runRes.IsError {
		t.Fatalf("watch_run: err=%v res=%+v", err, runRes)
	}
	var runDoc domain.WatchRunResult
	if err := json.Unmarshal([]byte(assertToolText(t, runRes)), &runDoc); err != nil {
		t.Fatalf("decode watch_run: %v", err)
	}
	if runDoc.NewCount != 1 || runDoc.DealCount != 1 || len(runDoc.Events) != 1 || !runDoc.Events[0].IsDeal {
		t.Fatalf("unexpected watch_run result: %+v", runDoc)
	}

	// 4. Price drop + watch_run all=true
	dropPrice.Store(true)
	runAllRes, err := cs.CallTool(ctx, &mcpsdk.CallToolParams{
		Name:      "watch_run",
		Arguments: map[string]any{"all": true},
	})
	if err != nil || runAllRes.IsError {
		t.Fatalf("watch_run all: err=%v res=%+v", err, runAllRes)
	}
	var allDoc domain.WatchRunAllResult
	if err := json.Unmarshal([]byte(assertToolText(t, runAllRes)), &allDoc); err != nil {
		t.Fatalf("decode watch_run all: %v", err)
	}
	if len(allDoc.Watches) != 2 || len(allDoc.Events) != 2 {
		t.Fatalf("expected 2 watches and 2 events (1 price_changed + 1 new), got %+v", allDoc)
	}

	// 5. watch_list with name inspects unseen events
	listRes, err := cs.CallTool(ctx, &mcpsdk.CallToolParams{
		Name:      "watch_list",
		Arguments: map[string]any{"name": "golf-watch"},
	})
	if err != nil || listRes.IsError {
		t.Fatalf("watch_list: err=%v res=%+v", err, listRes)
	}
	var listDoc watchListOutput
	if err := json.Unmarshal([]byte(assertToolText(t, listRes)), &listDoc); err != nil {
		t.Fatalf("decode watch_list: %v", err)
	}
	if len(listDoc.Watches) != 1 || len(listDoc.UnseenEvents) != 2 {
		t.Fatalf("expected 1 watch with 2 unseen events (new + price_changed), got %+v", listDoc)
	}

	// 6. watch_remove
	rmRes, err := cs.CallTool(ctx, &mcpsdk.CallToolParams{
		Name:      "watch_remove",
		Arguments: map[string]any{"name": "cli-style"},
	})
	if err != nil || rmRes.IsError {
		t.Fatalf("watch_remove: err=%v res=%+v", err, rmRes)
	}
	if !strings.Contains(assertToolText(t, rmRes), "cli-style") {
		t.Errorf("watch_remove output = %s", assertToolText(t, rmRes))
	}
}

func TestMCPWatchUpdatePreservesStateHistoryAndValidatesWebhooks(t *testing.T) {
	t.Setenv("PIK_CONFIG_DIR", t.TempDir())

	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/categories":
			_ = json.NewEncoder(w).Encode(map[string]any{"data": []map[string]any{{"id": 18, "name": "Automobili"}}})
		case "/cities", "/country-states":
			_ = json.NewEncoder(w).Encode(map[string]any{"data": []any{}})
		case "/search":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{
					{"id": 501, "title": "Golf 7 2.0 TDI", "price": 16500, "available": true, "status": "active", "category_id": 18},
				},
				"meta": map[string]any{"total": 1, "last_page": 1, "current_page": 1, "per_page": 100},
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer api.Close()

	gw := pik.NewClientWithOptions(port.HTTPOptions{
		BaseURL:     api.URL,
		NoCache:     true,
		RPS:         100,
		Concurrency: 4,
		MaxRetries:  0,
	})
	srv := NewServer(gw)
	ctx := context.Background()
	st, ct := mcpsdk.NewInMemoryTransports()
	ss, err := srv.Connect(ctx, st, nil)
	if err != nil {
		t.Fatalf("server connect: %v", err)
	}
	defer ss.Close()

	client := mcpsdk.NewClient(&mcpsdk.Implementation{Name: "watch-update-test", Version: "1.0.0"}, nil)
	cs, err := client.Connect(ctx, ct, nil)
	if err != nil {
		t.Fatalf("client connect: %v", err)
	}
	defer cs.Close()

	// 1. SSRF webhook URLs are rejected on watch_add.
	for _, badURL := range []string{
		"http://127.0.0.1:8080/hook",
		"https://169.254.169.254/latest/meta-data/",
		"https://localhost/alerts",
		"https://10.0.0.5/alerts",
		"http://ntfy.sh/cleartext",
	} {
		badRes, err := cs.CallTool(ctx, &mcpsdk.CallToolParams{
			Name: "watch_add",
			Arguments: map[string]any{
				"name":     "bad-hook",
				"keyword":  "golf",
				"webhooks": []string{badURL},
			},
		})
		if err == nil && (badRes == nil || !badRes.IsError) {
			t.Fatalf("expected watch_add to reject SSRF/insecure webhook %q", badURL)
		}
	}

	// 2. Add watch and run once to populate seen listings, unseen events, and price history.
	addRes, err := cs.CallTool(ctx, &mcpsdk.CallToolParams{
		Name: "watch_add",
		Arguments: map[string]any{
			"name":           "golf-edit",
			"keyword":        "golf 7",
			"category_id":    18,
			"price_to":       19000,
			"max_pages":      5,
			"min_discount":   10,
			"webhook_format": "ntfy",
		},
	})
	if err != nil || addRes.IsError {
		t.Fatalf("watch_add: err=%v res=%+v", err, addRes)
	}

	runRes, err := cs.CallTool(ctx, &mcpsdk.CallToolParams{
		Name:      "watch_run",
		Arguments: map[string]any{"name": "golf-edit"},
	})
	if err != nil || runRes.IsError {
		t.Fatalf("watch_run: err=%v res=%+v", err, runRes)
	}

	// 3. Reject SSRF webhook on watch_update.
	badUpd, err := cs.CallTool(ctx, &mcpsdk.CallToolParams{
		Name: "watch_update",
		Arguments: map[string]any{
			"name":     "golf-edit",
			"webhooks": []string{"https://[::1]/hook"},
		},
	})
	if err == nil && (badUpd == nil || !badUpd.IsError) {
		t.Fatalf("expected watch_update to reject loopback IPv6 webhook")
	}

	// 4. Update filters, max_pages, min_discount, and valid HTTPS webhook in place.
	updRes, err := cs.CallTool(ctx, &mcpsdk.CallToolParams{
		Name: "watch_update",
		Arguments: map[string]any{
			"name":           "golf-edit",
			"price_to":       17500,
			"max_pages":      15,
			"min_discount":   20,
			"webhooks":       []string{"https://ntfy.sh/pik-golf-alerts"},
			"webhook_format": "ntfy",
		},
	})
	if err != nil || updRes.IsError {
		t.Fatalf("watch_update: err=%v res=%+v", err, updRes)
	}
	var info domain.WatchInfo
	if err := json.Unmarshal([]byte(assertToolText(t, updRes)), &info); err != nil {
		t.Fatalf("decode watch_update: %v", err)
	}
	if info.Query == nil || info.Query.Keyword != "golf 7" || len(info.Query.CategoryIDs) != 1 || info.Query.CategoryIDs[0] != 18 {
		t.Fatalf("expected untouched filters preserved, got %+v", info.Query)
	}
	if info.Query.PriceTo == nil || *info.Query.PriceTo != 17500 || info.Query.MaxPages != 15 {
		t.Fatalf("expected updated price_to=17500 and max_pages=15, got %+v", info.Query)
	}
	if info.MinDiscount != 20 {
		t.Fatalf("expected min_discount=20, got %v", info.MinDiscount)
	}
	if len(info.Webhooks) != 1 || info.Webhooks[0] != "https://ntfy.sh/pik-golf-alerts" || info.WebhookFormat != "ntfy" {
		t.Fatalf("expected updated webhook config, got hooks=%v fmt=%q", info.Webhooks, info.WebhookFormat)
	}
	if info.Listings != 1 || info.UnseenCount != 1 || info.LastRun == "" {
		t.Fatalf("expected seen listings, unseen events, and last_run preserved, got %+v", info)
	}

	// 5. Verify price history is still intact after watch_update.
	histRes, err := cs.CallTool(ctx, &mcpsdk.CallToolParams{
		Name:      "watch_history",
		Arguments: map[string]any{"listing_id": 501},
	})
	if err != nil || histRes.IsError {
		t.Fatalf("watch_history: err=%v res=%+v", err, histRes)
	}
	var lh domain.ListingPriceHistory
	if err := json.Unmarshal([]byte(assertToolText(t, histRes)), &lh); err != nil {
		t.Fatalf("decode watch_history: %v", err)
	}
	if len(lh.Points) != 1 || lh.Points[0].Price != 16500 {
		t.Fatalf("expected price history preserved after watch_update, got %+v", lh)
	}

	// 6. Clear webhooks with empty array while keeping everything else.
	clearRes, err := cs.CallTool(ctx, &mcpsdk.CallToolParams{
		Name: "watch_update",
		Arguments: map[string]any{
			"name":     "golf-edit",
			"webhooks": []string{},
		},
	})
	if err != nil || clearRes.IsError {
		t.Fatalf("watch_update clear webhooks: err=%v res=%+v", err, clearRes)
	}
	var clearedInfo domain.WatchInfo
	if err := json.Unmarshal([]byte(assertToolText(t, clearRes)), &clearedInfo); err != nil {
		t.Fatalf("decode clear webhooks: %v", err)
	}
	if len(clearedInfo.Webhooks) != 0 || clearedInfo.Listings != 1 || clearedInfo.MinDiscount != 20 {
		t.Fatalf("expected webhooks cleared and other fields preserved, got %+v", clearedInfo)
	}

	// 7. Reject update with no fields and missing watch.
	noFieldRes, err := cs.CallTool(ctx, &mcpsdk.CallToolParams{
		Name:      "watch_update",
		Arguments: map[string]any{"name": "golf-edit"},
	})
	if err == nil && (noFieldRes == nil || !noFieldRes.IsError) {
		t.Fatalf("expected error when no update fields are passed")
	}
	missingRes, err := cs.CallTool(ctx, &mcpsdk.CallToolParams{
		Name:      "watch_update",
		Arguments: map[string]any{"name": "does-not-exist", "max_pages": 5},
	})
	if err == nil && (missingRes == nil || !missingRes.IsError) {
		t.Fatalf("expected error when updating unknown watch")
	}
}

func TestMCPWatchUpdateMultiUserIsolation(t *testing.T) {
	cfgDir := t.TempDir()
	t.Setenv("PIK_CONFIG_DIR", cfgDir)

	srv := NewServer(&stubGateway{})
	srv.AddReceivingMiddleware(func(next mcpsdk.MethodHandler) mcpsdk.MethodHandler {
		return func(ctx context.Context, method string, req mcpsdk.Request) (mcpsdk.Result, error) {
			if ss, ok := req.GetSession().(*mcpsdk.ServerSession); ok && ss != nil {
				if ip := ss.InitializeParams(); ip != nil && ip.ClientInfo != nil {
					switch ip.ClientInfo.Name {
					case "alice":
						ctx = port.WithRequestAuth(ctx, port.RequestAuth{Strict: true, UserID: "pik-101"})
					case "bob":
						ctx = port.WithRequestAuth(ctx, port.RequestAuth{Strict: true, UserID: "pik-202"})
					}
				}
			}
			return next(ctx, method, req)
		}
	})

	ctx := context.Background()
	connectAs := func(name string) (*mcpsdk.ClientSession, func()) {
		st, ct := mcpsdk.NewInMemoryTransports()
		ss, err := srv.Connect(ctx, st, nil)
		if err != nil {
			t.Fatalf("server connect %s: %v", name, err)
		}
		client := mcpsdk.NewClient(&mcpsdk.Implementation{Name: name, Version: "1.0.0"}, nil)
		cs, err := client.Connect(ctx, ct, nil)
		if err != nil {
			ss.Close()
			t.Fatalf("client connect %s: %v", name, err)
		}
		return cs, func() {
			cs.Close()
			ss.Close()
		}
	}

	alice, cleanupAlice := connectAs("alice")
	defer cleanupAlice()
	bob, cleanupBob := connectAs("bob")
	defer cleanupBob()

	// Both users create a watch with the same name "cars".
	for _, tc := range []struct {
		cs      *mcpsdk.ClientSession
		priceTo int
	}{
		{alice, 10000},
		{bob, 25000},
	} {
		res, err := tc.cs.CallTool(ctx, &mcpsdk.CallToolParams{
			Name: "watch_add",
			Arguments: map[string]any{
				"name":     "cars",
				"keyword":  "golf",
				"price_to": tc.priceTo,
			},
		})
		if err != nil || res.IsError {
			t.Fatalf("watch_add failed: err=%v res=%+v", err, res)
		}
	}

	// Alice updates her "cars" watch.
	updRes, err := alice.CallTool(ctx, &mcpsdk.CallToolParams{
		Name: "watch_update",
		Arguments: map[string]any{
			"name":         "cars",
			"price_to":     12000,
			"min_discount": 15,
		},
	})
	if err != nil || updRes.IsError {
		t.Fatalf("alice watch_update failed: err=%v res=%+v", err, updRes)
	}

	// Verify per-user files exist under <cfgDir>/users/<user-id>/watches.json.
	for _, uid := range []string{"pik-101", "pik-202"} {
		p := filepath.Join(cfgDir, "users", uid, "watches.json")
		if _, err := os.Stat(p); err != nil {
			t.Fatalf("expected per-user watches.json at %s: %v", p, err)
		}
	}

	// Verify Bob's watch was NOT affected by Alice's update.
	bobList, err := bob.CallTool(ctx, &mcpsdk.CallToolParams{
		Name:      "watch_list",
		Arguments: map[string]any{"name": "cars"},
	})
	if err != nil || bobList.IsError {
		t.Fatalf("bob watch_list: err=%v res=%+v", err, bobList)
	}
	var bobDoc watchListOutput
	if err := json.Unmarshal([]byte(assertToolText(t, bobList)), &bobDoc); err != nil {
		t.Fatalf("decode bob watch_list: %v", err)
	}
	if len(bobDoc.Watches) != 1 || bobDoc.Watches[0].Query == nil || *bobDoc.Watches[0].Query.PriceTo != 25000 || bobDoc.Watches[0].MinDiscount != 0 {
		t.Fatalf("bob's watch was unexpectedly modified: %+v", bobDoc.Watches)
	}
}
