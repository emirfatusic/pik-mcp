package pik

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/mustafaGlobal/pik-mcp/internal/core/port"
)

func TestUserReviewsPublicCachingFiltersAndErrors(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		switch r.URL.Path {
		case "/users/SuperShop/feedbacks":
			if r.URL.Query().Get("rating") == "negative" {
				_ = json.NewEncoder(w).Encode(map[string]any{
					"data": []map[string]any{},
					"meta": map[string]any{
						"current_page": 1, "last_page": 1, "per_page": 20,
						"total": 0, "positive": 175, "neutral": 0, "negative": 0, "verified": 105,
					},
				})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{
					{
						"id":         4903027,
						"from":       map[string]any{"id": 237381, "username": "Samsung5G", "type": "user"},
						"text":       "Prodavac za 10!",
						"type":       "delivery",
						"verified":   true,
						"rating":     5,
						"reply":      "Hvala na povjerenju!",
						"created_at": 1791811207,
					},
				},
				"meta": map[string]any{
					"current_page": 1, "last_page": 9, "per_page": 20,
					"total": 175, "positive": 175, "neutral": 0, "negative": 0, "verified": 105,
				},
			})
		case "/users/missing/feedbacks":
			w.WriteHeader(http.StatusNotFound)
			_ = json.NewEncoder(w).Encode(map[string]any{"message": "Not Found"})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	// Enable caching (noCache=false) and verify unauthenticated public access.
	client := newSellerTestClient(srv.URL, t.TempDir(), false)
	ctx := context.Background()

	res1, err := client.UserReviews(ctx, "@SuperShop", "", 1)
	if err != nil {
		t.Fatalf("UserReviews: %v", err)
	}
	if res1.Username != "SuperShop" || res1.Summary.Positive != 175 || res1.Summary.Verified != 105 || res1.LastPage != 9 {
		t.Fatalf("unexpected reviews page: %+v", res1)
	}
	if len(res1.Reviews) != 1 || res1.Reviews[0].From.Username != "Samsung5G" || res1.Reviews[0].Reply != "Hvala na povjerenju!" {
		t.Fatalf("unexpected review item: %+v", res1.Reviews)
	}

	// Second call should hit local response cache (hits stays 1).
	res2, err := client.UserReviews(ctx, "SuperShop", "all", 1)
	if err != nil || len(res2.Reviews) != 1 {
		t.Fatalf("cached UserReviews failed: err=%v res=%+v", err, res2)
	}
	if gotHits := hits.Load(); gotHits != 1 {
		t.Fatalf("expected response cache hit (hits=1), got %d", gotHits)
	}

	// Empty state with rating=negative
	neg, err := client.UserReviews(ctx, "SuperShop", "negative", 1)
	if err != nil {
		t.Fatalf("UserReviews(negative): %v", err)
	}
	if neg.RatingFilter != "negative" || len(neg.Reviews) != 0 || neg.Summary.Total != 0 {
		t.Fatalf("unexpected negative reviews: %+v", neg)
	}

	// Validation & 404
	if _, err := client.UserReviews(ctx, "", "", 1); err == nil {
		t.Fatal("expected error for empty username")
	}
	if _, err := client.UserReviews(ctx, "SuperShop", "bogus", 1); err == nil {
		t.Fatal("expected error for invalid rating")
	}
	if _, err := client.UserReviews(ctx, "missing", "", 1); !errors.Is(err, port.ErrNotFound) {
		t.Fatalf("expected ErrNotFound on 404, got %v", err)
	}
}
