package mcp

import "testing"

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
