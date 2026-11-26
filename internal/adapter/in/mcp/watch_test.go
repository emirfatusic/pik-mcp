package mcp

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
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
