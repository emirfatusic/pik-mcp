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

// listing72810915 mirrors live PIK data of 2026-11-30: PIK lists price_history
// newest first and each entry holds the price before the change.
func listing72810915() ListingDetail {
	return ListingDetail{ID: 72810915, Price: 18500, CreatedAt: 1765130290,
		PriceChanges: []PriceChange{
			{Price: 20000, CreatedAt: 1795680337},
			{Price: 23000, CreatedAt: 1793134844},
			{Price: 0, CreatedAt: 1776431026},
			{Price: 25000, CreatedAt: 1767910686},
		}}
}

func TestPriceChangesFromToSortedAndCurrent(t *testing.T) {
	doc := NewDetailDoc(listing72810915())
	want := []struct {
		at      string
		from    float64
		to      float64
		fromAgr bool
		toAgr   bool
	}{
		{"2026-01-08T22:18:06Z", 25000, 0, false, true},
		{"2026-04-17T13:03:46Z", 0, 23000, true, false},
		{"2026-10-27T21:00:44Z", 23000, 20000, false, false},
		{"2026-11-26T08:05:37Z", 20000, 18500, false, false},
	}
	if len(doc.PriceChanges) != len(want) {
		t.Fatalf("changes = %+v", doc.PriceChanges)
	}
	for i, w := range want {
		c := doc.PriceChanges[i]
		if c.ChangedAt == nil || *c.ChangedAt != w.at || c.FromPrice != w.from || c.ToPrice == nil || *c.ToPrice != w.to ||
			c.FromByAgreement != w.fromAgr || c.ToByAgreement != w.toAgr || c.Price != w.from {
			t.Fatalf("change %d = %+v (to=%v), want %+v", i, c, c.ToPrice, w)
		}
		if c.PossibleTypo {
			t.Fatalf("change %d must not be flagged as typo: %+v", i, c)
		}
	}
}

func TestPriceChangesByAgreementAndTypo(t *testing.T) {
	d := ListingDetail{ID: 2, Price: 2500, PriceChanges: []PriceChange{{Price: 25000, CreatedAt: 1767910686}}}
	doc := NewDetailDoc(d)
	if len(doc.PriceChanges) != 1 || !doc.PriceChanges[0].PossibleTypo {
		t.Fatalf("25000 -> 2500 must be flagged as a possible typo: %+v", doc.PriceChanges)
	}
}

func TestPriceChangesEmptyArray(t *testing.T) {
	doc := NewDetailDoc(ListingDetail{ID: 3, Price: 100})
	shaped, err := CompactDetailDoc(doc, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	m := shaped.(map[string]any)
	if v, ok := m["price_changes"].([]any); !ok || len(v) != 0 {
		t.Fatalf("compact detail must always carry price_changes ([] when none): %#v", m["price_changes"])
	}
	shaped, _ = CompactDetailDoc(doc, []string{"id", "price_changes"}, false)
	if v, ok := shaped.(map[string]any)["price_changes"].([]any); !ok || len(v) != 0 {
		t.Fatalf("projected price_changes must be []: %#v", shaped)
	}
}
