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

func TestFavoritesListingsAndFollowedSellers(t *testing.T) {
	t.Setenv("PIK_CONFIG_DIR", t.TempDir())
	t.Setenv("PIK_TOKEN", "tok-fav")

	var requests []string
	var authFail atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if authFail.Load() || r.Header.Get("Authorization") != "Bearer tok-fav" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		requests = append(requests, r.Method+" "+r.URL.RequestURI())
		switch r.URL.Path {
		case "/saved-listings":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{
					{
						"id":            79571154,
						"title":         "Laptop Lenovo i5",
						"price":         500,
						"display_price": "500 KM",
						"available":     true,
						"status":        "active",
					},
				},
				"meta": map[string]any{"current_page": 1, "last_page": 2, "per_page": 20, "total": 25},
			})
		case "/listings/79571154/save":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"message":       "Oglas snimljen",
				"saved":         true,
				"saved_version": "2.100",
			})
		case "/listings/79571154/delete-save":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"message":       "Oglas izbrisan iz snimljenih",
				"saved":         false,
				"saved_version": "2.101",
			})
		case "/saved-users":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{
					{
						"id":                     4366863,
						"type":                   "user",
						"username":               "fargo123",
						"email_verified":         true,
						"phone_verified":         true,
						"delivery_enabled":       true,
						"fast_response":          true,
						"avg_response_time_text": "2 min",
						"feedbacks":              map[string]any{"positive": 10, "neutral": 1, "negative": 0, "verified": 8},
						"created_at":             1795253828,
					},
				},
				"meta": map[string]any{"current_page": 1, "last_page": 1, "per_page": 20, "total": 1},
			})
		case "/users/fargo123/save":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"message":       "Korisnik snimljen",
				"saved":         true,
				"saved_version": "2.102",
			})
		case "/users/fargo123/delete-save":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"message":       "Korisnik izbrisan iz snimljenih",
				"saved":         false,
				"saved_version": "2.103",
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	client := newSellerTestClient(srv.URL, t.TempDir(), false)
	ctx := context.Background()

	// Seed a cached listing entry to verify SaveListing invalidates it.
	client.cachePut(srv.URL+"/listings/79571154", []byte(`{"id":79571154}`))

	saved, err := client.SavedListings(ctx, 1)
	if err != nil {
		t.Fatalf("SavedListings: %v", err)
	}
	if len(saved.Ads) != 1 || saved.Ads[0].ID != 79571154 || saved.Meta.Total != 25 || saved.Meta.LastPage != 2 {
		t.Fatalf("unexpected SavedListings: %+v", saved)
	}

	// Idempotent save + remove
	s1, err := client.SaveListing(ctx, 79571154)
	if err != nil || !s1.Saved || s1.ListingID != 79571154 {
		t.Fatalf("SaveListing: err=%v res=%+v", err, s1)
	}
	if _, hit := client.cacheGet(srv.URL+"/listings/79571154", true); hit {
		t.Fatal("expected SaveListing to invalidate cached listing entry")
	}
	r1, err := client.RemoveSavedListing(ctx, 79571154)
	if err != nil || r1.Saved || r1.ListingID != 79571154 {
		t.Fatalf("RemoveSavedListing: err=%v res=%+v", err, r1)
	}

	// Followed sellers list + follow + unfollow (with @ prefix)
	sellers, err := client.FollowedSellers(ctx, 1)
	if err != nil {
		t.Fatalf("FollowedSellers: %v", err)
	}
	if len(sellers.Sellers) != 1 || sellers.Sellers[0].Username != "fargo123" || sellers.Sellers[0].Feedbacks.Positive != 10 {
		t.Fatalf("unexpected FollowedSellers: %+v", sellers)
	}
	if sellers.Sellers[0].ProfileURL != "https://olx.ba/profil/fargo123/aktivni" {
		t.Fatalf("unexpected ProfileURL: %q", sellers.Sellers[0].ProfileURL)
	}

	f1, err := client.FollowSeller(ctx, "@fargo123")
	if err != nil || !f1.Saved || f1.Username != "fargo123" {
		t.Fatalf("FollowSeller: err=%v res=%+v", err, f1)
	}
	u1, err := client.UnfollowSeller(ctx, "fargo123")
	if err != nil || u1.Saved || u1.Username != "fargo123" {
		t.Fatalf("UnfollowSeller: err=%v res=%+v", err, u1)
	}

	// Validation errors
	if _, err := client.SaveListing(ctx, 0); err == nil {
		t.Fatal("expected error for SaveListing(0)")
	}
	if _, err := client.FollowSeller(ctx, " "); err == nil {
		t.Fatal("expected error for FollowSeller(empty)")
	}

	// 401 handling
	authFail.Store(true)
	if _, err := client.SavedListings(ctx, 1); !errors.Is(err, port.ErrUnauthorized) {
		t.Fatalf("expected ErrUnauthorized on 401, got %v", err)
	}

	want := []string{
		"GET /saved-listings?page=1",
		"POST /listings/79571154/save",
		"POST /listings/79571154/delete-save",
		"GET /saved-users?page=1",
		"POST /users/fargo123/save",
		"POST /users/fargo123/delete-save",
	}
	if len(requests) != len(want) {
		t.Fatalf("requests mismatch: got %v, want %v", requests, want)
	}
	for i := range want {
		if requests[i] != want[i] {
			t.Fatalf("request[%d]=%q, want %q", i, requests[i], want[i])
		}
	}
}
