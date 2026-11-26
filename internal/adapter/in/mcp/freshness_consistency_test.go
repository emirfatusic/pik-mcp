package mcp

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mustafaGlobal/pik-mcp/internal/adapter/out/pik"
	"github.com/mustafaGlobal/pik-mcp/internal/core/domain"
	"github.com/mustafaGlobal/pik-mcp/internal/core/port"
)

func TestMCPPriceChangeBypassCacheAndSearchDetailConsistency(t *testing.T) {
	var detailCalls atomic.Int32
	var listingPrice atomic.Int32
	listingPrice.Store(350)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/search":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{
					{
						"id":            81288014,
						"title":         "Xiaomi 13T Pro 512GB telefon",
						"category_id":   31,
						"price":         350,
						"display_price": "350 KM",
						"show_price":    true,
						"date":          1795033331,
						"available":     true,
						"status":        "active",
					},
				},
				"meta": map[string]any{"total": 1, "last_page": 1, "current_page": 1, "per_page": 20},
			})
		case "/listings/81288014":
			detailCalls.Add(1)
			p := listingPrice.Load()
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":            81288014,
				"title":         "Xiaomi 13T Pro 512GB telefon",
				"category_id":   31,
				"price":         p,
				"display_price": map[int32]string{350: "350 KM", 360: "360 KM"}[p],
				"show_price":    true,
				"available":     true,
				"status":        "active",
				"created_at":    1795033331,
				"date":          1795033331,
				"additional":    map[string]any{"created_at": 1795033332, "updated_at": 1795373323},
				"price_history": []map[string]any{{"price": 350, "created_at": 1795373323}},
			})
		case "/categories/31/attributes", "/categories/31/brands":
			_ = json.NewEncoder(w).Encode(map[string]any{"data": []any{}})
		case "/cities":
			_ = json.NewEncoder(w).Encode(map[string]any{"data": []any{}})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	// Enable disk cache (15m TTL) to verify MCP fresh=true bypasses stale cache.
	gw := pik.NewClientWithOptions(port.HTTPOptions{
		BaseURL:     srv.URL,
		CacheDir:    t.TempDir(),
		CacheTTL:    15 * time.Minute,
		RPS:         100,
		Concurrency: 4,
		MaxRetries:  0,
	})

	doc1, err := runMCPGetListing(context.Background(), gw, listingArgs{ID: 81288014})
	if err != nil {
		t.Fatalf("first get_listing: %v", err)
	}
	if doc1.Price.Amount != 350 || doc1.FetchedAt == nil || doc1.Price.PriceUpdatedAt == nil {
		t.Fatalf("unexpected first detail doc: %+v", doc1)
	}
	if doc1.URL != "https://olx.ba/artikal/81288014" || !doc1.VerifiedActive {
		t.Fatalf("unexpected url/verified_active: %s %v", doc1.URL, doc1.VerifiedActive)
	}

	// Seller raises price from 350 -> 360 KM; next get_listing must see 360 KM immediately.
	listingPrice.Store(360)
	doc2, err := runMCPGetListing(context.Background(), gw, listingArgs{ID: 81288014})
	if err != nil {
		t.Fatalf("second get_listing: %v", err)
	}
	if doc2.Price.Amount != 360 || detailCalls.Load() != 2 {
		t.Fatalf("expected live price 360 after change (calls=%d), got %v", detailCalls.Load(), doc2.Price.Amount)
	}
	if doc2.FromCache == nil || *doc2.FromCache {
		t.Errorf("expected FromCache=false on live get_listing, got %v", doc2.FromCache)
	}

	// search_listings with verify_details=true must detect 350 (search) -> 360 (detail) discrepancy.
	sdoc, err := runMCPSearch(context.Background(), gw, searchArgs{
		Keyword:       "Xiaomi 13T Pro",
		CategoryID:    31,
		VerifyDetails: true,
	})
	if err != nil {
		t.Fatalf("runMCPSearch verify_details: %v", err)
	}
	if len(sdoc.Items) != 1 {
		t.Fatalf("expected 1 item, got %d", len(sdoc.Items))
	}
	it := sdoc.Items[0]
	if it.Price.Amount != 360 || it.Price.SearchAmount == nil || *it.Price.SearchAmount != 350 {
		t.Fatalf("expected detail price 360 and search_amount 350, got %+v", it.Price)
	}
	if len(it.Warnings) == 0 || it.Price.Warning == "" {
		t.Fatalf("expected search/detail price discrepancy warning, got warnings=%v price=%+v", it.Warnings, it.Price)
	}
	if it.DetailsFetched == nil || !*it.DetailsFetched || it.VerifiedActive == nil || !*it.VerifiedActive {
		t.Fatalf("expected DetailsFetched=true and VerifiedActive=true, got %v / %v", it.DetailsFetched, it.VerifiedActive)
	}
	if it.URL != doc2.URL {
		t.Errorf("canonical URL mismatch: search=%q detail=%q", it.URL, doc2.URL)
	}
}

