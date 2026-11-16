package domain

import "testing"

func TestIsRealEstateCategoryAndAvailability(t *testing.T) {
	if !IsRealEstateCategory(23) || !IsRealEstateCategory(24) || !IsRealEstateCategory(29) {
		t.Fatal("expected apartments, houses, and land categories to be recognised as real estate")
	}
	if IsRealEstateCategory(18) || IsRealEstateCategory(0) {
		t.Fatal("did not expect non-real-estate categories to match")
	}

	ads := []Ad{
		{ID: 1, CategoryID: 23, Available: false, Status: "active", Price: 180000, Title: "Stan 60 m2 Tuzla"},
		{ID: 2, CategoryID: 23, Available: false, Status: "reserved", Price: 180000, Title: "Rezervisan stan 60 m2"},
		{ID: 3, CategoryID: 23, Available: false, Status: "sold", Price: 180000, Title: "Prodat stan"},
		{ID: 4, CategoryID: 18, Available: false, Status: "active", Price: 25000, Title: "VW Golf"},
		{ID: 5, CategoryID: 24, Available: true, Status: "active", Price: 0, Title: "Kuca 120 m2"},
	}

	res := ApplyFilters(ads, nil, ListingFilters{Availability: AvailabilityAvailable})
	if len(res.Ads) != 2 {
		t.Fatalf("expected 2 available ads (active real estate), got %d: %+v", len(res.Ads), res.Ads)
	}
	if res.Ads[0].ID != 1 || res.Ads[1].ID != 5 {
		t.Fatalf("unexpected kept ad IDs: %+v", res.Ads)
	}

	// Pre-detail HasPrice filter should remove Price==0 while keeping active real estate.
	pre := ApplyPreDetailFilters(ads, ListingFilters{
		Availability: AvailabilityAvailable,
		HasPrice:     true,
		ExcludeNoise: true,
	})
	if len(pre.Ads) != 1 || pre.Ads[0].ID != 1 {
		t.Fatalf("expected only ad 1 after HasPrice+ExcludeNoise pre-filter, got %+v", pre.Ads)
	}

	soldRes := ApplyFilters(ads, nil, ListingFilters{Availability: AvailabilitySold})
	if len(soldRes.Ads) != 3 {
		t.Fatalf("expected 3 sold/inactive ads (IDs 2, 3, 4), got %d", len(soldRes.Ads))
	}

	ps := ComputePriceStats([]Ad{ads[0], ads[2], ads[4]})
	if ps == nil || ps.Active == nil || ps.Active.Count != 1 || ps.Sold == nil || ps.Sold.Count != 1 {
		t.Fatalf("expected active real estate (ID 1) in Active stats and sold (ID 3) in Sold stats, got %+v", ps)
	}
}

func TestExtractAreaM2AndTypoCorrection(t *testing.T) {
	ad := Ad{ID: 10, Title: "Kuca Tuzla 308 m2", Price: 245000, CategoryID: 24}
	d := &ListingDetail{
		ID: 10,
		Attributes: []Attribute{
			{Code: "kvadrata", Type: "number", Value: float64(3082)},
		},
	}
	area, mismatch := ExtractAreaM2(ad, d)
	if !mismatch || area == nil || *area != 308 {
		t.Fatalf("expected 10x typo correction to 308 m2 with mismatch=true, got area=%v mismatch=%v", area, mismatch)
	}
	pm2 := PricePerM2(ad, d)
	if pm2 == nil || *pm2 < 795 || *pm2 > 796 {
		t.Fatalf("expected ~795.45 KM/m2, got %v", pm2)
	}

	// Normal structured area takes precedence when not a 10x typo.
	d2 := &ListingDetail{
		ID: 11,
		Attributes: []Attribute{
			{Code: "kvadrata", Type: "number", Value: float64(82)},
		},
	}
	ad2 := Ad{ID: 11, Title: "Stan centar", Price: 205000, CategoryID: 23}
	area2, mismatch2 := ExtractAreaM2(ad2, d2)
	if mismatch2 || area2 == nil || *area2 != 82 {
		t.Fatalf("expected exact detail area 82 without mismatch, got %v %v", area2, mismatch2)
	}
}

