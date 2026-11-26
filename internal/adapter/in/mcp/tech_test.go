package mcp

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/mustafaGlobal/pik-mcp/internal/adapter/out/pik"
	"github.com/mustafaGlobal/pik-mcp/internal/core/port"
)

func TestMCPSearchAndDealsTechFilters(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("PIK_CONFIG_DIR", t.TempDir())

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/search":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{
					{"id": 1, "title": `Lenovo ThinkPad T14 i5-1135G7 16GB DDR4 512GB NVMe 14" FHD`, "category_id": 39, "price": 500, "available": true, "status": "active"},
					{"id": 2, "title": `Lenovo ThinkPad T14 i5-1135G7 16GB DDR4 512GB NVMe 14" FHD`, "category_id": 39, "price": 800, "available": true, "status": "active"},
					{"id": 3, "title": `Lenovo ThinkPad T14 i5-1135G7 16GB DDR4 512GB NVMe 14" FHD`, "category_id": 39, "price": 850, "available": true, "status": "active"},
					{"id": 4, "title": `Lenovo ThinkPad T14 i5-1135G7 16GB DDR4 512GB NVMe 14" FHD`, "category_id": 39, "price": 900, "available": true, "status": "active"},
					{"id": 5, "title": `Lenovo ThinkPad T480 i5-8350U 8GB DDR4 256GB SSD 14"`, "category_id": 39, "price": 300, "available": true, "status": "active"},
				},
				"meta": map[string]any{"total": 5, "last_page": 1, "current_page": 1, "per_page": 40},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/categories":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{{"id": 39, "name": "Laptopi"}},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/cities":
			_ = json.NewEncoder(w).Encode(map[string]any{"data": []any{}})
		case r.Method == http.MethodGet && r.URL.Path == "/countries":
			_ = json.NewEncoder(w).Encode(map[string]any{"data": []any{}})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	gw := pik.NewClientWithOptions(port.HTTPOptions{
		BaseURL:     srv.URL,
		NoCache:     true,
		RPS:         100,
		Concurrency: 4,
		MaxRetries:  0,
	})
	mcpSrv := NewServer(gw)
	ctx := context.Background()
	st, ct := mcpsdk.NewInMemoryTransports()
	ss, err := mcpSrv.Connect(ctx, st, nil)
	if err != nil {
		t.Fatalf("server connect: %v", err)
	}
	defer ss.Close()
	cs, err := mcpsdk.NewClient(&mcpsdk.Implementation{Name: "tech-test", Version: "1.0.0"}, nil).Connect(ctx, ct, nil)
	if err != nil {
		t.Fatalf("client connect: %v", err)
	}
	defer cs.Close()

	// 1. search_listings with tech filters
	res, err := cs.CallTool(ctx, &mcpsdk.CallToolParams{
		Name: "search_listings",
		Arguments: map[string]any{
			"category_id": 39,
			"min_ram_gb":  16,
			"min_ssd_gb":  512,
			"cpu":         "i5",
			"min_cpu_gen": 11,
			"ram_type":    "ddr4",
			"dedupe":      false,
		},
	})
	if err != nil {
		t.Fatalf("CallTool search_listings: %v", err)
	}
	if res.IsError {
		t.Fatalf("search_listings error: %s", assertToolText(t, res))
	}
	var searchOut struct {
		Items []struct {
			ID   int `json:"id"`
			Tech struct {
				CPUModel string `json:"cpu_model"`
				RAMGB    int    `json:"ram_gb"`
				SSDGB    int    `json:"ssd_gb"`
			} `json:"tech"`
		} `json:"items"`
	}
	if err := json.Unmarshal([]byte(assertToolText(t, res)), &searchOut); err != nil {
		t.Fatalf("unmarshal search output: %v", err)
	}
	if len(searchOut.Items) != 4 {
		t.Fatalf("expected 4 matching items, got %d", len(searchOut.Items))
	}
	if searchOut.Items[0].Tech.CPUModel != "i5-1135G7" || searchOut.Items[0].Tech.RAMGB != 16 || searchOut.Items[0].Tech.SSDGB != 512 {
		t.Errorf("unexpected tech block: %+v", searchOut.Items[0].Tech)
	}

	// 2. find_deals with tech filters
	dealsRes, err := cs.CallTool(ctx, &mcpsdk.CallToolParams{
		Name: "find_deals",
		Arguments: map[string]any{
			"category_id":    39,
			"min_ram_gb":     16,
			"min_ssd_gb":     512,
			"cpu":            "i5",
			"min_cpu_gen":    11,
			"ram_type":       "ddr4",
			"min_discount":   15,
			"verify_details": false,
		},
	})
	if err != nil {
		t.Fatalf("CallTool find_deals: %v", err)
	}
	if dealsRes.IsError {
		t.Fatalf("find_deals error: %s", assertToolText(t, dealsRes))
	}
	var dealsOut struct {
		Items []struct {
			ID int `json:"id"`
		} `json:"items"`
	}
	if err := json.Unmarshal([]byte(assertToolText(t, dealsRes)), &dealsOut); err != nil {
		t.Fatalf("unmarshal deals output: %v", err)
	}
	if len(dealsOut.Items) != 1 || dealsOut.Items[0].ID != 1 {
		t.Fatalf("expected deal ID 1 only (ID 5 filtered out by min_ram_gb/min_cpu_gen), got %+v", dealsOut.Items)
	}
}
