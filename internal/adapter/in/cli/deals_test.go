package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"
	"unicode/utf8"

	"github.com/mustafaGlobal/pik-mcp/internal/core/domain"
)

type multiQueryGateway struct {
	fakeGateway
	cats     []domain.Category
	searchFn func(q domain.SearchQuery) domain.SearchResult
}

func (g *multiQueryGateway) Categories(_ context.Context) ([]domain.Category, error) {
	return g.cats, nil
}

func (g *multiQueryGateway) SearchAds(_ context.Context, q domain.SearchQuery) (domain.SearchResult, error) {
	return g.searchFn(q), nil
}

func TestSearchMultiCategoryPriceStatsAndFilters(t *testing.T) {
	orig := 500.0
	gw := &multiQueryGateway{
		cats: []domain.Category{
			{ID: 31, Name: "Mobiteli"},
			{ID: 39, Name: "Laptopi"},
		},
		searchFn: func(q domain.SearchQuery) domain.SearchResult {
			if q.CategoryID != nil && *q.CategoryID == 31 {
				return domain.SearchResult{
					Ads: []domain.Ad{
						{ID: 1, Title: "Honor Magic5 Lite", CategoryID: 31, Price: 400, HasDiscount: true, OriginalPrice: &orig, Status: "active", Available: true},
						{ID: 2, Title: "iPhone 13 za dijelove", CategoryID: 31, Price: 150, Status: "active", Available: true},
					},
					Meta: domain.SearchMeta{Total: 2, LastPage: 1},
				}
			}
			return domain.SearchResult{
				Ads: []domain.Ad{
					{ID: 3, Title: "ThinkPad X13", CategoryID: 39, Price: 450, Status: "active", Available: true},
				},
				Meta: domain.SearchMeta{Total: 1, LastPage: 1},
			}
		},
	}

	var out bytes.Buffer
	cmd := &SearchCmd{
		Category:     []string{"31,39"},
		ExcludeNoise: true,
		PriceStats:   true,
		OutputFlags:  OutputFlags{JSON: true, Quiet: true},
	}
	if err := cmd.Run(context.Background(), gw, &out); err != nil {
		t.Fatalf("Run: %v", err)
	}
	var doc domain.SearchDocument
	if err := json.Unmarshal(out.Bytes(), &doc); err != nil {
		t.Fatalf("JSON: %v\n%s", err, out.String())
	}
	if len(doc.Items) != 2 {
		t.Fatalf("items = %d, want 2 (noise filtered)", len(doc.Items))
	}
	if doc.Meta.PriceStats == nil || doc.Meta.PriceStats.Median != 425 {
		t.Fatalf("price_stats = %+v", doc.Meta.PriceStats)
	}
	if doc.Items[0].Category == nil || doc.Items[0].Category.Name != "Mobiteli" {
		t.Fatalf("item[0].Category = %+v", doc.Items[0].Category)
	}

	var slimOut bytes.Buffer
	cmd.OutputFlags.Slim = true
	if err := cmd.Run(context.Background(), gw, &slimOut); err != nil {
		t.Fatalf("slim Run: %v", err)
	}
	var slimDoc map[string]any
	if err := json.Unmarshal(slimOut.Bytes(), &slimDoc); err != nil {
		t.Fatalf("slim JSON: %v\n%s", err, slimOut.String())
	}
	if slimDoc["schema_version"] != float64(domain.SchemaVersion) {
		t.Fatalf("top schema_version = %#v", slimDoc["schema_version"])
	}
	slimItems := slimDoc["items"].([]any)
	first := slimItems[0].(map[string]any)
	for _, omitted := range []string{"year", "km", "fuel", "detail", "images", "schema_version"} {
		if _, exists := first[omitted]; exists {
			t.Errorf("expected --slim to omit %q, got %#v", omitted, first[omitted])
		}
	}
}

func TestDealsCmdMarketBenchmark(t *testing.T) {
	gw := &multiQueryGateway{
		cats: []domain.Category{{ID: 39, Name: "Laptopi"}},
		searchFn: func(q domain.SearchQuery) domain.SearchResult {
			if q.Keyword == "" {
				return domain.SearchResult{
					Ads: []domain.Ad{
						{ID: 10, Title: "Lenovo ThinkPad X13 4650U", CategoryID: 39, Price: 450, Status: "active", Available: true},
						{ID: 11, Title: "Lenovo ThinkPad T14 10310U", CategoryID: 39, Price: 700, Status: "active", Available: true},
					},
					Meta: domain.SearchMeta{Total: 2, LastPage: 1},
				}
			}
			if q.Keyword == "Lenovo ThinkPad X13" {
				return domain.SearchResult{
					Ads: []domain.Ad{
						{ID: 10, Title: "Lenovo ThinkPad X13", CategoryID: 39, Price: 450, Status: "active", Available: true},
						{ID: 101, Title: "Lenovo ThinkPad X13", CategoryID: 39, Price: 750, Status: "active", Available: true},
						{ID: 102, Title: "Lenovo ThinkPad X13", CategoryID: 39, Price: 800, Status: "active", Available: true},
					},
				}
			}
			return domain.SearchResult{
				Ads: []domain.Ad{
					{ID: 11, Title: "Lenovo ThinkPad T14", CategoryID: 39, Price: 700, Status: "active", Available: true},
					{ID: 201, Title: "Lenovo ThinkPad T14", CategoryID: 39, Price: 720, Status: "active", Available: true},
					{ID: 202, Title: "Lenovo ThinkPad T14", CategoryID: 39, Price: 740, Status: "active", Available: true},
				},
			}
		},
	}

	var out bytes.Buffer
	cmd := &DealsCmd{
		Category:      []string{"39"},
		MinDiscount:   20,
		MaxCandidates: 10,
		Limit:         5,
		OutputFlags:   OutputFlags{JSON: true, Quiet: true},
	}
	if err := cmd.Run(context.Background(), gw, &out); err != nil {
		t.Fatalf("DealsCmd.Run: %v", err)
	}
	var doc DealsDocument
	if err := json.Unmarshal(out.Bytes(), &doc); err != nil {
		t.Fatalf("JSON: %v\n%s", err, out.String())
	}
	if len(doc.Items) != 1 || doc.Items[0].ID != 10 {
		t.Fatalf("deals = %+v, want only ID 10", doc.Items)
	}
	if doc.Items[0].MarketMedian != 750 || doc.Items[0].VsMarketPct != 40 {
		t.Fatalf("deal stats = %+v", doc.Items[0])
	}
}

