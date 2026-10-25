package cli

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/mustafaGlobal/pik-mcp/internal/adapter/out/olx"
	"github.com/mustafaGlobal/pik-mcp/internal/core/domain"
)

// fakeGateway implements port.OlxGateway with canned responses and
// records the search query it was called with.
type fakeGateway struct {
	result   domain.SearchResult
	err      error
	gotQuery domain.SearchQuery
}

func (f *fakeGateway) SearchAds(_ context.Context, q domain.SearchQuery) (domain.SearchResult, error) {
	f.gotQuery = q
	return f.result, f.err
}

func (f *fakeGateway) Listing(context.Context, int) (domain.ListingDetail, error) {
	return domain.ListingDetail{}, f.err
}

func (f *fakeGateway) Categories(context.Context) ([]domain.Category, error) {
	return []domain.Category{
		{ID: 1, Name: "Vozila", SubCategories: []domain.Category{
			{ID: 18, Name: "Automobili"},
		}},
		{ID: 5, Name: "Tehnika"},
	}, nil
}

func (f *fakeGateway) CategoryAttributes(context.Context, int) ([]domain.CategoryAttribute, error) {
	return nil, nil
}

func (f *fakeGateway) Locations(context.Context) ([]domain.Country, error) { return nil, nil }

func (f *fakeGateway) Cities(context.Context, int) ([]domain.City, error) { return nil, nil }

func (f *fakeGateway) Brands(context.Context, int) ([]domain.Brand, domain.BrandMeta, error) {
	return nil, domain.BrandMeta{}, nil
}

func (f *fakeGateway) Models(context.Context, int, int) ([]domain.Model, error) { return nil, nil }

func intPtr(i int) *int { return &i }

func TestDefaultToSearch(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want []string
	}{
		{
			name: "bare keyword becomes search",
			args: []string{"olx", "audi"},
			want: []string{"olx", "search", "audi"},
		},
		{
			name: "keyword with flags becomes search",
			args: []string{"olx", "audi", "--price-to", "5000"},
			want: []string{"olx", "search", "audi", "--price-to", "5000"},
		},
		{
			name: "known command untouched",
			args: []string{"olx", "categories"},
			want: []string{"olx", "categories"},
		},
		{
			name: "explicit search untouched",
			args: []string{"olx", "search", "audi"},
			want: []string{"olx", "search", "audi"},
		},
		{
			name: "flag first untouched",
			args: []string{"olx", "--help"},
			want: []string{"olx", "--help"},
		},
		{
			name: "no args untouched",
			args: []string{"olx"},
			want: []string{"olx"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := defaultToSearch(tt.args)
			if strings.Join(got, " ") != strings.Join(tt.want, " ") {
				t.Errorf("got %v, want %v", got, tt.want)
			}
		})
	}
}

func TestSearchCmdMapsFlagsToQuery(t *testing.T) {
	gw := &fakeGateway{}
	state := "used"
	listingType := "sell"
	sortBy := "price"
	sortOrder := "asc"
	cmd := SearchCmd{
		Keyword:     "audi a4",
		Category:    intPtr(18),
		PriceFrom:   intPtr(1000),
		PriceTo:     intPtr(5000),
		State:       &state,
		ListingType: &listingType,
		SortBy:      &sortBy,
		SortOrder:   &sortOrder,
		PerPage:     25,
		Page:        2,
	}

	if err := cmd.Run(context.Background(), gw, &bytes.Buffer{}); err != nil {
		t.Fatalf("Run: %v", err)
	}

	q := gw.gotQuery
	if q.Keyword != "audi a4" {
		t.Errorf("keyword = %q", q.Keyword)
	}
	if q.CategoryID == nil || *q.CategoryID != 18 {
		t.Errorf("category = %v", q.CategoryID)
	}
	if q.PriceFrom == nil || *q.PriceFrom != 1000 {
		t.Errorf("price from = %v", q.PriceFrom)
	}
	if q.PriceTo == nil || *q.PriceTo != 5000 {
		t.Errorf("price to = %v", q.PriceTo)
	}
	if q.State != "used" {
		t.Errorf("state = %q", q.State)
	}
	if q.ListingType != "sell" {
		t.Errorf("listing type = %q", q.ListingType)
	}
	if q.SortBy != "price" {
		t.Errorf("sort by = %q", q.SortBy)
	}
	if q.SortOrder != "asc" {
		t.Errorf("sort order = %q", q.SortOrder)
	}
	if q.PerPage != 25 {
		t.Errorf("per page = %d", q.PerPage)
	}
	if q.Page != 2 {
		t.Errorf("page = %d", q.Page)
	}
}

func TestSearchCmdPrintsResults(t *testing.T) {
	gw := &fakeGateway{result: domain.SearchResult{
		Ads: []domain.Ad{
			{ID: 76710968, Title: "Lenovo ThinkPad P15", State: "used", DisplayPrice: "1.850 KM", Date: 1787389065},
		},
		Meta: domain.SearchMeta{Total: 200, LastPage: 5, CurrentPage: 2, PerPage: 40},
	}}
	var out bytes.Buffer

	cmd := &SearchCmd{Keyword: "thinkpad", Page: 2, Category: intPtr(39)}
	if err := cmd.Run(context.Background(), gw, &out); err != nil {
		t.Fatalf("Run: %v", err)
	}

	got := out.String()
	for _, want := range []string{
		"NAME", "STATE", "PRICE", "LINK",
		"Lenovo ThinkPad P15", "used", "1.850 KM",
		"https://olx.ba/artikal/76710968",
		"page 2/5 — 200 results",
		"next page: olx search thinkpad -c 39 -p 3",
		"prev page: olx search thinkpad -c 39 -p 1",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("output missing %q:\n%s", want, got)
		}
	}

	// Column order: name before price before link.
	row := strings.Split(strings.TrimSpace(got), "\n")[1]
	if !(strings.Index(row, "Lenovo") < strings.Index(row, "1.850 KM") &&
		strings.Index(row, "1.850 KM") < strings.Index(row, "https://")) {
		t.Errorf("columns out of order: %q", row)
	}
}

func TestSearchCmdEmptyResult(t *testing.T) {
	gw := &fakeGateway{result: domain.SearchResult{}}
	var out bytes.Buffer

	if err := (&SearchCmd{Keyword: "zzz"}).Run(context.Background(), gw, &out); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if !strings.Contains(out.String(), "no results") {
		t.Errorf("expected 'no results', got %q", out.String())
	}
}

func TestSearchCmdPropagatesGatewayError(t *testing.T) {
	gw := &fakeGateway{err: olx.ErrRateLimited}

	err := (&SearchCmd{Keyword: "audi"}).Run(context.Background(), gw, &bytes.Buffer{})
	if !errors.Is(err, olx.ErrRateLimited) {
		t.Errorf("expected ErrRateLimited, got %v", err)
	}
}

func TestCategoriesCmdPrintsTree(t *testing.T) {
	gw := &fakeGateway{}
	var out bytes.Buffer

	if err := (&CategoriesCmd{}).Run(context.Background(), gw, &out); err != nil {
		t.Fatalf("Run: %v", err)
	}

	got := out.String()
	for _, want := range []string{"[1] Vozila", "  [18] Automobili", "[5] Tehnika"} {
		if !strings.Contains(got, want) {
			t.Errorf("output missing %q:\n%s", want, got)
		}
	}
}
