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
	if len(res.Ads) != 3 {
		t.Fatalf("expected 3 available ads (active status regardless of raw available flag), got %d: %+v", len(res.Ads), res.Ads)
	}
	if res.Ads[0].ID != 1 || res.Ads[1].ID != 4 || res.Ads[2].ID != 5 {
		t.Fatalf("unexpected kept ad IDs: %+v", res.Ads)
	}

	// Pre-detail HasPrice filter should remove Price==0 while keeping active ads.
	pre := ApplyPreDetailFilters(ads, ListingFilters{
		Availability: AvailabilityAvailable,
		HasPrice:     true,
		ExcludeNoise: true,
	})
	if len(pre.Ads) != 2 || pre.Ads[0].ID != 1 || pre.Ads[1].ID != 4 {
		t.Fatalf("expected ads 1 and 4 after HasPrice+ExcludeNoise pre-filter, got %+v", pre.Ads)
	}

	soldRes := ApplyFilters(ads, nil, ListingFilters{Availability: AvailabilitySold})
	if len(soldRes.Ads) != 2 {
		t.Fatalf("expected 2 sold/inactive ads (IDs 2, 3), got %d", len(soldRes.Ads))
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

func TestDedupeCrossSellerDoesNotCollapseDistinctProperties(t *testing.T) {
	// Different properties in the same city with close area (43 vs 43.55 m2)
	// and close price (200k vs 195,975) must NOT collapse when address/rooms/floor/furnishing disagree.
	ads := []Ad{
		{ID: 1, CategoryID: 23, CityID: 37, CityName: "Tuzla", UserID: 10, Title: "Dvosoban stan 43,55 m2 Tuzla", Price: 195975, Status: "active"},
		{ID: 2, CategoryID: 23, CityID: 37, CityName: "Tuzla", UserID: 20, Title: "Stan novogradnjaTuzla", Price: 200000, Status: "active"},
		{ID: 3, CategoryID: 23, CityID: 37, CityName: "Tuzla", UserID: 30, Title: "Dvosoban stan Mosnik 43,55 m2", Price: 197000, Status: "active"},
	}
	details := map[int]*ListingDetail{
		1: {ID: 1, CategoryID: 23, Attributes: []Attribute{
			{Code: "kvadrata", Value: 43.55},
			{Code: "adresa", Value: "Amalije Lebeničnik bb, Mosnik"},
			{Code: "broj-soba", Value: "Dvosoban (2)"},
			{Code: "sprat", Value: "7"},
			{Code: "namjesten", Value: "Nenamješten"},
		}},
		2: {ID: 2, CategoryID: 23, Attributes: []Attribute{
			{Code: "kvadrata", Value: 43.0},
			{Code: "adresa", Value: "Brčanska Malta"},
			{Code: "broj-soba", Value: "Jednoiposoban (1.5)"},
			{Code: "sprat", Value: "3"},
			{Code: "namjesten", Value: "Namješten"},
		}},
		// True cross-seller duplicate of #1 (same Mosnik address, rooms, floor, furnishing).
		3: {ID: 3, CategoryID: 23, Attributes: []Attribute{
			{Code: "kvadrata", Value: 43.55},
			{Code: "adresa", Value: "Mosnik, Tuzla"},
			{Code: "broj-soba", Value: "Dvosoban (2)"},
			{Code: "sprat", Value: "7"},
			{Code: "namjesten", Value: "Nenamješten"},
		}},
	}

	filtered := ApplyFilters(ads, details, ListingFilters{})
	res := DedupeWithOptions(filtered.Ads, false, DedupeOptions{CrossSeller: true})
	if len(res.Ads) != 2 || res.Hidden != 1 {
		t.Fatalf("expected #3 collapsed into #1 and #2 kept separate, got len=%d hidden=%d", len(res.Ads), res.Hidden)
	}
	ids := map[int]bool{res.Ads[0].ID: true, res.Ads[1].ID: true}
	if !ids[1] || !ids[2] {
		t.Fatalf("expected IDs 1 and 2 to remain, got %+v", res.Ads)
	}

	// Card-only titles with explicit conflicting room types must not collapse either.
	cardOnly := []Ad{
		{ID: 10, CategoryID: 23, CityID: 37, UserID: 1, Title: "Garsonjera Tuzla 32 m2", Price: 140000},
		{ID: 11, CategoryID: 23, CityID: 37, UserID: 2, Title: "Dvosoban stan Tuzla 32 m2", Price: 141000},
	}
	for i := range cardOnly {
		cardOnly[i].Enrich()
	}
	cardRes := DedupeWithOptions(cardOnly, false, DedupeOptions{CrossSeller: true})
	if len(cardRes.Ads) != 2 {
		t.Fatalf("expected card-only garsonjera vs dvosoban not to collapse, got %d", len(cardRes.Ads))
	}

	// Mixed: one card-only ad with room count in title ("Dvosoban") and one selectively hydrated ad with conflicting Rooms ("Jednoiposoban (1.5)").
	a43 := 43.0
	mixed := []Ad{
		{ID: 20, CategoryID: 23, CityID: 37, UserID: 1, Title: "Dvosoban stan 43,55 m2 Tuzla", Price: 195975},
		{ID: 21, CategoryID: 23, CityID: 37, UserID: 2, Title: "Stan novogradnjaTuzla", Price: 200000, Rooms: "Jednoiposoban (1.5)", AreaM2: &a43},
	}
	mixed[0].Enrich()
	mixed[1].Enrich()
	mixedRes := DedupeWithOptions(mixed, false, DedupeOptions{CrossSeller: true})
	if len(mixedRes.Ads) != 2 {
		t.Fatalf("expected mixed card room title vs hydrated Rooms not to collapse, got %d", len(mixedRes.Ads))
	}
}

func TestEvaluateUnitDealsAdjustsLargeTerrace(t *testing.T) {
	ads := []Ad{
		// Penthouse: 140m2 total includes 78m2 terrace -> indoor 62m2 -> ~5161 KM/m2 (NOT a deal!).
		{ID: 1, CategoryID: 23, CityID: 37, Title: "Penthouse 140 m2", Price: 320000, Status: "active"},
		// Normal flat with small 9m2 balcony (excluded from 71m2) -> 4450 KM/m2.
		{ID: 2, CategoryID: 23, CityID: 37, Title: "Trosoban stan 71 m2", Price: 316000, Status: "active"},
		{ID: 3, CategoryID: 23, CityID: 37, Title: "Stan 80 m2", Price: 360000, Status: "active"},
		{ID: 4, CategoryID: 23, CityID: 37, Title: "Stan 70 m2", Price: 350000, Status: "active"},
		// Genuine deal: 60 m2 at 210000 KM = 3500 KM/m2 (vs median ~4805 -> ~27% below market).
		{ID: 5, CategoryID: 23, CityID: 37, Title: "Stan 60 m2", Price: 210000, Status: "active"},
	}
	details := map[int]*ListingDetail{
		1: {ID: 1, CategoryID: 23, Attributes: []Attribute{
			{Code: "kvadrata", Value: 140.0},
			{Code: "kvadratura-balkona", Value: 78.0},
			{Code: "stanje", Value: "Novogradnja"},
		}},
		2: {ID: 2, CategoryID: 23, Attributes: []Attribute{
			{Code: "kvadrata", Value: 71.0},
			{Code: "kvadratura-balkona", Value: 9.0},
			{Code: "stanje", Value: "Novogradnja"},
		}},
		3: {ID: 3, CategoryID: 23, Attributes: []Attribute{{Code: "kvadrata", Value: 80.0}, {Code: "stanje", Value: "Novogradnja"}}},
		4: {ID: 4, CategoryID: 23, Attributes: []Attribute{{Code: "kvadrata", Value: 70.0}, {Code: "stanje", Value: "Novogradnja"}}},
		5: {ID: 5, CategoryID: 23, Attributes: []Attribute{{Code: "kvadrata", Value: 60.0}, {Code: "stanje", Value: "Novogradnja"}}},
	}

	deals := EvaluateUnitDeals(ads, details, 10, 10)
	for _, d := range deals {
		if d.ID == 1 {
			t.Fatalf("terrace-inflated penthouse (ID 1) must not appear as a below-market deal: %+v", d)
		}
	}
	if len(deals) == 0 || deals[0].ID != 5 {
		t.Fatalf("expected genuine deal ID 5 to rank first, got %+v", deals)
	}
}