type realEstateGateway struct {
	fakeGateway
	mu           sync.Mutex
	listingCalls []int
	details      map[int]domain.ListingDetail
	searchFn     func(q domain.SearchQuery) domain.SearchResult
	attrs        []domain.CategoryAttribute
}

func (g *realEstateGateway) Categories(_ context.Context) ([]domain.Category, error) {
	return []domain.Category{{ID: 23, Name: "Stanovi i apartmani"}, {ID: 24, Name: "Kuće"}}, nil
}

func (g *realEstateGateway) CategoryAttributes(_ context.Context, _ int) ([]domain.CategoryAttribute, error) {
	return g.attrs, nil
}

func (g *realEstateGateway) Locations(_ context.Context) ([]domain.Country, error) {
	return []domain.Country{{ID: 1, Cantons: []domain.Canton{{ID: 3, Name: "Tuzlanski kanton"}}}}, nil
}

func (g *realEstateGateway) Cities(_ context.Context, _ int) ([]domain.City, error) {
	return []domain.City{
		{ID: 120, Name: "Tuzla", CantonID: 3},
		{ID: 121, Name: "Lukavac", CantonID: 3},
		{ID: 122, Name: "Kiseljak", CantonID: 3},
	}, nil
}

func (g *realEstateGateway) SearchAds(_ context.Context, q domain.SearchQuery) (domain.SearchResult, error) {
	return g.searchFn(q), nil
}

func (g *realEstateGateway) Listing(_ context.Context, id int) (domain.ListingDetail, error) {
	g.mu.Lock()
	g.listingCalls = append(g.listingCalls, id)
	g.mu.Unlock()
	if d, ok := g.details[id]; ok {
		return d, nil
	}
	return domain.ListingDetail{ID: id, Available: false, Status: "active"}, nil
}

func TestSearchRealEstatePreFilterStrictCitySortAndFields(t *testing.T) {
	gw := &realEstateGateway{
		details: map[int]domain.ListingDetail{
			1: {ID: 1, CategoryID: 23, Available: false, Status: "active", Price: 160000, Attributes: []domain.Attribute{{Code: "kvadrata", Type: "number", Value: float64(80)}}},
			2: {ID: 2, CategoryID: 23, Available: false, Status: "active", Price: 150000, Attributes: []domain.Attribute{{Code: "kvadrata", Type: "number", Value: float64(50)}}},
			3: {ID: 3, CategoryID: 23, Available: false, Status: "active", Price: 151000, Attributes: []domain.Attribute{{Code: "kvadrata", Type: "number", Value: float64(50)}}},
			5: {ID: 5, CategoryID: 23, Available: false, Status: "active", Price: 140000, Attributes: []domain.Attribute{{Code: "adresa", Value: "Lukavac, centar"}}},
			7: {ID: 7, CategoryID: 23, Available: false, Status: "active", Price: 180000},
		},
		searchFn: func(_ domain.SearchQuery) domain.SearchResult {
			return domain.SearchResult{
				Ads: []domain.Ad{
					// Active real estate (available:false, status:"active") at 2000 KM/m2
					{ID: 1, Title: "Stan Tuzla Slatina 80 m2", CategoryID: 23, CityID: 120, UserID: 10, Price: 160000, Available: false, Status: "active"},
					// 3000 KM/m2 + cross-seller duplicate (#3)
					{ID: 2, Title: "Stan Tuzla Bulevar 50 m2", CategoryID: 23, CityID: 120, UserID: 11, Price: 150000, Available: false, Status: "active"},
					{ID: 3, Title: "Agencija prodaje stan Bulevar 50m2", CategoryID: 23, CityID: 120, UserID: 99, Price: 151000, Available: false, Status: "active"},
					// Price == 0 ("Po dogovoru"): must be dropped BEFORE hydrate
					{ID: 4, Title: "Stan Po dogovoru 70 m2", CategoryID: 23, CityID: 120, UserID: 12, Price: 0, Available: false, Status: "active"},
					// Wrong city revealed via detail "adresa": dropped post-hydrate by --strict-city
					{ID: 5, Title: "Lijep stan u blizini grada 60 m2", CategoryID: 23, CityID: 120, UserID: 13, Price: 140000, Available: false, Status: "active"},
					// Reserved status: dropped BEFORE hydrate
					{ID: 6, Title: "Stan 55 m2 Tuzla", CategoryID: 23, CityID: 120, UserID: 14, Price: 120000, Available: false, Status: "reserved"},
					// Ambiguous Kiseljak neighborhood name should NOT trigger wrong city
					{ID: 7, Title: "Vikendica Kiseljak Tuzla 100 m2", CategoryID: 23, CityID: 120, UserID: 15, Price: 180000, Available: false, Status: "active"},
				},
				Meta: domain.SearchMeta{Total: 7, LastPage: 1},
			}
		},
	}

	sortField := "pm2"
	cmd := &SearchCmd{
		Category:          []string{"23"},
		City:              []string{"120"},
		Details:           true,
		HasPrice:          true,
		StrictCity:        true,
		Dedupe:            true,
		DedupeCrossSeller: true,
		SortBy:            &sortField,
		OutputFlags:       OutputFlags{JSON: true, Quiet: true},
	}
	var out bytes.Buffer
	if err := cmd.Run(context.Background(), gw, &out); err != nil {
		t.Fatalf("SearchCmd.Run: %v", err)
	}

	// Ensure Price==0 (ID 4) and reserved (ID 6) did not trigger Listing() calls.
	for _, cid := range gw.listingCalls {
		if cid == 4 || cid == 6 {
			t.Fatalf("pre-detail filter should have skipped listing %d before hydrate, calls=%v", cid, gw.listingCalls)
		}
	}

	var doc domain.SearchDocument
	if err := json.Unmarshal(out.Bytes(), &doc); err != nil {
		t.Fatalf("JSON: %v\n%s", err, out.String())
	}
	// Expect IDs [7 (1800 KM/m2), 1 (2000 KM/m2), 2 (3000 KM/m2)] (3 collapsed into 2, 4/5/6 dropped).
	if len(doc.Items) != 3 {
		t.Fatalf("expected 3 items after filters & cross-seller dedupe, got %d: %+v", len(doc.Items), doc.Items)
	}
	if doc.Items[0].ID != 7 || doc.Items[1].ID != 1 || doc.Items[2].ID != 2 {
		t.Fatalf("unexpected sorted order by price_per_m2: [%d, %d, %d]", doc.Items[0].ID, doc.Items[1].ID, doc.Items[2].ID)
	}
	if doc.Items[0].PricePerM2 == nil || *doc.Items[0].PricePerM2 != 1800 {
		t.Fatalf("expected PricePerM2=1800 on item 7, got %v", doc.Items[0].PricePerM2)
	}

	// Also verify CSV projection includes area_m2 and price_per_m2 without failing.
	var csvOut bytes.Buffer
	cmd.OutputFlags = OutputFlags{Format: "csv", Fields: "id,area_m2,price_per_m2", Quiet: true}
	if err := cmd.Run(context.Background(), gw, &csvOut); err != nil {
		t.Fatalf("CSV Run: %v", err)
	}
	if !strings.Contains(csvOut.String(), "area_m2,price_per_m2") || !strings.Contains(csvOut.String(), "1800.00") {
		t.Fatalf("unexpected CSV output:\n%s", csvOut.String())
	}
}

