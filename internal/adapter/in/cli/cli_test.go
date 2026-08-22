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

func TestSearchCmdMapsFlagsToQuery(t *testing.T) {
	gw := &fakeGateway{}
	cmd := SearchCmd{
		Keyword:   "audi a4",
		Category:  intPtr(18),
		PriceFrom: intPtr(1000),
		PriceTo:   intPtr(5000),
		Page:      2,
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
	if q.Page != 2 {
		t.Errorf("page = %d", q.Page)
	}
}

func TestSearchCmdPrintsResults(t *testing.T) {
	gw := &fakeGateway{result: domain.SearchResult{
		Ads: []domain.Ad{
			{ID: 76710968, Title: "Lenovo ThinkPad P15", DisplayPrice: "1.850 KM", Date: 1787389065},
		},
		Meta: domain.SearchMeta{Total: 200, LastPage: 5, CurrentPage: 2, PerPage: 40},
	}}
	var out bytes.Buffer

	if err := (&SearchCmd{Keyword: "thinkpad", Page: 2}).Run(context.Background(), gw, &out); err != nil {
		t.Fatalf("Run: %v", err)
	}

	got := out.String()
	for _, want := range []string{
		"76710968", "1.850 KM", "Lenovo ThinkPad P15",
		"https://olx.ba/artikal/76710968",
		"page 2/5 — 200 results",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("output missing %q:\n%s", want, got)
		}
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
