package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"testing"

	"github.com/mustafaGlobal/pik-mcp/internal/core/domain"
)

type multiQueryGateway struct {
	fakeGateway
	cats     []domain.Category
	searchFn func(q domain.SearchQuery) domain.SearchResult
}

func (g *multiQueryGateway) Categories(_ context.Context) ([]domain.Category, error) {
	return g.cats, nil
}

func (g *multiQueryGateway) SearchAds(_ context.Context, q domain.SearchQuery) (domain.SearchResult, error) {
	return g.searchFn(q), nil
}

func TestSearchMultiCategoryPriceStatsAndFilters(t *testing.T) {
	orig := 500.0
	gw := &multiQueryGateway{
		cats: []domain.Category{
			{ID: 31, Name: "Mobiteli"},
			{ID: 39, Name: "Laptopi"},
		},
		searchFn: func(q domain.SearchQuery) domain.SearchResult {
			if q.CategoryID != nil && *q.CategoryID == 31 {
				return domain.SearchResult{
					Ads: []domain.Ad{
						{ID: 1, Title: "Honor Magic5 Lite", CategoryID: 31, Price: 400, HasDiscount: true, OriginalPrice: &orig, Status: "active", Available: true},
						{ID: 2, Title: "iPhone 13 za dijelove", CategoryID: 31, Price: 150, Status: "active", Available: true},
					},
					Meta: domain.SearchMeta{Total: 2, LastPage: 1},
				}
			}
			return domain.SearchResult{
				Ads: []domain.Ad{
					{ID: 3, Title: "ThinkPad X13", CategoryID: 39, Price: 450, Status: "active", Available: true},
				},
				Meta: domain.SearchMeta{Total: 1, LastPage: 1},
			}
		},
	}

	var out bytes.Buffer
	cmd := &SearchCmd{
		Category:     []string{"31,39"},
		ExcludeNoise: true,
		PriceStats:   true,
		OutputFlags:  OutputFlags{JSON: true, Quiet: true},
	}
	if err := cmd.Run(context.Background(), gw, &out); err != nil {
		t.Fatalf("Run: %v", err)
	}
	var doc domain.SearchDocument
	if err := json.Unmarshal(out.Bytes(), &doc); err != nil {
		t.Fatalf("JSON: %v\n%s", err, out.String())
	}
	if len(doc.Items) != 2 {
		t.Fatalf("items = %d, want 2 (noise filtered)", len(doc.Items))
	}
	if doc.Meta.PriceStats == nil || doc.Meta.PriceStats.Median != 425 {
		t.Fatalf("price_stats = %+v", doc.Meta.PriceStats)
	}
	if doc.Items[0].Category == nil || doc.Items[0].Category.Name != "Mobiteli" {
		t.Fatalf("item[0].Category = %+v", doc.Items[0].Category)
	}

	var slimOut bytes.Buffer
	cmd.OutputFlags.Slim = true
	if err := cmd.Run(context.Background(), gw, &slimOut); err != nil {
		t.Fatalf("slim Run: %v", err)
	}
	var slimDoc map[string]any
	if err := json.Unmarshal(slimOut.Bytes(), &slimDoc); err != nil {
		t.Fatalf("slim JSON: %v\n%s", err, slimOut.String())
	}
	if slimDoc["schema_version"] != float64(domain.SchemaVersion) {
		t.Fatalf("top schema_version = %#v", slimDoc["schema_version"])
	}
	slimItems := slimDoc["items"].([]any)
	first := slimItems[0].(map[string]any)
	for _, omitted := range []string{"year", "km", "fuel", "detail", "images", "schema_version"} {
		if _, exists := first[omitted]; exists {
			t.Errorf("expected --slim to omit %q, got %#v", omitted, first[omitted])
		}
	}
}

func TestDealsCmdMarketBenchmark(t *testing.T) {
	gw := &multiQueryGateway{
		cats: []domain.Category{{ID: 39, Name: "Laptopi"}},
		searchFn: func(q domain.SearchQuery) domain.SearchResult {
			if q.Keyword == "" {
				return domain.SearchResult{
					Ads: []domain.Ad{
						{ID: 10, Title: "Lenovo ThinkPad X13 4650U", CategoryID: 39, Price: 450, Status: "active", Available: true},
						{ID: 11, Title: "Lenovo ThinkPad T14 10310U", CategoryID: 39, Price: 700, Status: "active", Available: true},
					},
					Meta: domain.SearchMeta{Total: 2, LastPage: 1},
				}
			}
			if q.Keyword == "Lenovo ThinkPad X13" {
				return domain.SearchResult{
					Ads: []domain.Ad{
						{ID: 10, Title: "Lenovo ThinkPad X13", CategoryID: 39, Price: 450, Status: "active", Available: true},
						{ID: 101, Title: "Lenovo ThinkPad X13", CategoryID: 39, Price: 750, Status: "active", Available: true},
						{ID: 102, Title: "Lenovo ThinkPad X13", CategoryID: 39, Price: 800, Status: "active", Available: true},
					},
				}
			}
			return domain.SearchResult{
				Ads: []domain.Ad{
					{ID: 11, Title: "Lenovo ThinkPad T14", CategoryID: 39, Price: 700, Status: "active", Available: true},
					{ID: 201, Title: "Lenovo ThinkPad T14", CategoryID: 39, Price: 720, Status: "active", Available: true},
					{ID: 202, Title: "Lenovo ThinkPad T14", CategoryID: 39, Price: 740, Status: "active", Available: true},
				},
			}
		},
	}

	var out bytes.Buffer
	cmd := &DealsCmd{
		Category:      []string{"39"},
		MinDiscount:   20,
		MaxCandidates: 10,
		Limit:         5,
		OutputFlags:   OutputFlags{JSON: true, Quiet: true},
	}
	if err := cmd.Run(context.Background(), gw, &out); err != nil {
		t.Fatalf("DealsCmd.Run: %v", err)
	}
	var doc DealsDocument
	if err := json.Unmarshal(out.Bytes(), &doc); err != nil {
		t.Fatalf("JSON: %v\n%s", err, out.String())
	}
	if len(doc.Items) != 1 || doc.Items[0].ID != 10 {
		t.Fatalf("deals = %+v, want only ID 10", doc.Items)
	}
	if doc.Items[0].MarketMedian != 750 || doc.Items[0].VsMarketPct != 40 {
		t.Fatalf("deal stats = %+v", doc.Items[0])
	}
}
