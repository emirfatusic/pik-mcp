package mcp

import (
	"context"
	"strings"
	"testing"

	"github.com/mustafaGlobal/pik-mcp/internal/core/domain"
)

func TestSearchArgsToQuery(t *testing.T) {
	q := searchArgs{}.toQuery()
	if q.CategoryID != nil || q.PriceFrom != nil || q.CityID != nil {
		t.Errorf("zero args must map to nil filters: %+v", q)
	}

	q = searchArgs{
		Keyword:     "audi a4",
		CategoryID:  18,
		BrandID:     7,
		PriceTo:     15000,
		CantonID:    9,
		State:       "used",
		ListingType: "sell",
		SortBy:      "renewed_at",
		SortOrder:   "desc",
		PerPage:     30,
		Page:        3,
	}.toQuery()

	if q.Keyword != "audi a4" || q.Page != 3 {
		t.Errorf("keyword/page not mapped: %+v", q)
	}
	if q.CategoryID == nil || *q.CategoryID != 18 {
		t.Errorf("category = %v", q.CategoryID)
	}
	if q.BrandID == nil || *q.BrandID != 7 {
		t.Errorf("brand = %v", q.BrandID)
	}
	if q.PriceTo == nil || *q.PriceTo != 15000 {
		t.Errorf("price to = %v", q.PriceTo)
	}
	if q.CantonID == nil || *q.CantonID != 9 {
		t.Errorf("canton = %v", q.CantonID)
	}
	if q.State != "used" || q.ListingType != "sell" {
		t.Errorf("state/listing type = %q/%q", q.State, q.ListingType)
	}
	if q.SortBy != "renewed_at" || q.SortOrder != "desc" {
		t.Errorf("sort = %q/%q", q.SortBy, q.SortOrder)
	}
	if q.PerPage != 30 {
		t.Errorf("per page = %d", q.PerPage)
	}
	// Unset fields stay nil.
	if q.ModelID != nil || q.PriceFrom != nil || q.CityID != nil {
		t.Errorf("unset fields must stay nil: %+v", q)
	}
}

type stubGateway struct {
	result domain.SearchResult
	attrs  []domain.CategoryAttribute
	detail domain.ListingDetail
}

func (s *stubGateway) SearchAds(context.Context, domain.SearchQuery) (domain.SearchResult, error) {
	return s.result, nil
}
func (s *stubGateway) Listing(context.Context, int) (domain.ListingDetail, error) {
	return s.detail, nil
}
func (s *stubGateway) Categories(context.Context) ([]domain.Category, error) { return nil, nil }
func (s *stubGateway) CategoryAttributes(context.Context, int) ([]domain.CategoryAttribute, error) {
	return s.attrs, nil
}
func (s *stubGateway) Locations(context.Context) ([]domain.Country, error) { return nil, nil }
func (s *stubGateway) Cities(context.Context, int) ([]domain.City, error)  { return nil, nil }
func (s *stubGateway) Brands(context.Context, int) ([]domain.Brand, domain.BrandMeta, error) {
	return nil, domain.BrandMeta{}, nil
}
func (s *stubGateway) Models(context.Context, int, int) ([]domain.Model, error) { return nil, nil }

func TestRunMCPSearchAvailabilityAndValidation(t *testing.T) {
	gw := &stubGateway{
		attrs: []domain.CategoryAttribute{
			{ID: 7, Type: "enum", Name: "gorivo", DisplayName: "Gorivo", Options: []string{"Dizel", "Benzin"}},
		},
		result: domain.SearchResult{
			Ads: []domain.Ad{
				{ID: 1, Title: "available", Price: 1000, Available: true, Status: "active"},
				{ID: 2, Title: "sold", Price: 900, Available: false, Status: "active"},
			},
			Meta: domain.SearchMeta{Total: 2, LastPage: 1, CurrentPage: 1, PerPage: 40},
		},
	}
	doc, err := runMCPSearch(context.Background(), gw, searchArgs{CategoryID: 18, Attributes: "gorivo:benzin"})
	if err != nil {
		t.Fatalf("runMCPSearch: %v", err)
	}
	if doc.SchemaVersion != domain.SchemaVersion {
		t.Errorf("schema = %d", doc.SchemaVersion)
	}
	if len(doc.Items) != 1 || doc.Items[0].ID != 1 {
		t.Errorf("available-only items = %+v", doc.Items)
	}
	if doc.Meta.Total != 2 {
		t.Errorf("meta = %+v", doc.Meta)
	}

	_, err = runMCPSearch(context.Background(), gw, searchArgs{CategoryID: 18, Attributes: "gorivo:nuklearno"})
	if err == nil || !strings.Contains(err.Error(), "Dizel") {
		t.Errorf("unknown value error = %v", err)
	}
	_, err = runMCPSearch(context.Background(), gw, searchArgs{Attributes: "gorivo:benzin"})
	if err == nil {
		t.Error("attributes without category must fail")
	}
}

func TestRunMCPSearchAllPagesDedupe(t *testing.T) {
	gw := &stubGateway{
		attrs: nil,
		result: domain.SearchResult{
			Ads:  []domain.Ad{{ID: 1, Title: "one", Price: 1000, Available: true, Status: "active"}},
			Meta: domain.SearchMeta{Total: 2, LastPage: 1, CurrentPage: 1, PerPage: 40},
		},
	}
	// all_pages must respect the API's last_page and not loop forever.
	doc, err := runMCPSearch(context.Background(), gw, searchArgs{AllPages: true, MaxPages: 5})
	if err != nil {
		t.Fatalf("runMCPSearch: %v", err)
	}
	if len(doc.Items) != 1 {
		t.Errorf("items = %+v", doc.Items)
	}
}
