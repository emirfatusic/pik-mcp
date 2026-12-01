package mcp

import (
	"bufio"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/mustafaGlobal/pik-mcp/internal/adapter/out/pik"
	"github.com/mustafaGlobal/pik-mcp/internal/core/domain"
	"github.com/mustafaGlobal/pik-mcp/internal/core/port"
)

func TestMCPFavoritesReadWriteGatingAndAudit(t *testing.T) {
	cfgDir := t.TempDir()
	t.Setenv("PIK_CONFIG_DIR", cfgDir)
	t.Setenv("PIK_TOKEN", "tok-mcp-fav")

	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/saved-listings":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{
					{"id": 79571154, "title": "Laptop Lenovo i5", "price": 500, "display_price": "500 KM", "available": true},
				},
				"meta": map[string]any{"current_page": 1, "last_page": 1, "per_page": 20, "total": 1},
			})
		case r.Method == http.MethodPost && r.URL.Path == "/listings/79571154/save":
			_ = json.NewEncoder(w).Encode(map[string]any{"message": "Oglas snimljen", "saved": true})
		case r.Method == http.MethodPost && r.URL.Path == "/listings/79571154/delete-save":
			_ = json.NewEncoder(w).Encode(map[string]any{"message": "Oglas izbrisan", "saved": false})
		case r.Method == http.MethodGet && r.URL.Path == "/saved-users":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{
					{"id": 4366863, "username": "fargo123", "fast_response": true},
				},
				"meta": map[string]any{"current_page": 1, "last_page": 1, "per_page": 20, "total": 1},
			})
		case r.Method == http.MethodPost && r.URL.Path == "/users/fargo123/save":
			_ = json.NewEncoder(w).Encode(map[string]any{"message": "Korisnik snimljen", "saved": true})
		case r.Method == http.MethodPost && r.URL.Path == "/users/fargo123/delete-save":
			_ = json.NewEncoder(w).Encode(map[string]any{"message": "Korisnik izbrisan", "saved": false})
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

	// 1. Read-only server exposes list_favorites and list_followed_sellers only.
	roSrv := NewServerWithOptions(gw, ServerOptions{EnableWrites: false})
	roCT, roST := mcpsdk.NewInMemoryTransports()
	if _, err := roSrv.Connect(ctx, roST, nil); err != nil {
		t.Fatalf("connect ro server: %v", err)
	}
	roClient := mcpsdk.NewClient(&mcpsdk.Implementation{Name: "test", Version: "1.0"}, nil)
	roSess, err := roClient.Connect(ctx, roCT, nil)
	if err != nil {
		t.Fatalf("connect ro client: %v", err)
	}
	defer roSess.Close()

	roTools, err := roSess.ListTools(ctx, &mcpsdk.ListToolsParams{})
	if err != nil {
		t.Fatalf("ListTools: %v", err)
	}
	toolSet := map[string]bool{}
	for _, tool := range roTools.Tools {
		toolSet[tool.Name] = true
	}
	for _, want := range []string{"list_favorites", "list_followed_sellers"} {
		if !toolSet[want] {
			t.Fatalf("read-only server missing %q", want)
		}
	}
	for _, forbidden := range []string{"save_favorite", "remove_favorite", "follow_seller", "unfollow_seller"} {
		if toolSet[forbidden] {
			t.Fatalf("read-only server must not expose write tool %q", forbidden)
		}
	}

	// Verify list_favorites returns schema-v1 SearchDocument with projection/compact support.
	favRes, err := roSess.CallTool(ctx, &mcpsdk.CallToolParams{
		Name:      "list_favorites",
		Arguments: map[string]any{"full": true},
	})
	if err != nil || favRes.IsError {
		t.Fatalf("list_favorites failed: err=%v res=%+v", err, favRes)
	}
	var doc domain.SearchDocument
	if err := json.Unmarshal([]byte(assertToolText(t, favRes)), &doc); err != nil {
		t.Fatalf("decode list_favorites SearchDocument: %v", err)
	}
	if doc.SchemaVersion != domain.SchemaVersion || len(doc.Items) != 1 || doc.Items[0].ID != 79571154 {
		t.Fatalf("unexpected list_favorites doc: %+v", doc)
	}

	selRes, err := roSess.CallTool(ctx, &mcpsdk.CallToolParams{Name: "list_followed_sellers", Arguments: map[string]any{}})
	if err != nil || selRes.IsError {
		t.Fatalf("list_followed_sellers failed: err=%v res=%+v", err, selRes)
	}

	// 2. Write-enabled server exposes write tools and logs all mutations to audit.jsonl.
	rwSrv := NewServerWithOptions(gw, ServerOptions{EnableWrites: true})
	rwCT, rwST := mcpsdk.NewInMemoryTransports()
	if _, err := rwSrv.Connect(ctx, rwST, nil); err != nil {
		t.Fatalf("connect rw server: %v", err)
	}
	rwClient := mcpsdk.NewClient(&mcpsdk.Implementation{Name: "test", Version: "1.0"}, nil)
	rwSess, err := rwClient.Connect(ctx, rwCT, nil)
	if err != nil {
		t.Fatalf("connect rw client: %v", err)
	}
	defer rwSess.Close()

	calls := []struct {
		name string
		args map[string]any
	}{
		{"save_favorite", map[string]any{"listing_id": 79571154}},
		{"remove_favorite", map[string]any{"id_or_url": "https://olx.ba/artikal/laptop-79571154"}},
		{"follow_seller", map[string]any{"username": "fargo123"}},
		{"unfollow_seller", map[string]any{"username": "fargo123"}},
	}
	for _, tc := range calls {
		r, callErr := rwSess.CallTool(ctx, &mcpsdk.CallToolParams{Name: tc.name, Arguments: tc.args})
		if callErr != nil || r.IsError {
			t.Fatalf("%s failed: err=%v res=%+v", tc.name, callErr, r)
		}
	}

	f, err := os.Open(filepath.Join(cfgDir, "audit.jsonl"))
	if err != nil {
		t.Fatalf("open audit.jsonl: %v", err)
	}
	defer f.Close()
	audited := map[string]string{}
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		var entry AuditEntry
		if err := json.Unmarshal(sc.Bytes(), &entry); err != nil {
			t.Fatalf("decode audit entry: %v", err)
		}
		audited[entry.Tool] = entry.Outcome
	}
	for _, tc := range calls {
		if audited[tc.name] != "success" {
			t.Fatalf("expected audit outcome=success for %q, got %q (all=%+v)", tc.name, audited[tc.name], audited)
		}
	}
}
