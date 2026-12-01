package mcp

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/mustafaGlobal/pik-mcp/internal/adapter/out/pik"
	"github.com/mustafaGlobal/pik-mcp/internal/core/domain"
	"github.com/mustafaGlobal/pik-mcp/internal/core/port"
)

func TestMCPAnalyticsAndCreditTransactions(t *testing.T) {
	t.Setenv("PIK_CONFIG_DIR", t.TempDir())
	t.Setenv("PIK_TOKEN", "tok-mcp-analytics")

	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tok-mcp-analytics" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/listings/79571154/analytics":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"views":     []map[string]any{{"date": "01.12.2026", "count": "15", "sponsored": 2}},
				"platforms": map[string]any{"labels": []string{"Web"}, "data": []string{"15"}},
				"sources":   map[string]any{"labels": []string{"Pretraga"}, "data": []string{"15"}},
				"keywords":  []map[string]any{{"keyword": "lenovo", "count": "4"}},
				"live":      map[string]any{"now": 1, "today": 5},
			})
		case "/credit-logs":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{
					{"id": 98725722, "type": "buying", "title": "Bonus dostave", "amount": 20, "created_at": 1779529200},
				},
				"meta": map[string]any{"current_page": 1, "last_page": 1, "per_page": 15, "total": 1},
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer api.Close()

	gw := pik.NewClientWithOptions(port.HTTPOptions{
		BaseURL:     api.URL,
		CacheDir:    t.TempDir(),
		NoCache:     true,
		RPS:         100,
		Concurrency: 4,
	})

	ctx := context.Background()
	srv := NewServerWithOptions(gw, ServerOptions{EnableWrites: false})
	ct, st := mcpsdk.NewInMemoryTransports()
	if _, err := srv.Connect(ctx, st, nil); err != nil {
		t.Fatalf("connect server: %v", err)
	}
	client := mcpsdk.NewClient(&mcpsdk.Implementation{Name: "test", Version: "1.0"}, nil)
	sess, err := client.Connect(ctx, ct, nil)
	if err != nil {
		t.Fatalf("connect client: %v", err)
	}
	defer sess.Close()

	res, err := sess.CallTool(ctx, &mcpsdk.CallToolParams{
		Name:      "get_listing_stats",
		Arguments: map[string]any{"listing_id": 79571154},
	})
	if err != nil || res.IsError {
		t.Fatalf("get_listing_stats failed: err=%v res=%+v", err, res)
	}
	var stats domain.ListingAnalytics
	if err := json.Unmarshal([]byte(assertToolText(t, res)), &stats); err != nil {
		t.Fatalf("decode ListingAnalytics: %v", err)
	}
	if stats.SchemaVersion != domain.SchemaVersion || stats.TotalViews != 15 || stats.TotalSponsoredViews != 2 {
		t.Fatalf("unexpected ListingAnalytics: %+v", stats)
	}

	res, err = sess.CallTool(ctx, &mcpsdk.CallToolParams{
		Name:      "list_credit_transactions",
		Arguments: map[string]any{"page": 1},
	})
	if err != nil || res.IsError {
		t.Fatalf("list_credit_transactions failed: err=%v res=%+v", err, res)
	}
	var txs domain.CreditTransactionsPage
	if err := json.Unmarshal([]byte(assertToolText(t, res)), &txs); err != nil {
		t.Fatalf("decode CreditTransactionsPage: %v", err)
	}
	if txs.SchemaVersion != domain.SchemaVersion || len(txs.Transactions) != 1 || txs.Transactions[0].Amount != 20 {
		t.Fatalf("unexpected CreditTransactionsPage: %+v", txs)
	}
}
