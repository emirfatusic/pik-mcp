package olx

import (
	"encoding/hex"
	"net/url"
	"strings"
	"testing"

	"github.com/mustafaGlobal/pik-mcp/internal/core/domain"
)

func ptr(i int) *int { return &i }

func TestBuildSearchURL(t *testing.T) {
	tests := []struct {
		name     string
		query    domain.SearchQuery
		contains []string
		absent   []string
	}{
		{
			name:  "defaults only",
			query: domain.SearchQuery{},
			contains: []string{
				"https://olx.ba/api/search?",
				"per_page=40",
			},
			absent: []string{"q=", "category_id=", "page=", "attr=", "state=", "listing_type=", "sort_by=", "sort_order="},
		},
		{
			name:     "keyword is URL-encoded",
			query:    domain.SearchQuery{Keyword: "golf 5 1.9 tdi"},
			contains: []string{"q=golf+5+1.9+tdi"},
		},
		{
			name: "all filters",
			query: domain.SearchQuery{
				Keyword:     "audi",
				CategoryID:  ptr(18),
				BrandID:     ptr(9),
				ModelID:     ptr(42),
				PriceFrom:   ptr(1000),
				PriceTo:     ptr(5000),
				CantonID:    ptr(3),
				CityID:      ptr(77),
				State:       "used",
				ListingType: "sell",
				SortBy:      "price",
				SortOrder:   "asc",
				PerPage:     25,
				Page:        2,
			},
			contains: []string{
				"q=audi", "category_id=18", "brands=9", "models=42",
				"price_from=1000", "price_to=5000", "canton=3", "cities=77",
				"state=used", "listing_type=sell", "sort_by=price", "sort_order=asc",
				"per_page=25", "page=2",
			},
		},
		{
			name: "per_page clamps to max",
			query: domain.SearchQuery{
				PerPage: 500,
			},
			contains: []string{"per_page=100"},
		},
		{
			name: "per_page falls back to default when zero",
			query: domain.SearchQuery{
				PerPage: 0,
			},
			contains: []string{"per_page=40"},
		},
		{
			name: "page 1 is omitted",
			query: domain.SearchQuery{
				Page: 1,
			},
			absent: []string{"page="},
		},
		{
			name: "attributes are hex-encoded",
			query: domain.SearchQuery{
				Attributes: "Crvena:100-200",
			},
			contains: []string{
				"attr=" + hex.EncodeToString([]byte("Crvena:100-200")),
				"attr_encoded=1",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := buildSearchURL(tt.query)

			u, err := url.Parse(got)
			if err != nil {
				t.Fatalf("built URL does not parse: %v", err)
			}
			params := u.Query()
			for _, want := range tt.contains {
				if !strings.Contains(got, want) {
					t.Errorf("URL %q missing %q", got, want)
				}
			}
			for _, notWant := range tt.absent {
				key := strings.TrimSuffix(notWant, "=")
				if params.Has(key) {
					t.Errorf("URL %q unexpectedly contains param %q", got, key)
				}
			}
		})
	}
}