func TestSearchSortByPricePerM2HydratesMissingArea(t *testing.T) {
	gw := &realEstateGateway{
		details: map[int]domain.ListingDetail{
			2: {ID: 2, CategoryID: 23, Available: false, Status: "active", Price: 300000, Attributes: []domain.Attribute{
				{Code: "kvadrata", Type: "number", Value: float64(100)}, // 3000 KM/m2
			}},
		},
		searchFn: func(_ domain.SearchQuery) domain.SearchResult {
			return domain.SearchResult{
				Ads: []domain.Ad{
					// Already has area in title -> must NOT trigger Listing() call.
					{ID: 1, Title: "Stan Tuzla 50 m2", CategoryID: 23, CityID: 120, Price: 200000, Available: false, Status: "active"}, // 4000 KM/m2
					// Missing area in title -> MUST be hydrated to populate kvadrata=100 (3000 KM/m2) and sort first!
					{ID: 2, Title: "Stan Tuzla", CategoryID: 23, CityID: 120, Price: 300000, Available: false, Status: "active"},
				},
				Meta: domain.SearchMeta{Total: 2, LastPage: 1},
			}
		},
	}

	sortField := "price_per_m2"
	cmd := &SearchCmd{
		Category:    []string{"23"},
		City:        []string{"120"},
		HasPrice:    true,
		SortBy:      &sortField,
		OutputFlags: OutputFlags{JSON: true, Quiet: true},
	}
	var out bytes.Buffer
	if err := cmd.Run(context.Background(), gw, &out); err != nil {
		t.Fatalf("SearchCmd.Run: %v", err)
	}
	if len(gw.listingCalls) != 1 || gw.listingCalls[0] != 2 {
		t.Fatalf("expected selective hydration only for ID 2, got calls=%v", gw.listingCalls)
	}
	var doc domain.SearchDocument
	if err := json.Unmarshal(out.Bytes(), &doc); err != nil {
		t.Fatalf("JSON: %v\n%s", err, out.String())
	}
	if len(doc.Items) != 2 || doc.Items[0].ID != 2 || doc.Items[1].ID != 1 {
		t.Fatalf("expected ID 2 (3000 KM/m2) before ID 1 (4000 KM/m2), got %+v", doc.Items)
	}
	if doc.Items[0].PricePerM2 == nil || *doc.Items[0].PricePerM2 != 3000 {
		t.Fatalf("expected ID 2 PricePerM2=3000, got %v", doc.Items[0].PricePerM2)
	}
	if doc.Items[0].Detail != nil {
		t.Fatalf("expected Detail to stay nil when --details was not requested")
	}
}

