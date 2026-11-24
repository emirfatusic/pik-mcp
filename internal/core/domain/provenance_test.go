package domain

import (
	"testing"
	"time"
)

func TestPriceConsistencyAndUnconfirmedWarnings(t *testing.T) {
	t.Run("confirmed price matches display_price", func(t *testing.T) {
		d := ListingDetail{
			ID:           81288014,
			Price:        350,
			DisplayPrice: "350 KM",
			ShowPrice:    true,
			CreatedAt:    1795033331,
			Date:         1795033331,
			PriceChanges: []PriceChange{{Price: 360, CreatedAt: 1795373323}},
		}
		p := PriceFromDetail(d)
		if p.Amount != 350 || p.Confirmed == nil || !*p.Confirmed {
			t.Fatalf("expected confirmed 350 KM, got %+v", p)
		}
		if p.Warning != "" {
			t.Errorf("unexpected warning: %q", p.Warning)
		}
		wantUpdated := time.Unix(1795373323, 0).UTC().Format(time.RFC3339)
		if p.PriceUpdatedAt == nil || *p.PriceUpdatedAt != wantUpdated {
			t.Errorf("PriceUpdatedAt = %v, want %s", p.PriceUpdatedAt, wantUpdated)
		}
		doc := NewDetailDoc(d)
		if len(doc.PriceChanges) != 1 || doc.PriceChanges[0].Price != 360 {
			t.Errorf("PriceChanges = %+v", doc.PriceChanges)
		}
	})

	t.Run("display_price mismatch marks unconfirmed with warning", func(t *testing.T) {
		d := ListingDetail{
			ID:           81288014,
			Price:        350,
			DisplayPrice: "360 KM",
			ShowPrice:    true,
		}
		p := PriceFromDetail(d)
		if p.Confirmed == nil || *p.Confirmed {
			t.Fatalf("expected Confirmed=false on display mismatch, got %+v", p)
		}
		if p.Warning == "" {
			t.Fatal("expected mismatch warning")
		}
	})

	t.Run("by-agreement price marks unconfirmed with warning", func(t *testing.T) {
		d := ListingDetail{
			ID:               99,
			Price:            0,
			DisplayPrice:     "Po dogovoru",
			PriceByAgreement: true,
		}
		p := PriceFromDetail(d)
		if !p.ByAgreement || p.Confirmed == nil || *p.Confirmed {
			t.Fatalf("expected unconfirmed by_agreement price, got %+v", p)
		}
		if p.Warning == "" {
			t.Fatal("expected warning for by_agreement price")
		}
	})

	t.Run("search vs detail price change records search_amount and warning", func(t *testing.T) {
		ad := Ad{ID: 81288014, Title: "Xiaomi 13T Pro", Price: 350, DisplayPrice: "350 KM", Available: true, Status: "active"}
		det := &ListingDetail{ID: 81288014, Title: "Xiaomi 13T Pro", Price: 360, DisplayPrice: "360 KM", Available: true, Status: "active"}
		item := NewSearchItem(ad, det)
		if item.Price.Amount != 360 || item.Price.SearchAmount == nil || *item.Price.SearchAmount != 350 {
			t.Fatalf("expected detail amount 360 and search_amount 350, got %+v", item.Price)
		}
		if item.Price.Warning == "" || len(item.Warnings) == 0 {
			t.Fatalf("expected discrepancy warning on item and price, got price=%+v warnings=%v", item.Price, item.Warnings)
		}
	})

	t.Run("no_shipping is not treated as delivery enabled", func(t *testing.T) {
		d := ListingDetail{ID: 70990585, Shipping: "no_shipping"}
		if d.HasDelivery() {
			t.Fatal("expected HasDelivery=false when Shipping is no_shipping")
		}
	})
}

func TestFieldFactsProvenanceAndMissingSemantics(t *testing.T) {
	// Phone listing with structured RAM + internal storage, explicit "Nema" warranty,
	// description-only battery mAh, and missing battery health %.
	ad := Ad{ID: 81288014, Title: "Xiaomi 13T Pro 512GB telefon", CategoryID: 31, State: "used"}
	det := &ListingDetail{
		ID:         81288014,
		Title:      "Xiaomi 13T Pro 512GB telefon",
		CategoryID: 31,
		State:      "used",
		Additional: Additional{
			Description: "Mobitel je u odličnom stanju. Kapacitet baterije: 5000 mAh.",
		},
		Attributes: []Attribute{
			{Code: "ram", Type: "string", Value: "12 GB"},
			{Code: "interna-memorija", Type: "string", Value: "512 GB"},
			{Code: "garancija", Type: "string", Value: "Nema"},
		},
	}

	facts := ExtractFieldFacts(ad, det)
	if facts["ram_gb"].Value != 12 || facts["ram_gb"].Source != FieldSourceAttribute || facts["ram_gb"].Confidence != ConfidenceHigh || facts["ram_gb"].Missing {
		t.Errorf("unexpected ram_gb fact: %+v", facts["ram_gb"])
	}
	if facts["storage_gb"].Value != 512 || facts["storage_gb"].Source != FieldSourceAttribute || facts["storage_gb"].Missing {
		t.Errorf("unexpected storage_gb fact: %+v", facts["storage_gb"])
	}
	if facts["warranty"].Value != "Nema" || facts["warranty"].Source != FieldSourceAttribute || facts["warranty"].Missing {
		t.Errorf("explicit 'Nema' warranty must not be marked missing: %+v", facts["warranty"])
	}
	if facts["battery_mah"].Value != 5000 || facts["battery_mah"].Source != FieldSourceDescription || facts["battery_mah"].Confidence != ConfidenceMedium {
		t.Errorf("description-only battery_mah should have description provenance: %+v", facts["battery_mah"])
	}
	if !facts["battery_health_pct"].Missing || facts["battery_health_pct"].Source != FieldSourceMissing || facts["battery_health_pct"].Display != MissingFieldDisplay {
		t.Errorf("unknown battery_health_pct must remain missing/'nije navedeno': %+v", facts["battery_health_pct"])
	}

	// Phone listing with NO warranty attribute and NO warranty mention stays missing (never "Nema").
	detNoWarranty := &ListingDetail{ID: 73653319, Title: "POCO F6 5G", CategoryID: 31}
	factsNoW := ExtractFieldFacts(Ad{ID: 73653319, Title: "POCO F6 5G", CategoryID: 31}, detNoWarranty)
	if !factsNoW["warranty"].Missing || factsNoW["warranty"].Display != MissingFieldDisplay {
		t.Errorf("unspecified warranty must be missing/'nije navedeno', got %+v", factsNoW["warranty"])
	}
}

func TestSortAdsSeparatesCreatedAtFromRenewedAt(t *testing.T) {
	ads := []Ad{
		{ID: 1, Title: "Old ad bumped today", CreatedAt: 1000, Date: 5000},
		{ID: 2, Title: "New ad never bumped", CreatedAt: 4000, Date: 4000},
	}

	byCreated := append([]Ad(nil), ads...)
	SortAds(byCreated, SortByCreatedAt, SortOrderDesc)
	if byCreated[0].ID != 2 {
		t.Errorf("SortByCreatedAt desc put ID %d first, want 2", byCreated[0].ID)
	}

	byRenewed := append([]Ad(nil), ads...)
	SortAds(byRenewed, SortByRenewedAt, SortOrderDesc)
	if byRenewed[0].ID != 1 {
		t.Errorf("SortByRenewedAt desc put ID %d first, want 1", byRenewed[0].ID)
	}
}