func TestMatchesWrongCityAndSortByPricePerM2(t *testing.T) {
	others := []string{"Lukavac", "Živinice", "Sarajevo", "Kiseljak", "Centar", "Jezero"}
	targets := []string{"Tuzla"}

	// Kiseljak / Centar / Jezero are ambiguous neighborhood/landscape words inside Tuzla.
	ambiguous := Ad{ID: 1, Title: "Vikendica Kiseljak kod Panonskog jezera u Tuzli"}
	if MatchesWrongCity(ambiguous, nil, targets, others) {
		t.Fatal("did not expect ambiguous neighborhood/word matches to be flagged as wrong city")
	}

	wrongTitle := Ad{ID: 2, Title: "Kuca Lukavac centar 120 m2"}
	if !MatchesWrongCity(wrongTitle, nil, targets, others) {
		t.Fatal("expected Lukavac in title to trigger wrong-city filter for Tuzla")
	}

	wrongAddr := Ad{ID: 3, Title: "Kuca u blizini grada 100 m2"}
	wrongDetail := &ListingDetail{
		ID:         3,
		Attributes: []Attribute{{Code: "adresa", Value: "Živinice, Magistralni put"}},
	}
	if !MatchesWrongCity(wrongAddr, wrongDetail, targets, others) {
		t.Fatal("expected Zivinice in adresa attribute to trigger wrong-city filter")
	}

	// SortByPricePerM2 ordering (cheapest KM/m2 first, missing last).
	a1 := Ad{ID: 1, Title: "Stan 50 m2", Price: 150000} // 3000 KM/m2
	a2 := Ad{ID: 2, Title: "Stan 80 m2", Price: 160000} // 2000 KM/m2
	a3 := Ad{ID: 3, Title: "Stan bez kvadrature", Price: 100000}
	ads := []Ad{a1, a3, a2}
	for i := range ads {
		ads[i].Enrich()
	}
	SortAds(ads, SortByPricePerM2, "asc")
	if ads[0].ID != 2 || ads[1].ID != 1 || ads[2].ID != 3 {
		t.Fatalf("unexpected SortByPricePerM2 order: [%d, %d, %d]", ads[0].ID, ads[1].ID, ads[2].ID)
	}
}

func TestDedupeCrossSellerAndUnitDeals(t *testing.T) {
	ads := []Ad{
		{ID: 1, CategoryID: 23, CityID: 120, UserID: 10, Title: "Trosoban stan Slatina 75 m2", Price: 225000, Available: false, Status: "active"},
		{ID: 2, CategoryID: 23, CityID: 120, UserID: 99, Title: "Agencija prodaje stan 75m2 Slatina", Price: 227000, Available: false, Status: "active"},
		{ID: 3, CategoryID: 23, CityID: 120, UserID: 101, Title: "Stan Bulevar 75 m2", Price: 280000, Available: false, Status: "active"},
		{ID: 4, CategoryID: 23, CityID: 120, UserID: 102, Title: "Stan Irac 75 m2", Price: 290000, Available: false, Status: "active"},
		{ID: 5, CategoryID: 23, CityID: 120, UserID: 103, Title: "Stan Stupine 75 m2", Price: 300000, Available: false, Status: "active"},
		{ID: 6, CategoryID: 23, CityID: 120, UserID: 104, Title: "Stan Sjenjak 80 m2", Price: 160000, Available: false, Status: "active"},
	}
	for i := range ads {
		ads[i].Enrich()
	}

	// Default dedupe does NOT merge different UserIDs with different titles.
	standard := DedupeWithOptions(ads, false, DedupeOptions{})
	if len(standard.Ads) != 6 {
		t.Fatalf("expected standard dedupe to keep all 6 ads, got %d", len(standard.Ads))
	}

	// Cross-seller dedupe collapses ads 1 & 2 (same category, city, ~75m2, price within 3%).
	cross := DedupeWithOptions(ads, false, DedupeOptions{CrossSeller: true})
	if len(cross.Ads) != 5 || cross.Hidden != 1 {
		t.Fatalf("expected cross-seller dedupe to collapse 1 duplicate (keep 5), got len=%d hidden=%d", len(cross.Ads), cross.Hidden)
	}

	details := map[int]*ListingDetail{
		1: {ID: 1, Attributes: []Attribute{{Code: "stanje", Value: "Renovirano"}}},
		3: {ID: 3, Attributes: []Attribute{{Code: "stanje", Value: "Renovirano"}}},
		4: {ID: 4, Attributes: []Attribute{{Code: "stanje", Value: "Renovirano"}}},
		5: {ID: 5, Attributes: []Attribute{{Code: "stanje", Value: "Renovirano"}}},
		6: {ID: 6, Attributes: []Attribute{{Code: "stanje", Value: "Potrebno renoviranje"}}},
	}

	// With >= 15% discount, Ad 6 (2000 KM/m2, fallback to cat:23 peers because only 1 "Potrebno renoviranje")
	// and Ad 1 (3000 KM/m2 vs Renovirano median) should behave predictably.
	// Peers in cat:23 have unit prices [2000, 3000, 3733.33, 3866.67, 4000], median = 3733.33.
	deals := EvaluateUnitDeals(cross.Ads, details, 15, 10)
	if len(deals) == 0 || deals[0].ID != 6 {
		t.Fatalf("expected Ad 6 (2000 KM/m2) to be top unit deal, got %+v", deals)
	}
	if deals[0].BenchmarkUnit != "KM/m2" || deals[0].VsMarketPct < 40 {
		t.Fatalf("unexpected deal metrics for Ad 6: %+v", deals[0])
	}
	// Ad 1 shares condition "Renovirano" with 4 peers [3000, 3733.33, 3866.67, 4000] -> median 3800, discount ~21.05%.
	if len(deals) < 2 || deals[1].ID != 1 || deals[1].Condition != "Renovirano" {
		t.Fatalf("expected Ad 1 conditioned on Renovirano as 2nd deal, got %+v", deals)
	}
}