func TestDealsCmdRealEstateUnitBenchmark(t *testing.T) {
	gw := &realEstateGateway{
		attrs: []domain.CategoryAttribute{
			{ID: 1, Type: "number", Name: "kvadrata", InputType: "range", DisplayName: "Kvadrata"},
		},
		details: map[int]domain.ListingDetail{
			1: {ID: 1, CategoryID: 23, Available: false, Status: "active", Price: 160000, Attributes: []domain.Attribute{{Code: "kvadrata", Type: "number", Value: float64(80)}, {Code: "stanje", Value: "Renovirano"}}},
			2: {ID: 2, CategoryID: 23, Available: false, Status: "active", Price: 240000, Attributes: []domain.Attribute{{Code: "kvadrata", Type: "number", Value: float64(80)}, {Code: "stanje", Value: "Renovirano"}}},
			3: {ID: 3, CategoryID: 23, Available: false, Status: "active", Price: 256000, Attributes: []domain.Attribute{{Code: "kvadrata", Type: "number", Value: float64(80)}, {Code: "stanje", Value: "Renovirano"}}},
			4: {ID: 4, CategoryID: 23, Available: false, Status: "active", Price: 272000, Attributes: []domain.Attribute{{Code: "kvadrata", Type: "number", Value: float64(80)}, {Code: "stanje", Value: "Renovirano"}}},
			5: {ID: 5, CategoryID: 23, Available: false, Status: "reserved", Price: 100000, Attributes: []domain.Attribute{{Code: "kvadrata", Type: "number", Value: float64(80)}, {Code: "stanje", Value: "Renovirano"}}},
		},
		searchFn: func(q domain.SearchQuery) domain.SearchResult {
			return domain.SearchResult{
				Ads: []domain.Ad{
					{ID: 1, Title: "Stan Tuzla", CategoryID: 23, CityID: 120, Price: 160000, Available: false, Status: "active"},
					{ID: 2, Title: "Stan Tuzla 2", CategoryID: 23, CityID: 120, Price: 240000, Available: false, Status: "active"},
					{ID: 3, Title: "Stan Tuzla 3", CategoryID: 23, CityID: 120, Price: 256000, Available: false, Status: "active"},
					{ID: 4, Title: "Stan Tuzla 4", CategoryID: 23, CityID: 120, Price: 272000, Available: false, Status: "active"},
					{ID: 5, Title: "Stan Tuzla 5", CategoryID: 23, CityID: 120, Price: 100000, Available: false, Status: "reserved"},
				},
				Meta: domain.SearchMeta{Total: 5, LastPage: 1},
			}
		},
	}

	cmd := &DealsCmd{
		Category:      []string{"23"},
		Attr:          []string{"kvadrata>=50"},
		PerUnit:       "auto",
		MinDiscount:   20,
		MaxCandidates: 10,
		Limit:         5,
		HasPrice:      true,
		OutputFlags:   OutputFlags{JSON: true, Quiet: true},
	}
	var out bytes.Buffer
	if err := cmd.Run(context.Background(), gw, &out); err != nil {
		t.Fatalf("DealsCmd.Run: %v", err)
	}
	var doc DealsDocument
	if err := json.Unmarshal(out.Bytes(), &doc); err != nil {
		t.Fatalf("JSON: %v\n%s", err, out.String())
	}
	// Reserved #5 is excluded when IncludeSold==false; #1 (2000 KM/m2) vs peers [2000,3000,3200,3400] median=3100 (~35.48% off).
	if len(doc.Items) != 1 || doc.Items[0].ID != 1 {
		t.Fatalf("expected only deal #1, got %+v", doc.Items)
	}
	if doc.Items[0].BenchmarkUnit != "KM/m2" || doc.Items[0].Condition != "Renovirano" {
		t.Fatalf("unexpected unit deal metadata: %+v", doc.Items[0])
	}

	// With --include-sold, reserved #5 (1250 KM/m2) enters and becomes top deal.
	cmd.IncludeSold = true
	var outSold bytes.Buffer
	if err := cmd.Run(context.Background(), gw, &outSold); err != nil {
		t.Fatalf("DealsCmd --include-sold: %v", err)
	}
	var docSold DealsDocument
	if err := json.Unmarshal(outSold.Bytes(), &docSold); err != nil {
		t.Fatalf("JSON: %v", err)
	}
	if len(docSold.Items) == 0 || docSold.Items[0].ID != 5 {
		t.Fatalf("expected reserved #5 with --include-sold, got %+v", docSold.Items)
	}
}

func TestDealsVehicleAllCandidatesYearBenchmarkBucketsAndLazyVerify(t *testing.T) {
	y2013 := 2013
	y2010 := 2010
	y2023 := 2023
	km200 := 200000

	var mu sync.Mutex
	var searchQueries []domain.SearchQuery
	var listingCalls []int

	gw := &realEstateGateway{
		attrs: []domain.CategoryAttribute{
			{ID: 2, Type: "number", Name: "godiste", InputType: "range", DisplayName: "Godište"},
		},
		details: map[int]domain.ListingDetail{
			// ID 101: hidden "stranac" in description -> must be filtered out by lazy Verify+ExcludeForeign!
			101: {ID: 101, CategoryID: 18, Available: true, Status: "active", Price: 7000, Additional: domain.Additional{Description: "Stranac, potrebno uraditi carinu"}},
			// ID 102: wrong city in structured address -> must be filtered out by lazy StrictCity!
			102: {ID: 102, CategoryID: 18, Available: true, Status: "active", Price: 7500, Attributes: []domain.Attribute{{Code: "adresa", Value: "Lukavac centar"}}},
			// ID 103: clean 2013 Golf deal!
			103: {ID: 103, CategoryID: 18, Available: true, Status: "active", Price: 8000, Additional: domain.Additional{Description: "Registrovan do 08/2027, bez ulaganja"}},
			// ID 201: clean 2010 Fabia deal in budget tier 1!
			201: {ID: 201, CategoryID: 18, Available: true, Status: "active", Price: 3500, Additional: domain.Additional{Description: "Uredan auto u Tuzli"}},
		},
		searchFn: func(q domain.SearchQuery) domain.SearchResult {
			mu.Lock()
			searchQueries = append(searchQueries, q)
			mu.Unlock()

			// Candidate scan (two pages when --all is set).
			if q.Keyword == "" {
				if q.Page == 1 {
					return domain.SearchResult{
						Ads: []domain.Ad{
							{ID: 101, Title: "VW Golf 6 1.6 TDI", CategoryID: 18, CityID: 120, Price: 7000, Year: &y2013, KM: &km200, Status: "active", Available: true},
							{ID: 102, Title: "VW Golf 6 1.6 TDI", CategoryID: 18, CityID: 120, Price: 7500, Year: &y2013, KM: &km200, Status: "active", Available: true},
							{ID: 103, Title: "VW Golf 6 1.6 TDI", CategoryID: 18, CityID: 120, Price: 8000, Year: &y2013, KM: &km200, Status: "active", Available: true},
							{ID: 104, Title: "VW Golf 6 1.6 TDI", CategoryID: 18, CityID: 120, Price: 12000, Year: &y2013, KM: &km200, Status: "active", Available: true},
						},
						Meta: domain.SearchMeta{Total: 5, LastPage: 2},
					}
				}
				return domain.SearchResult{
					Ads: []domain.Ad{
						{ID: 201, Title: "Skoda Fabia 1.2", CategoryID: 18, CityID: 120, Price: 3500, Year: &y2010, KM: &km200, Status: "active", Available: true},
					},
					Meta: domain.SearchMeta{Total: 5, LastPage: 2},
				}
			}
			if strings.Contains(q.Keyword, "Golf") {
				// Include a 2023 Golf to confirm year-scoping filters out wrong-era peers.
				return domain.SearchResult{
					Ads: []domain.Ad{
						{ID: 301, Title: "VW Golf 6", CategoryID: 18, Price: 11500, Year: &y2013, Status: "active", Available: true},
						{ID: 302, Title: "VW Golf 6", CategoryID: 18, Price: 12000, Year: &y2013, Status: "active", Available: true},
						{ID: 303, Title: "VW Golf 6", CategoryID: 18, Price: 12500, Year: &y2013, Status: "active", Available: true},
						{ID: 304, Title: "VW Golf 8", CategoryID: 18, Price: 45000, Year: &y2023, Status: "active", Available: true},
					},
				}
			}
			// Skoda Fabia peers.
			return domain.SearchResult{
				Ads: []domain.Ad{
					{ID: 401, Title: "Skoda Fabia", CategoryID: 18, Price: 5000, Year: &y2010, Status: "active", Available: true},
					{ID: 402, Title: "Skoda Fabia", CategoryID: 18, Price: 5500, Year: &y2010, Status: "active", Available: true},
					{ID: 403, Title: "Skoda Fabia", CategoryID: 18, Price: 6000, Year: &y2010, Status: "active", Available: true},
				},
			}
		},
	}

	var out bytes.Buffer
	cmd := &DealsCmd{
		Category:       []string{"18"},
		City:           []string{"Tuzla"},
		StrictCity:     true,
		ExcludeForeign: true,
		ExcludeNoise:   true,
		HasPrice:       true,
		All:            true,
		Verify:         true,
		MinDiscount:    20,
		Buckets:        "0-5000,5001-15000",
		PerBucket:      1,
		OutputFlags:    OutputFlags{JSON: true, Quiet: true},
	}
	if err := cmd.Run(context.Background(), gw, &out); err != nil {
		t.Fatalf("DealsCmd.Run: %v", err)
	}
	var doc DealsDocument
	if err := json.Unmarshal(out.Bytes(), &doc); err != nil {
		t.Fatalf("JSON: %v\n%s", err, out.String())
	}
	// Expect ID 201 (bucket 0-5000 KM) and ID 103 (bucket 5001-15000 KM; 101 foreign, 102 wrong city, 104 not discounted).
	if len(doc.Items) != 2 || doc.Items[0].ID != 201 || doc.Items[1].ID != 103 {
		t.Fatalf("expected [201, 103], got %+v", doc.Items)
	}
	if doc.Items[0].BudgetRange != "0-5000 KM" || doc.Items[1].BudgetRange != "5001-15000 KM" {
		t.Fatalf("unexpected budget ranges: %q, %q", doc.Items[0].BudgetRange, doc.Items[1].BudgetRange)
	}
	// Confirm 2023 Golf 8 (45000 KM) was excluded by year-scoping -> median for 2013 Golf must be 12000 (not 28500).
	if doc.Items[1].MarketMedian != 12000 || doc.Items[1].BenchmarkQuery != "VW Golf 6 (2012-2014)" {
		t.Fatalf("unexpected Golf benchmark: median=%v query=%q", doc.Items[1].MarketMedian, doc.Items[1].BenchmarkQuery)
	}
	// Confirm lazy verification skipped non-deal ID 104!
	listingCalls = gw.listingCalls
	for _, id := range listingCalls {
		if id == 104 {
			t.Fatalf("expected non-deal ID 104 NOT to be hydrated, calls=%v", listingCalls)
		}
	}
	// Confirm Golf benchmark query was memoized (1 Golf search, not 4!) and carried godiste server attr.
	golfQueries := 0
	for _, q := range searchQueries {
		if strings.Contains(q.Keyword, "Golf") {
			golfQueries++
			if len(q.ServerAttributes) == 0 || q.ServerAttributes[0].Descriptor.Code != "godiste" {
				t.Fatalf("expected godiste ServerAttribute on Golf benchmark query, got %+v", q.ServerAttributes)
			}
		}
	}
	if golfQueries != 1 {
		t.Fatalf("expected 1 memoized Golf benchmark query, got %d", golfQueries)
	}
}

