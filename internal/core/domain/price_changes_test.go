package domain

import "testing"

func TestPriceUpdatedAtFallsBackToCreatedAt(t *testing.T) {
	d := ListingDetail{ID: 1, Price: 100, CreatedAt: 1765130290, Date: 1795000000}
	d.Additional.UpdatedAt = 1794000000 // an unrelated edit (photos, text)
	p := PriceFromDetail(d)
	if p.PriceUpdatedAt == nil || *p.PriceUpdatedAt != "2025-12-07T17:58:10Z" {
		t.Fatalf("price_updated_at = %v, want created_at", p.PriceUpdatedAt)
	}
	if p.PriceUpdatedAtSource != "created_at_fallback" {
		t.Fatalf("source = %q", p.PriceUpdatedAtSource)
	}
}

func TestPriceUpdatedAtFromHistory(t *testing.T) {
	d := ListingDetail{ID: 1, Price: 18500, CreatedAt: 1765130290,
		PriceChanges: []PriceChange{{Price: 25000, CreatedAt: 1767910686}, {Price: 20000, CreatedAt: 1795680337}}}
	p := PriceFromDetail(d)
	if p.PriceUpdatedAt == nil || *p.PriceUpdatedAt != "2026-11-26T08:05:37Z" || p.PriceUpdatedAtSource != "price_history" {
		t.Fatalf("price_updated_at = %v source=%q", p.PriceUpdatedAt, p.PriceUpdatedAtSource)
	}
}