func TestMCPFreshnessFiltersDeactivatedAndSortOrder(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	jan2026 := now.Add(-300 * 24 * time.Hour)
	twoDaysAgo := now.Add(-48 * time.Hour)
	oneHourAgo := now.Add(-1 * time.Hour)

	gw := &realEstateStubGateway{
		stubGateway: stubGateway{
			result: domain.SearchResult{
				Ads: []domain.Ad{
					// Old listing (Jan 2026) bumped recently, still active.
					{ID: 73653319, Title: "POCO F6 5G", CategoryID: 31, Price: 529, Date: twoDaysAgo.Unix(), Available: true, Status: "active"},
					// Fresh listing published 1h ago, still active.
					{ID: 81288014, Title: "Xiaomi 13T Pro", CategoryID: 31, Price: 360, Date: oneHourAgo.Unix(), Available: true, Status: "active"},
					// Stale search index thinks it's active, but live detail is sold/deactivated!
					{ID: 90000001, Title: "Deactivated Phone", CategoryID: 31, Price: 300, Date: oneHourAgo.Unix(), Available: true, Status: "active"},
				},
				Meta: domain.SearchMeta{Total: 3, LastPage: 1, CurrentPage: 1, PerPage: 20},
			},
		},
		details: map[int]domain.ListingDetail{
			73653319: {
				ID: 73653319, Title: "POCO F6 5G", CategoryID: 31, Price: 529, DisplayPrice: "529 KM",
				CreatedAt: jan2026.Unix(), Date: twoDaysAgo.Unix(), Available: true, Status: "active",
				Additional: domain.Additional{UpdatedAt: jan2026.Unix()},
			},
			81288014: {
				ID: 81288014, Title: "Xiaomi 13T Pro", CategoryID: 31, Price: 360, DisplayPrice: "360 KM",
				CreatedAt: oneHourAgo.Unix(), Date: oneHourAgo.Unix(), Available: true, Status: "active",
				Additional: domain.Additional{UpdatedAt: oneHourAgo.Unix()},
			},
			90000001: {
				ID: 90000001, Title: "Deactivated Phone", CategoryID: 31, Price: 300, DisplayPrice: "300 KM",
				CreatedAt: oneHourAgo.Unix(), Date: oneHourAgo.Unix(), Available: false, Status: "sold",
			},
		},
	}

	// Unhydrated search must NOT falsely claim verified_active=true or created_at=bumped_at.
	unverified, err := runMCPSearch(context.Background(), gw, searchArgs{CategoryID: 31})
	if err != nil {
		t.Fatalf("unverified search: %v", err)
	}
	for _, it := range unverified.Items {
		if it.CreatedAt != nil {
			t.Errorf("unhydrated search item %d should have nil CreatedAt, got %q", it.ID, *it.CreatedAt)
		}
		if it.RefreshedAt == nil || it.BumpedAt == nil {
			t.Errorf("unhydrated search item %d missing refreshed_at/bumped_at", it.ID)
		}
		if it.VerifiedActive == nil || *it.VerifiedActive {
			t.Errorf("unhydrated search item %d must not be marked verified_active=true", it.ID)
		}
	}

	// With verify_details=true, deactivated listing 90000001 is removed and dates are separated.
	verified, err := runMCPSearch(context.Background(), gw, searchArgs{
		CategoryID:    31,
		VerifyDetails: true,
		SortBy:        "price",
		SortOrder:     "asc",
	})
	if err != nil {
		t.Fatalf("verified search: %v", err)
	}
	if len(verified.Items) != 2 {
		t.Fatalf("expected 2 active verified items (sold excluded), got %+v", verified.Items)
	}
	if verified.Items[0].ID != 81288014 || verified.Items[1].ID != 73653319 {
		t.Fatalf("unexpected price sort order: %+v", verified.Items)
	}
	// Missing warranty / battery health remain explicitly missing ("nije navedeno").
	ff := verified.Items[0].FieldFacts
	if !ff["warranty"].Missing || ff["warranty"].Display != domain.MissingFieldDisplay {
		t.Errorf("expected missing warranty 'nije navedeno', got %+v", ff["warranty"])
	}
	if !ff["battery_health_pct"].Missing || ff["battery_health_pct"].Display != domain.MissingFieldDisplay {
		t.Errorf("expected missing battery_health_pct 'nije navedeno', got %+v", ff["battery_health_pct"])
	}

	// max_age_days=30 drops Jan 2026 listing 73653319 even though it was bumped 2 days ago!
	freshOnly, err := runMCPSearch(context.Background(), gw, searchArgs{
		CategoryID: 31,
		MaxAgeDays: 30,
	})
	if err != nil {
		t.Fatalf("max_age_days search: %v", err)
	}
	if len(freshOnly.Items) != 1 || freshOnly.Items[0].ID != 81288014 {
		t.Fatalf("expected only 81288014 within 30d created_at, got %+v", freshOnly.Items)
	}

	// max_refresh_age_days=7 keeps BOTH active listings (since 73653319 was refreshed 2d ago).
	refreshedOnly, err := runMCPSearch(context.Background(), gw, searchArgs{
		CategoryID:        31,
		MaxRefreshAgeDays: 7,
		VerifyDetails:     true,
		SortBy:            "created_at",
		SortOrder:         "desc",
	})
	if err != nil {
		t.Fatalf("max_refresh_age_days search: %v", err)
	}
	if len(refreshedOnly.Items) != 2 || refreshedOnly.Items[0].ID != 81288014 || refreshedOnly.Items[1].ID != 73653319 {
		t.Fatalf("unexpected refreshed/created sort result: %+v", refreshedOnly.Items)
	}
}