func TestSearchHydrateTopAndWordPattern(t *testing.T) {
	gw := &realEstateGateway{
		details: map[int]domain.ListingDetail{
			1: {ID: 1, Title: "Opel Corsa 4 vrata", Price: 4000, Available: true, Status: "active", Additional: domain.Additional{Description: "4 vrata, registrovan"}},
			2: {ID: 2, Title: "Golf 6", Price: 5000, Available: true, Status: "active", Additional: domain.Additional{Description: "mjesecna rata 200 KM"}},
			3: {ID: 3, Title: "Skoda Octavia", Price: 9000, Available: true, Status: "active", Additional: domain.Additional{Description: "top stanje"}},
		},
		searchFn: func(q domain.SearchQuery) domain.SearchResult {
			return domain.SearchResult{
				Ads: []domain.Ad{
					{ID: 3, Title: "Skoda Octavia", CategoryID: 18, Price: 9000, Available: true, Status: "active"},
					{ID: 2, Title: "Golf 6", CategoryID: 18, Price: 5000, Available: true, Status: "active"},
					{ID: 1, Title: "Opel Corsa 4 vrata", CategoryID: 18, Price: 4000, Available: true, Status: "active"},
				},
				Meta: domain.SearchMeta{Total: 3, LastPage: 1},
			}
		},
	}

	sortPrice := "price"
	var out bytes.Buffer
	cmd := &SearchCmd{
		Category:     []string{"18"},
		SortBy:       &sortPrice,
		HydrateTop:   2,
		DescExcludes: []string{"word:rata"},
		OutputFlags:  OutputFlags{JSON: true, Quiet: true},
	}
	if err := cmd.Run(context.Background(), gw, &out); err != nil {
		t.Fatalf("SearchCmd.Run: %v", err)
	}
	// Sorted by price asc -> top 2 hydrated are ID 1 (4000) and ID 2 (5000); ID 3 (9000) must NOT be hydrated!
	if len(gw.listingCalls) != 2 {
		t.Fatalf("expected 2 Listing calls with --hydrate-top 2, got %v", gw.listingCalls)
	}
	for _, id := range gw.listingCalls {
		if id == 3 {
			t.Fatalf("expected ID 3 not to be hydrated, calls=%v", gw.listingCalls)
		}
	}
	var doc domain.SearchDocument
	if err := json.Unmarshal(out.Bytes(), &doc); err != nil {
		t.Fatalf("JSON: %v", err)
	}
	// word:rata excludes ID 2 ("mjesecna rata") while keeping ID 1 ("4 vrata")!
	if len(doc.Items) != 1 || doc.Items[0].ID != 1 {
		t.Fatalf("expected only ID 1 after word:rata desc exclusion, got %+v", doc.Items)
	}
}

