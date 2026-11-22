package olx

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mustafaGlobal/pik-mcp/internal/core/domain"
	"github.com/mustafaGlobal/pik-mcp/internal/core/port"
)

func TestClientBaseURLAndEndpoints(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/search":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{
					{"id": 101, "title": "Test Car", "price": 5000, "available": true, "status": "active"},
				},
				"meta": map[string]any{"total": 1, "last_page": 1, "current_page": 1, "per_page": 40},
			})
		case "/listings/101":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id": 101, "title": "Test Car", "price": 5000, "available": true, "status": "active",
			})
		case "/listings/403":
			w.WriteHeader(http.StatusForbidden)
		case "/listings/404":
			w.WriteHeader(http.StatusNotFound)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	client := NewClientWithOptions(port.HTTPOptions{
		BaseURL:     srv.URL,
		NoCache:     true,
		RPS:         100,
		Concurrency: 4,
		MaxRetries:  1,
	})

	res, err := client.SearchAds(context.Background(), domain.SearchQuery{Keyword: "car"})
	if err != nil {
		t.Fatalf("SearchAds: %v", err)
	}
	if len(res.Ads) != 1 || res.Ads[0].ID != 101 {
		t.Fatalf("unexpected SearchAds result: %+v", res)
	}

	detail, err := client.Listing(context.Background(), 101)
	if err != nil {
		t.Fatalf("Listing(101): %v", err)
	}
	if detail.ID != 101 || detail.Title != "Test Car" {
		t.Fatalf("unexpected Listing detail: %+v", detail)
	}

	if _, err := client.Listing(context.Background(), 403); !errors.Is(err, ErrBlocked) {
		t.Fatalf("expected ErrBlocked for 403, got %v", err)
	}
	if _, err := client.Listing(context.Background(), 404); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound for 404, got %v", err)
	}
}

func TestClientRetries429And5xx(t *testing.T) {
	var attempts atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := attempts.Add(1)
		switch n {
		case 1:
			w.Header().Set("Retry-After", "0")
			w.WriteHeader(http.StatusTooManyRequests)
		case 2:
			w.WriteHeader(http.StatusBadGateway)
		default:
			_ = json.NewEncoder(w).Encode(map[string]any{"data": []any{}})
		}
	}))
	defer srv.Close()

	t.Setenv("OLX_BASE_URL", srv.URL)
	opts := port.DefaultHTTPOptions()
	opts.NoCache = true
	opts.RPS = 100
	opts.Concurrency = 4
	opts.MaxRetries = 3
	opts.Timeout = 2 * time.Second

	client := NewClientWithOptions(opts)
	cats, err := client.Categories(context.Background())
	if err != nil {
		t.Fatalf("Categories after retries: %v", err)
	}
	if len(cats) != 0 {
		t.Fatalf("expected empty categories, got %+v", cats)
	}
	if got := attempts.Load(); got != 3 {
		t.Fatalf("expected 3 attempts (429 -> 502 -> 200), got %d", got)
	}
}

