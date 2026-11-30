package mcp

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/mustafaGlobal/pik-mcp/internal/core/domain"
	"github.com/mustafaGlobal/pik-mcp/internal/core/port"
)

// callToolJSON runs one tool call against an in-memory server backed by gw and
// decodes the text result as JSON.
func callToolJSON(t *testing.T, gw port.PikGateway, name string, args map[string]any) map[string]any {
	t.Helper()
	ctx := context.Background()
	srv := NewServerWithOptions(gw, ServerOptions{})
	st, ct := mcpsdk.NewInMemoryTransports()
	ss, err := srv.Connect(ctx, st, nil)
	if err != nil {
		t.Fatalf("server connect: %v", err)
	}
	defer ss.Close()
	cs, err := mcpsdk.NewClient(&mcpsdk.Implementation{Name: "fields-test", Version: "1"}, nil).Connect(ctx, ct, nil)
	if err != nil {
		t.Fatalf("client connect: %v", err)
	}
	defer cs.Close()
	res, err := cs.CallTool(ctx, &mcpsdk.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	text := assertToolText(t, res)
	if res.IsError {
		t.Fatalf("%s returned tool error: %s", name, text)
	}
	var out map[string]any
	if err := json.Unmarshal([]byte(text), &out); err != nil {
		t.Fatalf("%s: decode %q: %v", name, text, err)
	}
	return out
}

func warningsText(m map[string]any) string {
	ws, _ := m["warnings"].([]any)
	var parts []string
	for _, w := range ws {
		parts = append(parts, w.(string))
	}
	return strings.Join(parts, "\n")
}

func TestSearchListingsFieldWarnings(t *testing.T) {
	gw := &stubGateway{result: domain.SearchResult{
		Ads:  []domain.Ad{{ID: 1, Title: "one", Price: 1000, Available: true, Status: "active"}},
		Meta: domain.SearchMeta{Total: 1, LastPage: 1, CurrentPage: 1, PerPage: 20},
	}}
	out := callToolJSON(t, gw, "search_listings", map[string]any{"fields": []string{"id", "kw", "foo"}})
	w := warningsText(out)
	if !strings.Contains(w, `"kw" resolved to "power_kw"`) || !strings.Contains(w, `unknown field "foo"`) {
		t.Fatalf("warnings = %q", w)
	}
}

func TestGetListingFieldWarnings(t *testing.T) {
	gw := &stubGateway{detail: domain.ListingDetail{ID: 7, Title: "x", Price: 100, Status: "active", Available: true, Date: 1795373323}}
	out := callToolJSON(t, gw, "get_listing", map[string]any{"id": 7, "fields": []string{"id", "date", "nope"}})
	if _, ok := out["date"]; !ok {
		t.Fatalf("detail date not projected as date: %v", out)
	}
	if _, ok := out["created_at"]; ok {
		t.Fatalf("detail date must not alias to created_at: %v", out)
	}
	if w := warningsText(out); !strings.Contains(w, `unknown field "nope"`) {
		t.Fatalf("warnings = %q", w)
	}
}