func TestMCPSessionVerifiedAcrossCompareDealsAndSimilar(t *testing.T) {
	gw := &realEstateStubGateway{
		stubGateway: stubGateway{
			result: domain.SearchResult{
				Ads: []domain.Ad{
					{ID: 1, Title: "Xiaomi 13T Pro", CategoryID: 31, Price: 350, Available: true, Status: "active"},
					{ID: 2, Title: "Xiaomi 13T Pro", CategoryID: 31, Price: 550, Available: true, Status: "active"},
					{ID: 3, Title: "Xiaomi 13T Pro", CategoryID: 31, Price: 580, Available: true, Status: "active"},
					{ID: 4, Title: "Xiaomi 13T Pro", CategoryID: 31, Price: 600, Available: true, Status: "active"},
				},
				Meta: domain.SearchMeta{Total: 4, LastPage: 1, CurrentPage: 1, PerPage: 20},
			},
		},
		details: map[int]domain.ListingDetail{
			1: {ID: 1, Title: "Xiaomi 13T Pro", CategoryID: 31, Price: 350, DisplayPrice: "350 KM", Available: true, Status: "active", CreatedAt: 1795000000, Date: 1795000000},
			2: {ID: 2, Title: "Xiaomi 13T Pro", CategoryID: 31, Price: 550, DisplayPrice: "550 KM", Available: true, Status: "active", CreatedAt: 1795000000, Date: 1795000000},
			3: {ID: 3, Title: "Xiaomi 13T Pro", CategoryID: 31, Price: 580, DisplayPrice: "580 KM", Available: true, Status: "active", CreatedAt: 1795000000, Date: 1795000000},
			4: {ID: 4, Title: "Xiaomi 13T Pro", CategoryID: 31, Price: 600, DisplayPrice: "600 KM", Available: true, Status: "active", CreatedAt: 1795000000, Date: 1795000000},
		},
	}

	dealsDoc, err := runMCPDeals(context.Background(), gw, dealsArgs{
		CategoryID:  31,
		PriceTo:     600,
		MinDiscount: 15,
	})
	if err != nil {
		t.Fatalf("runMCPDeals: %v", err)
	}
	if !dealsDoc.SessionVerified || dealsDoc.FetchedAt == "" || len(dealsDoc.Items) != 1 || dealsDoc.Items[0].ID != 1 {
		t.Fatalf("unexpected dealsDoc: %+v", dealsDoc)
	}
	if dealsDoc.Items[0].URL != "https://olx.ba/artikal/1" {
		t.Errorf("deal URL = %q", dealsDoc.Items[0].URL)
	}

	simDoc, err := runMCPSimilar(context.Background(), gw, similarArgs{
		IDOrURL: "2",
	})
	if err != nil {
		t.Fatalf("runMCPSimilar: %v", err)
	}
	if !simDoc.SessionVerified || simDoc.FetchedAt == "" || simDoc.Source == nil || simDoc.Source.ID != 2 {
		t.Fatalf("unexpected simDoc: %+v", simDoc)
	}

	cmpDoc, err := runMCPCompare(context.Background(), gw, compareArgs{
		IDs: []string{"1", "2"},
	})
	if err != nil {
		t.Fatalf("runMCPCompare: %v", err)
	}
	if !cmpDoc.SessionVerified || cmpDoc.FetchedAt == "" || len(cmpDoc.Listings) != 2 {
		t.Fatalf("unexpected cmpDoc: %+v", cmpDoc)
	}
	for _, l := range cmpDoc.Listings {
		if !l.VerifiedActive || !l.PriceConfirmed || l.FetchedAt == nil {
			t.Errorf("expected session-verified listing summary, got %+v", l)
		}
	}
}
