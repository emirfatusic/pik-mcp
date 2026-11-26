package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/mustafaGlobal/pik-mcp/internal/adapter/out/pik"
	"github.com/mustafaGlobal/pik-mcp/internal/core/domain"
	"github.com/mustafaGlobal/pik-mcp/internal/core/port"
)

func TestSellerInfoCommand(t *testing.T) {
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && r.URL.Path == "/users/goldshop" {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":                101,
				"type":              "shop",
				"username":          "goldshop",
				"avg_response_time": 15,
				"medals":            []string{"gold_shop"},
				"feedbacks":         map[string]any{"positive": 99, "negative": 0, "total": 99},
				"shop": map[string]any{
					"package":       "Gold",
					"business_name": "Gold Shop d.o.o.",
				},
			})
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer api.Close()
	t.Setenv("PIK_BASE_URL", api.URL)

	gw := pik.NewClientWithOptions(port.HTTPOptions{
		BaseURL: api.URL,
		NoCache: true,
		RPS:     100,
	})

	var humanOut bytes.Buffer
	code := Run(context.Background(), []string{"pik", "seller", "goldshop", "--info"}, gw, &humanOut)
	if code != 0 {
		t.Fatalf("expected exit 0, got %d: %s", code, humanOut.String())
	}
	for _, want := range []string{"Seller: goldshop (shop)", "Package: Gold", "Feedbacks: +99 / -0"} {
		if !strings.Contains(humanOut.String(), want) {
			t.Errorf("expected %q in output:\n%s", want, humanOut.String())
		}
	}

	var jsonOut bytes.Buffer
	code = Run(context.Background(), []string{"pik", "seller", "goldshop", "--info", "--json"}, gw, &jsonOut)
	if code != 0 {
		t.Fatalf("expected exit 0 for --json, got %d: %s", code, jsonOut.String())
	}
	var prof domain.UserProfile
	if err := json.Unmarshal(jsonOut.Bytes(), &prof); err != nil {
		t.Fatalf("decode json output: %v", err)
	}
	if prof.Username != "goldshop" || prof.Shop == nil || prof.Shop.Package != "Gold" {
		t.Fatalf("unexpected decoded profile: %+v", prof)
	}
}