func TestDealsVerifyBucketsNoStarvationAndDetailsOmission(t *testing.T) {
	y2012 := 2012
	y2016 := 2016

	details := map[int]domain.ListingDetail{}
	var ads []domain.Ad
	// 45 high-discount deals (50% off median 6000) in bucket 0-5000 KM.
	for i := 1; i <= 45; i++ {
		id := 1000 + i
		ads = append(ads, domain.Ad{
			ID:         id,
			Title:      "Skoda Fabia 1.2",
			CategoryID: 18,
			CityID:     120,
			Price:      3000,
			Year:       &y2012,
			Status:     "active",
			Available:  true,
		})
		details[id] = domain.ListingDetail{
			ID:         id,
			CategoryID: 18,
			Available:  true,
			Status:     "active",
			Price:      3000,
			Additional: domain.Additional{Description: fmt.Sprintf("Fabia detail %d", id)},
		}
	}
	// 1 lower-discount deal (25% off median 12000) in bucket 5001-15000 KM.
	ads = append(ads, domain.Ad{
		ID:         2001,
		Title:      "VW Golf 7 1.6 TDI",
		CategoryID: 18,
		CityID:     120,
		Price:      9000,
		Year:       &y2016,
		Status:     "active",
		Available:  true,
	})
	details[2001] = domain.ListingDetail{
		ID:         2001,
		CategoryID: 18,
		Available:  true,
		Status:     "active",
		Price:      9000,
		Additional: domain.Additional{Description: "Golf detail 2001"},
	}

	gw := &realEstateGateway{
		attrs: []domain.CategoryAttribute{
			{ID: 2, Type: "number", Name: "godiste", InputType: "range", DisplayName: "Godište"},
		},
		details: details,
		searchFn: func(q domain.SearchQuery) domain.SearchResult {
			if q.Keyword == "" {
				return domain.SearchResult{Ads: ads, Meta: domain.SearchMeta{Total: len(ads), LastPage: 1}}
			}
			if strings.Contains(q.Keyword, "Fabia") {
				return domain.SearchResult{
					Ads: []domain.Ad{
						{ID: 9001, Title: "Skoda Fabia", CategoryID: 18, Price: 5800, Year: &y2012, Status: "active", Available: true},
						{ID: 9002, Title: "Skoda Fabia", CategoryID: 18, Price: 6000, Year: &y2012, Status: "active", Available: true},
						{ID: 9003, Title: "Skoda Fabia", CategoryID: 18, Price: 6200, Year: &y2012, Status: "active", Available: true},
					},
				}
			}
			return domain.SearchResult{
				Ads: []domain.Ad{
					{ID: 9101, Title: "VW Golf 7", CategoryID: 18, Price: 11500, Year: &y2016, Status: "active", Available: true},
					{ID: 9102, Title: "VW Golf 7", CategoryID: 18, Price: 12000, Year: &y2016, Status: "active", Available: true},
					{ID: 9103, Title: "VW Golf 7", CategoryID: 18, Price: 12500, Year: &y2016, Status: "active", Available: true},
				},
			}
		},
	}

	var out bytes.Buffer
	cmd := &DealsCmd{
		Category:    []string{"18"},
		Verify:      true,
		Details:     false,
		MinDiscount: 20,
		Buckets:     "0-5000,5001-15000",
		PerBucket:   1,
		OutputFlags: OutputFlags{JSON: true, Quiet: true},
	}
	if err := cmd.Run(context.Background(), gw, &out); err != nil {
		t.Fatalf("DealsCmd.Run: %v", err)
	}
	var doc DealsDocument
	if err := json.Unmarshal(out.Bytes(), &doc); err != nil {
		t.Fatalf("JSON: %v\n%s", err, out.String())
	}
	if len(doc.Items) != 2 {
		t.Fatalf("expected 2 bucket deals (no bucket starvation), got %d: %+v", len(doc.Items), doc.Items)
	}
	if doc.Items[1].ID != 2001 || doc.Items[1].BudgetRange != "5001-15000 KM" {
		t.Fatalf("expected bucket 2 deal 2001, got %+v", doc.Items[1])
	}
	for _, it := range doc.Items {
		if it.Detail != nil {
			t.Fatalf("expected Detail to be omitted when --details=false, got %+v", it.Detail)
		}
	}

	// Verify --fields id,description still hydrates detail description even when --details=false.
	var projOut bytes.Buffer
	cmd.OutputFlags.Fields = "id,description"
	if err := cmd.Run(context.Background(), gw, &projOut); err != nil {
		t.Fatalf("DealsCmd.Run projected: %v", err)
	}
	if !strings.Contains(projOut.String(), "Golf detail 2001") {
		t.Fatalf("expected projected description in output, got:\n%s", projOut.String())
	}
}

func TestDealsUTF8TruncationAndEmptyJSONArray(t *testing.T) {
	// Title designed so byte 42 falls inside a 2-byte Bosnian UTF-8 rune.
	bosnianTitle := "Lenovo ThinkPad X13 odličan računar čćžšđ čćžšđ vrlo povoljno"
	gw := &multiQueryGateway{
		cats: []domain.Category{{ID: 39, Name: "Laptopi"}},
		searchFn: func(q domain.SearchQuery) domain.SearchResult {
			if q.Keyword == "" {
				return domain.SearchResult{
					Ads: []domain.Ad{
						{ID: 55, Title: bosnianTitle, CategoryID: 39, Price: 400, Status: "active", Available: true},
					},
					Meta: domain.SearchMeta{Total: 1, LastPage: 1},
				}
			}
			return domain.SearchResult{
				Ads: []domain.Ad{
					{ID: 55, Title: "Lenovo ThinkPad X13", CategoryID: 39, Price: 400, Status: "active", Available: true},
					{ID: 56, Title: "Lenovo ThinkPad X13", CategoryID: 39, Price: 700, Status: "active", Available: true},
					{ID: 57, Title: "Lenovo ThinkPad X13", CategoryID: 39, Price: 800, Status: "active", Available: true},
				},
			}
		},
	}

	var tableOut bytes.Buffer
	cmd := &DealsCmd{
		Category:    []string{"39"},
		MinDiscount: 20,
		Verify:      false,
		OutputFlags: OutputFlags{Quiet: true},
	}
	if err := cmd.Run(context.Background(), gw, &tableOut); err != nil {
		t.Fatalf("table Run: %v", err)
	}
	if !utf8.Valid(tableOut.Bytes()) {
		t.Fatalf("table output contains invalid UTF-8:\n%q", tableOut.String())
	}
	if !strings.Contains(tableOut.String(), "…") {
		t.Fatalf("expected truncated title with ellipsis, got:\n%s", tableOut.String())
	}

	// Empty results with --json must emit `"items": []`, not `"items": null`.
	var emptyOut bytes.Buffer
	cmdEmpty := &DealsCmd{
		Category:    []string{"39"},
		MinDiscount: 95,
		Verify:      false,
		OutputFlags: OutputFlags{JSON: true, Quiet: true},
	}
	if err := cmdEmpty.Run(context.Background(), gw, &emptyOut); err != nil {
		t.Fatalf("empty JSON Run: %v", err)
	}
	if !strings.Contains(emptyOut.String(), `"items": []`) {
		t.Fatalf("expected empty JSON array for items, got:\n%s", emptyOut.String())
	}
}

