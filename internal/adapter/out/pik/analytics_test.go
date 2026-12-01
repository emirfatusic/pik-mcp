package pik

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/mustafaGlobal/pik-mcp/internal/core/domain"
	"github.com/mustafaGlobal/pik-mcp/internal/core/port"
)

func TestListingAnalyticsAndCreditTransactions(t *testing.T) {
	t.Setenv("PIK_CONFIG_DIR", t.TempDir())
	t.Setenv("PIK_TOKEN", "tok-analytics")

	var authFail atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if authFail.Load() || r.Header.Get("Authorization") != "Bearer tok-analytics" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/listings/79571154/analytics":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"views": []map[string]any{
					{"date": "30.11.2026", "count": 0, "sponsored": 0},
					{"date": "01.12.2026", "count": "15", "sponsored": "3"},
				},
				"platforms": map[string]any{
					"labels": []string{"Web (75%)", "Android (25%)"},
					"data":   []any{"12", 4},
				},
				"sources": map[string]any{
					"labels": []string{"Pretraga (100%)"},
					"data":   []string{"16"},
				},
				"keywords": []map[string]any{
					{"keyword": "lenovo laptop", "count": "2"},
				},
				"pages": []map[string]any{
					{"page": "1", "count": "5"},
				},
				"live": map[string]any{"now": 2, "today": "7"},
			})
		case "/credit-logs":
			listingID := 79571154
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{
					{
						"id":         98725722,
						"type":       "buying",
						"listing_id": nil,
						"title":      "Bonus za koristenje OLX brze dostave #3393040",
						"amount":     20,
						"created_at": 1779529200,
					},
					{
						"id":         98725723,
						"type":       "sponsorship",
						"listing_id": listingID,
						"title":      "Izdvajanje oglasa",
						"amount":     -15.5,
						"created_at": 1779529900,
					},
				},
				"meta": map[string]any{"current_page": 1, "last_page": 2, "per_page": 15, "total": 20},
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	client := newSellerTestClient(srv.URL, t.TempDir(), true)
	ctx := context.Background()

	stats, err := client.ListingAnalytics(ctx, 79571154)
	if err != nil {
		t.Fatalf("ListingAnalytics: %v", err)
	}
	if stats.SchemaVersion != domain.SchemaVersion || stats.TotalViews != 15 || stats.TotalSponsoredViews != 3 {
		t.Fatalf("unexpected stats totals: %+v", stats)
	}
	if stats.Live.Now != 2 || stats.Live.Today != 7 {
		t.Fatalf("unexpected live stats: %+v", stats.Live)
	}
	if len(stats.Platforms) != 2 || stats.Platforms[0].Count != 12 || stats.Platforms[1].Count != 4 {
		t.Fatalf("unexpected platforms: %+v", stats.Platforms)
	}
	if len(stats.Keywords) != 1 || stats.Keywords[0].Keyword != "lenovo laptop" || stats.Keywords[0].Count != 2 {
		t.Fatalf("unexpected keywords: %+v", stats.Keywords)
	}
	if len(stats.Pages) != 1 || stats.Pages[0].Page != 1 || stats.Pages[0].Count != 5 {
		t.Fatalf("unexpected pages: %+v", stats.Pages)
	}

	txs, err := client.CreditTransactions(ctx, 1)
	if err != nil {
		t.Fatalf("CreditTransactions: %v", err)
	}
	if txs.SchemaVersion != domain.SchemaVersion || txs.Total != 20 || txs.LastPage != 2 || len(txs.Transactions) != 2 {
		t.Fatalf("unexpected credit transactions: %+v", txs)
	}
	if txs.Transactions[0].Amount != 20 || txs.Transactions[1].Amount != -15.5 || txs.Transactions[1].ListingID == nil || *txs.Transactions[1].ListingID != 79571154 {
		t.Fatalf("unexpected transaction items: %+v", txs.Transactions)
	}

	// Validation & 401
	if _, err := client.ListingAnalytics(ctx, 0); err == nil {
		t.Fatal("expected error for ListingAnalytics(0)")
	}
	authFail.Store(true)
	if _, err := client.ListingAnalytics(ctx, 79571154); !errors.Is(err, port.ErrUnauthorized) {
		t.Fatalf("expected ErrUnauthorized on 401, got %v", err)
	}
	if _, err := client.CreditTransactions(ctx, 1); !errors.Is(err, port.ErrUnauthorized) {
		t.Fatalf("expected ErrUnauthorized on 401, got %v", err)
	}
}
