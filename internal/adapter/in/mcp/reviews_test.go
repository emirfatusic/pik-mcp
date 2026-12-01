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

func TestMCPListUserReviewsUnauthenticated(t *testing.T) {
	t.Setenv("PIK_CONFIG_DIR", t.TempDir())
	t.Setenv("PIK_TOKEN", "")

	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/users/SuperShop/feedbacks" {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{
					{
						"id":       4903027,
						"from":     map[string]any{"id": 237381, "username": "Samsung5G"},
						"text":     "Sve preporuke!",
						"verified": true,
						"rating":   5,
					},
				},
				"meta": map[string]any{
					"current_page": 1, "last_page": 1, "per_page": 20,
					"total": 1, "positive": 1, "neutral": 0, "negative": 0, "verified": 1,
				},
			})
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer api.Close()

	gw := pik.NewClientWithOptions(port.HTTPOptions{
		BaseURL:     api.URL,
		CacheDir:    t.TempDir(),
		NoCache:     false,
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
		Name:      "list_user_reviews",
		Arguments: map[string]any{"username": "SuperShop", "rating": "positive"},
	})
	if err != nil || res.IsError {
		t.Fatalf("list_user_reviews failed: err=%v res=%+v", err, res)
	}
	var page domain.UserReviewsPage
	if err := json.Unmarshal([]byte(assertToolText(t, res)), &page); err != nil {
		t.Fatalf("decode UserReviewsPage: %v", err)
	}
	if page.Username != "SuperShop" || page.Summary.Positive != 1 || len(page.Reviews) != 1 {
		t.Fatalf("unexpected UserReviewsPage: %+v", page)
	}
}