func TestDealsStructuredBrandAndExactModelBenchmark(t *testing.T) {
	y2009 := 2009
	y2013 := 2013

	var mu sync.Mutex
	var queries []domain.SearchQuery

	gw := &realEstateGateway{
		fakeGateway: fakeGateway{
			brands: []domain.Brand{
				{ID: 11, Name: "BMW"},
				{ID: 54, Name: "Volkswagen"},
			},
		},
		attrs: []domain.CategoryAttribute{
			{ID: 2, Type: "number", Name: "godiste", InputType: "range", DisplayName: "Godište"},
		},
		details: map[int]domain.ListingDetail{
			// Exact model ID 132 ("318") allows zero-title benchmarking even though title has "e90 e91".
			1: {
				ID: 1, CategoryID: 18, Available: true, Status: "active", Price: 8500,
				Brand:   domain.Ref{ID: 11, Name: "BMW"},
				ModelID: 132, Model: domain.Ref{ID: 132, Name: "318"},
			},
			// Generic model "Ostalo" must fall back to BrandID + title model query ("Golf 6").
			2: {
				ID: 2, CategoryID: 18, Available: true, Status: "active", Price: 8000,
				Brand:   domain.Ref{ID: 54, Name: "Volkswagen"},
				ModelID: 999, Model: domain.Ref{ID: 999, Name: "Ostalo"},
			},
		},
		searchFn: func(q domain.SearchQuery) domain.SearchResult {
			mu.Lock()
			queries = append(queries, q)
			mu.Unlock()

			// Candidate scan
			if q.Keyword == "" && len(q.BrandIDs) == 0 && len(q.ModelIDs) == 0 {
				return domain.SearchResult{
					Ads: []domain.Ad{
						{ID: 1, Title: "BMW e90 e91 318d 105kw", CategoryID: 18, BrandID: 11, Price: 8500, Year: &y2009, Status: "active", Available: true},
						{ID: 2, Title: "VW Golf 6 1.6 TDI", CategoryID: 18, BrandID: 54, Price: 8000, Year: &y2013, Status: "active", Available: true},
					},
					Meta: domain.SearchMeta{Total: 2, LastPage: 1},
				}
			}
			// Exact model query: BrandIDs=[11], ModelIDs=[132], Keyword=""
			if len(q.ModelIDs) == 1 && q.ModelIDs[0] == 132 && q.Keyword == "" {
				return domain.SearchResult{
					Ads: []domain.Ad{
						{ID: 101, Title: "BMW 318", CategoryID: 18, BrandID: 11, Price: 11000, Year: &y2009, Status: "active", Available: true},
						{ID: 102, Title: "BMW E90 318d", CategoryID: 18, BrandID: 11, Price: 11500, Year: &y2009, Status: "active", Available: true},
						{ID: 103, Title: "BMW E91 318d", CategoryID: 18, BrandID: 11, Price: 12000, Year: &y2009, Status: "active", Available: true},
					},
				}
			}
			// BrandID + model-only Keyword ("Golf 6") without "Volkswagen"
			if len(q.BrandIDs) == 1 && q.BrandIDs[0] == 54 && len(q.ModelIDs) == 0 && q.Keyword == "Golf 6" {
				return domain.SearchResult{
					Ads: []domain.Ad{
						{ID: 201, Title: "Golf 6", CategoryID: 18, BrandID: 54, Price: 11500, Year: &y2013, Status: "active", Available: true},
						{ID: 202, Title: "VW Golf 6", CategoryID: 18, BrandID: 54, Price: 12000, Year: &y2013, Status: "active", Available: true},
						{ID: 203, Title: "Volkswagen Golf 6", CategoryID: 18, BrandID: 54, Price: 12500, Year: &y2013, Status: "active", Available: true},
					},
				}
			}
			return domain.SearchResult{}
		},
	}

	// 1. Default mode (ExactModel=false): uses BrandID + model-only Keyword (never sends brand name in Keyword).
	var outBrand bytes.Buffer
	cmd := &DealsCmd{
		Category:    []string{"18"},
		Verify:      false,
		MinDiscount: 20,
		OutputFlags: OutputFlags{JSON: true, Quiet: true},
	}
	if err := cmd.Run(context.Background(), gw, &outBrand); err != nil {
		t.Fatalf("brand-scoped Run: %v", err)
	}
	var docBrand DealsDocument
	if err := json.Unmarshal(outBrand.Bytes(), &docBrand); err != nil {
		t.Fatalf("JSON: %v", err)
	}
	// Candidate 2 (VW Golf 6) matches via BrandID=54 + Keyword="Golf 6" -> median 12000, 33.33% off.
	if len(docBrand.Items) != 1 || docBrand.Items[0].ID != 2 || docBrand.Items[0].BenchmarkQuery != "Volkswagen Golf 6 (2012-2014)" {
		t.Fatalf("expected VW Golf 6 benchmarked via BrandID+Golf 6, got %+v", docBrand.Items)
	}

	// 2. ExactModel=true: hydrates upfront, benchmarks BMW via BrandID=11 + ModelID=132 + Keyword="",
	// while VW with generic model "Ostalo" still falls back to BrandID=54 + Keyword="Golf 6".
	queries = nil
	var outExact bytes.Buffer
	cmd.ExactModel = true
	if err := cmd.Run(context.Background(), gw, &outExact); err != nil {
		t.Fatalf("exact-model Run: %v", err)
	}
	var docExact DealsDocument
	if err := json.Unmarshal(outExact.Bytes(), &docExact); err != nil {
		t.Fatalf("JSON: %v", err)
	}
	if len(docExact.Items) != 2 {
		t.Fatalf("expected 2 deals with ExactModel, got %+v", docExact.Items)
	}
	byID := map[int]DealItem{}
	for _, it := range docExact.Items {
		byID[it.ID] = it
	}
	if byID[1].BenchmarkQuery != "BMW 318 (2008-2010)" || byID[1].MarketMedian != 11500 {
		t.Fatalf("unexpected exact-model BMW benchmark: %+v", byID[1])
	}
	if byID[2].BenchmarkQuery != "Volkswagen Golf 6 (2012-2014)" || byID[2].MarketMedian != 12000 {
		t.Fatalf("unexpected fallback Golf benchmark: %+v", byID[2])
	}
}

