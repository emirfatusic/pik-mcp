package olx

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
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

func TestLiveSearch(t *testing.T) {
	if os.Getenv("OLX_LIVE_TESTS") == "" {
		t.Skip("set OLX_LIVE_TESTS=1 to run live OLX API contract tests")
	}
	client := NewClient()
	res, err := client.SearchAds(context.Background(), domain.SearchQuery{Keyword: "golf", PerPage: 3})
	if err != nil {
		t.Fatalf("live SearchAds: %v", err)
	}
	if len(res.Ads) == 0 || res.Meta.Total == 0 {
		t.Fatalf("expected live search results, got %+v", res)
	}
}