func TestClientFailsFastOnLongRetryAfter(t *testing.T) {
	var attempts atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attempts.Add(1)
		w.Header().Set("Retry-After", "600")
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"error":{"type":"too_many_requests"}}`))
	}))
	defer srv.Close()

	t.Setenv("OLX_BASE_URL", srv.URL)
	opts := port.DefaultHTTPOptions()
	opts.NoCache = true
	opts.RPS = 100
	opts.Concurrency = 4
	opts.MaxRetries = 5
	opts.Timeout = 2 * time.Second

	client := NewClientWithOptions(opts)
	start := time.Now()
	_, err := client.Categories(context.Background())
	elapsed := time.Since(start)
	if !errors.Is(err, port.ErrRateLimited) {
		t.Fatalf("expected ErrRateLimited, got %v", err)
	}
	if got := attempts.Load(); got != 1 {
		t.Fatalf("expected 1 attempt (fail fast on long Retry-After), got %d", got)
	}
	if elapsed > 2*time.Second {
		t.Fatalf("fail-fast took %s, want < 2s", elapsed)
	}
	if !strings.Contains(err.Error(), "retry after 10m0s") {
		t.Fatalf("expected retry-after hint in error, got %q", err.Error())
	}
}

func TestClientDiscoveryEndpoints(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/categories/suggest":
			if got := r.URL.Query().Get("keyword"); got != "audi" {
				t.Errorf("suggest keyword = %q", got)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{
					{"id": 18, "name": "Automobili", "count": 1200, "parent_categories": []string{"Vozila"}},
				},
			})
		case "/categories/find":
			if got := r.URL.Query().Get("name"); got != "automobili" {
				t.Errorf("find name = %q", got)
			}
			// Live API returns an unwrapped array.
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{"id": 18, "name": "Automobili", "path": "Vozila > Automobili"},
			})
		case "/categories/1":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{
					{"id": 18, "name": "Automobili", "parent_id": 1, "show_price": true, "show_brand": true, "listing_fee": 70},
				},
			})
		case "/categories/18":
			// Live API returns a single object when the category is a leaf.
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": map[string]any{"id": 18, "name": "Automobili"},
			})
		case "/category/18":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": map[string]any{
					"id": 18, "name": "Automobili", "parent_id": 1,
					"show_price": true, "show_brand": true, "brand_required": false,
					"model_required": false, "has_models": false, "show_condition": true,
					"shipping_available": false, "listing_fee": 70, "base_listing_price": 18,
				},
			})
		case "/cities":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{
					{
						"id": 1, "name": "Federacija BiH", "code": "FBiH",
						"cantons": []map[string]any{
							{
								"id": 3, "name": "Tuzlanski kanton",
								"cities": []map[string]any{
									{"id": 120, "name": "Tuzla", "canton_id": 3, "location": map[string]string{"lat": "44.5", "lon": "18.6"}},
								},
							},
						},
					},
				},
			})
		case "/cities/120":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id": 120, "name": "Tuzla", "zip_code": 75000, "lat": "44.5", "lon": "18.6", "country_id": 49, "canton_id": 3,
			})
		case "/countries":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{
					{"id": 49, "name": "Bosna i Hercegovina", "code": "BA"},
				},
			})
		case "/users/testshop/listings":
			if got := r.URL.Query().Get("page"); got != "2" {
				t.Errorf("user listings page = %q, want 2", got)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{
					{"id": 777, "title": "Shop Item", "price": 250, "available": true, "status": "active", "city_id": 120},
				},
				"meta": map[string]any{"total": 25, "last_page": 2, "current_page": 2, "per_page": 20},
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	client := NewClientWithOptions(port.HTTPOptions{
		BaseURL:     srv.URL,
		NoCache:     true,
		RPS:         100,
		Concurrency: 4,
		MaxRetries:  0,
	})
	ctx := context.Background()

	sugg, err := client.SuggestCategories(ctx, "audi")
	if err != nil || len(sugg) != 1 || sugg[0].ID != 18 || sugg[0].Count != 1200 {
		t.Fatalf("SuggestCategories = %+v, err=%v", sugg, err)
	}

	found, err := client.FindCategories(ctx, "automobili")
	if err != nil || len(found) != 1 || found[0].Path != "Vozila > Automobili" {
		t.Fatalf("FindCategories = %+v, err=%v", found, err)
	}

	children, err := client.CategoryChildren(ctx, 1)
	if err != nil || len(children) != 1 || children[0].ID != 18 || children[0].ListingFee != 70 {
		t.Fatalf("CategoryChildren(1) = %+v, err=%v", children, err)
	}

	leafChildren, err := client.CategoryChildren(ctx, 18)
	if err != nil || len(leafChildren) != 0 {
		t.Fatalf("CategoryChildren(18 leaf) = %+v, err=%v", leafChildren, err)
	}

	cat, err := client.Category(ctx, 18)
	if err != nil || cat.ID != 18 || !cat.ShowPrice || cat.BaseListingPrice != 18 {
		t.Fatalf("Category(18) = %+v, err=%v", cat, err)
	}

	allCities, err := client.AllCities(ctx)
	if err != nil || len(allCities) != 1 || len(allCities[0].Cantons[0].Cities) != 1 {
		t.Fatalf("AllCities = %+v, err=%v", allCities, err)
	}

	city, err := client.City(ctx, 120)
	if err != nil || city.ID != 120 || city.ZipCode == nil || *city.ZipCode != 75000 {
		t.Fatalf("City(120) = %+v, err=%v", city, err)
	}

	countries, err := client.Countries(ctx)
	if err != nil || len(countries) != 1 || countries[0].Code != "BA" {
		t.Fatalf("Countries = %+v, err=%v", countries, err)
	}

	ul, err := client.UserListings(ctx, "testshop", 2)
	if err != nil || len(ul.Ads) != 1 || ul.Ads[0].ID != 777 || ul.Ads[0].SellerUsername != "testshop" {
		t.Fatalf("UserListings = %+v, err=%v", ul, err)
	}
}

func TestLiveSearch(t *testing.T) {
	if os.Getenv("OLX_LIVE_TESTS") == "" {
		t.Skip("set OLX_LIVE_TESTS=1 to run live OLX API contract tests")
	}
	client := NewClient()
	ctx := context.Background()
	res, err := client.SearchAds(ctx, domain.SearchQuery{Keyword: "golf", PerPage: 3})
	if err != nil {
		t.Fatalf("live SearchAds: %v", err)
	}
	if len(res.Ads) == 0 || res.Meta.Total == 0 {
		t.Fatalf("expected live search results, got %+v", res)
	}
	if sugg, err := client.SuggestCategories(ctx, "audi"); err != nil || len(sugg) == 0 {
		t.Fatalf("live SuggestCategories: %+v, err=%v", sugg, err)
	}
	if found, err := client.FindCategories(ctx, "automobili"); err != nil || len(found) == 0 {
		t.Fatalf("live FindCategories: %+v, err=%v", found, err)
	}
	if cat, err := client.Category(ctx, 18); err != nil || cat.ID != 18 {
		t.Fatalf("live Category(18): %+v, err=%v", cat, err)
	}
	if countries, err := client.AllCities(ctx); err != nil || len(countries) == 0 {
		t.Fatalf("live AllCities: %v", err)
	}
	if countries, err := client.Countries(ctx); err != nil || len(countries) == 0 {
		t.Fatalf("live Countries: %v", err)
	}
}

func TestLiveListingAndTaxonomyContracts(t *testing.T) {
	if os.Getenv("OLX_LIVE_TESTS") == "" {
		t.Skip("set OLX_LIVE_TESTS=1 to run live OLX API contract tests")
	}
	client := NewClient()
	ctx := context.Background()

	cats, err := client.Categories(ctx)
	if err != nil || len(cats) == 0 {
		t.Fatalf("live Categories: len=%d err=%v", len(cats), err)
	}
	attrs, err := client.CategoryAttributes(ctx, 18)
	if err != nil || len(attrs) == 0 {
		t.Fatalf("live CategoryAttributes(18): len=%d err=%v", len(attrs), err)
	}
	locs, err := client.Locations(ctx)
	if err != nil || len(locs) == 0 {
		t.Fatalf("live Locations: len=%d err=%v", len(locs), err)
	}
	brands, _, err := client.Brands(ctx, 18)
	if err != nil || len(brands) == 0 {
		t.Fatalf("live Brands(18): len=%d err=%v", len(brands), err)
	}

	catID := 18
	res, err := client.SearchAds(ctx, domain.SearchQuery{CategoryID: &catID, PerPage: 3})
	if err != nil || len(res.Ads) == 0 {
		t.Fatalf("live SearchAds(cat=18): len=%d err=%v", len(res.Ads), err)
	}
	detail, err := client.Listing(ctx, res.Ads[0].ID)
	if err != nil || detail.ID != res.Ads[0].ID || detail.Title == "" {
		t.Fatalf("live Listing(%d): %+v err=%v", res.Ads[0].ID, detail, err)
	}
	if u := detail.User.Username; u != "" {
		if ul, err := client.UserListings(ctx, u, 1); err != nil {
			t.Fatalf("live UserListings(%q): %v", u, err)
		} else if len(ul.Ads) == 0 {
			t.Fatalf("live UserListings(%q) returned 0 ads for active seller", u)
		}
	}
}