func TestDealsExcludeBrandAndModel(t *testing.T) {
	y2014 := 2014
	gw := &realEstateGateway{
		fakeGateway: fakeGateway{
			brands: []domain.Brand{
				{ID: 55, Name: "Smart"},
				{ID: 23, Name: "Peugeot"},
			},
		},
		searchFn: func(q domain.SearchQuery) domain.SearchResult {
			if q.Keyword == "" && len(q.BrandIDs) == 0 {
				return domain.SearchResult{
					Ads: []domain.Ad{
						{ID: 1, Title: "2014 automatik", CategoryID: 18, BrandID: 55, Price: 6000, Year: &y2014, Status: "active", Available: true},
						{ID: 2, Title: "Peugeot 3008 1.6 HDi", CategoryID: 18, BrandID: 23, Price: 9000, Year: &y2014, Status: "active", Available: true},
						{ID: 3, Title: "Peugeot 208 1.4 HDi", CategoryID: 18, BrandID: 23, Price: 7000, Year: &y2014, Status: "active", Available: true},
					},
				}
			}
			return domain.SearchResult{
				Ads: []domain.Ad{
					{ID: 101, Title: "Peer 1", CategoryID: 18, BrandID: q.BrandIDs[0], Price: 11000, Year: &y2014, Status: "active", Available: true},
					{ID: 102, Title: "Peer 2", CategoryID: 18, BrandID: q.BrandIDs[0], Price: 12000, Year: &y2014, Status: "active", Available: true},
					{ID: 103, Title: "Peer 3", CategoryID: 18, BrandID: q.BrandIDs[0], Price: 13000, Year: &y2014, Status: "active", Available: true},
				},
			}
		},
	}

	var out bytes.Buffer
	cmd := &DealsCmd{
		Category:     []string{"18"},
		ExcludeBrand: []string{"Smart"},
		ExcludeModel: []string{"3008"},
		Verify:       false,
		MinDiscount:  20,
		OutputFlags:  OutputFlags{JSON: true, Quiet: true},
	}
	if err := cmd.Run(context.Background(), gw, &out); err != nil {
		t.Fatalf("DealsCmd Run: %v", err)
	}
	var doc DealsDocument
	if err := json.Unmarshal(out.Bytes(), &doc); err != nil {
		t.Fatalf("JSON: %v", err)
	}
	if len(doc.Items) != 1 || doc.Items[0].ID != 3 {
		t.Fatalf("expected only Peugeot 208 (ID 3) after excluding Smart and 3008, got %+v", doc.Items)
	}
}

func TestDealsTechStateAndCPUGenerationIsolation(t *testing.T) {
	// Used i7-6700HQ (600 KM) must not be falsely benchmarked against new i7-13700H
	// laptops or much newer i7-13th gen peers.
	gw := &multiQueryGateway{
		cats: []domain.Category{{ID: 39, Name: "Laptopi"}},
		searchFn: func(q domain.SearchQuery) domain.SearchResult {
			if q.Keyword == "" {
				return domain.SearchResult{
					Ads: []domain.Ad{
						{ID: 1, Title: `HP 17.3" i7-6700HQ 16GB DDR4`, CategoryID: 39, Price: 600, State: "used", Status: "active", Available: true},
					},
					Meta: domain.SearchMeta{Total: 1, LastPage: 1},
				}
			}
			// Simulate search returning mixed used/new and 6th-gen/13th-gen peers.
			return domain.SearchResult{
				Ads: []domain.Ad{
					{ID: 1, Title: `HP i7-6700HQ 16GB`, CategoryID: 39, Price: 600, State: "used", Status: "active", Available: true},
					{ID: 2, Title: `HP i7-6700HQ 16GB`, CategoryID: 39, Price: 620, State: "used", Status: "active", Available: true},
					{ID: 3, Title: `HP i7-6700HQ 16GB`, CategoryID: 39, Price: 650, State: "used", Status: "active", Available: true},
					{ID: 4, Title: `HP i7-13700H 16GB`, CategoryID: 39, Price: 2200, State: "used", Status: "active", Available: true},
					{ID: 5, Title: `HP i7-6700HQ 16GB NOVO`, CategoryID: 39, Price: 1900, State: "new", Status: "active", Available: true},
				},
			}
		},
	}

	var out bytes.Buffer
	cmd := &DealsCmd{
		Category:      []string{"39"},
		MinDiscount:   15,
		MaxCandidates: 10,
		OutputFlags:   OutputFlags{JSON: true, Quiet: true},
	}
	if err := cmd.Run(context.Background(), gw, &out); err != nil {
		t.Fatalf("DealsCmd.Run: %v", err)
	}
	var doc DealsDocument
	if err := json.Unmarshal(out.Bytes(), &doc); err != nil {
		t.Fatalf("JSON: %v\n%s", err, out.String())
	}
	// True peer median for used i7-6700HQ is 620 KM -> discount is only ~3.2%, below 15%.
	if len(doc.Items) != 0 {
		t.Fatalf("expected 0 false deals when isolating state and CPU generation, got %+v", doc.Items)
	}
}
