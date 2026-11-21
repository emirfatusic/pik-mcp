package service

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/mustafaGlobal/pik-mcp/internal/core/domain"
	"github.com/mustafaGlobal/pik-mcp/internal/core/port"
)

type compareMockGateway struct {
	listings map[int]domain.ListingDetail
	errs     map[int]error
	attrs    map[int][]domain.CategoryAttribute
	cities   []domain.Country
}

func (m *compareMockGateway) SearchAds(context.Context, domain.SearchQuery) (domain.SearchResult, error) {
	return domain.SearchResult{}, nil
}
func (m *compareMockGateway) Listing(_ context.Context, id int) (domain.ListingDetail, error) {
	if err, ok := m.errs[id]; ok {
		return domain.ListingDetail{}, err
	}
	d, ok := m.listings[id]
	if !ok {
		return domain.ListingDetail{}, port.ErrNotFound
	}
	return d, nil
}
func (m *compareMockGateway) Categories(context.Context) ([]domain.Category, error) { return nil, nil }
func (m *compareMockGateway) CategoryAttributes(_ context.Context, catID int) ([]domain.CategoryAttribute, error) {
	return m.attrs[catID], nil
}
func (m *compareMockGateway) Locations(context.Context) ([]domain.Country, error) {
	return m.cities, nil
}
func (m *compareMockGateway) Cities(_ context.Context, cantonID int) ([]domain.City, error) {
	for _, co := range m.cities {
		for _, ca := range co.Cantons {
			if ca.ID == cantonID {
				return ca.Cities, nil
			}
		}
	}
	return nil, nil
}
func (m *compareMockGateway) Brands(context.Context, int) ([]domain.Brand, domain.BrandMeta, error) {
	return nil, domain.BrandMeta{}, nil
}
func (m *compareMockGateway) Models(context.Context, int, int) ([]domain.Model, error) {
	return nil, nil
}

func findRow(t *testing.T, doc domain.CompareDocument, key string) domain.CompareRow {
	t.Helper()
	for _, r := range doc.Rows {
		if r.Key == key {
			return r
		}
	}
	t.Fatalf("row %q not found in %+v", key, doc.Rows)
	return domain.CompareRow{}
}

func TestCompareListingsOnlyDiffAndWinners(t *testing.T) {
	regPrice := 12000.0
	gw := &compareMockGateway{
		attrs: map[int][]domain.CategoryAttribute{
			18: {
				{ID: 1, Type: "number", Name: "godiste", DisplayName: "Godište"},
				{ID: 2, Type: "number", Name: "kilometra-a", DisplayName: "Kilometraža"},
				{ID: 3, Type: "enum", Name: "gorivo", DisplayName: "Gorivo"},
				{ID: 4, Type: "bool", InputType: "checkbox", Name: "klima", DisplayName: "Klima"},
			},
		},
		listings: map[int]domain.ListingDetail{
			101: {
				ID: 101, Title: "Audi A4 2016", Price: 10000, RegularPrice: &regPrice, HasDiscount: true,
				CategoryID: 18, Available: true, Status: "active", State: "used", Views: 150,
				Cities: []domain.City{{ID: 1, Name: "Sarajevo", Location: domain.Coordinates{Lat: "43.8563", Lon: "18.4131"}}},
				User:   domain.User{Username: "seller1", Type: "private", PhoneVerified: true, AvgResponseTime: 2},
				Attributes: []domain.Attribute{
					{Code: "godiste", Name: "Godište", Type: "string", Value: "2016"},
					{Code: "kilometra-a", Name: "Kilometraža", Type: "string", Value: "180000"},
					{Code: "gorivo", Name: "Gorivo", Type: "string", Value: "Dizel"},
					{Code: "klima", Name: "Klima", Type: "string", Value: "1"},
				},
			},
			102: {
				ID: 102, Title: "Audi A4 2019", Price: 14500,
				CategoryID: 18, Available: true, Status: "active", State: "used", Views: 90,
				Cities: []domain.City{{ID: 2, Name: "Tuzla", Location: domain.Coordinates{Lat: "44.5384", Lon: "18.6671"}}},
				User:   domain.User{Username: "autoshop", Type: "shop", PhoneVerified: true, AvgResponseTime: 1},
				Attributes: []domain.Attribute{
					{Code: "godiste", Name: "Godište", Type: "string", Value: "2019"},
					{Code: "kilometra-a", Name: "Kilometraža", Type: "string", Value: "95000"},
					{Code: "gorivo", Name: "Gorivo", Type: "string", Value: "Dizel"},
					{Code: "klima", Name: "Klima", Type: "string", Value: "true"},
				},
			},
		},
	}

	doc, err := CompareListings(context.Background(), gw, CompareOptions{
		IDs:  []string{"101", "https://olx.ba/artikal/102"},
		Near: "43.8563,18.4131",
	})
	if err != nil {
		t.Fatalf("CompareListings: %v", err)
	}
	if doc.SchemaVersion != domain.SchemaVersion {
		t.Errorf("schema_version = %d, want %d", doc.SchemaVersion, domain.SchemaVersion)
	}
	if len(doc.Listings) != 2 {
		t.Fatalf("len(Listings) = %d, want 2", len(doc.Listings))
	}

	// Price winner: listing 0 (10000 < 14500)
	priceRow := findRow(t, doc, "price")
	if priceRow.AllEqual || priceRow.BestIndex == nil || *priceRow.BestIndex != 0 {
		t.Errorf("price row = %+v, want BestIndex=0", priceRow)
	}

	// Discount row should be present because listing 101 has a discount.
	discRow := findRow(t, doc, "discount")
	if discRow.Values[0] == nil || discRow.Values[1] != nil {
		t.Errorf("discount values = %#v", discRow.Values)
	}

	// Year winner: listing 1 (2019 > 2016)
	yearRow := findRow(t, doc, "attr:godiste")
	if yearRow.BestIndex == nil || *yearRow.BestIndex != 1 {
		t.Errorf("godiste row = %+v, want BestIndex=1", yearRow)
	}

	// Mileage winner: listing 1 (95000 < 180000)
	kmRow := findRow(t, doc, "attr:kilometra-a")
	if kmRow.BestIndex == nil || *kmRow.BestIndex != 1 {
		t.Errorf("kilometra-a row = %+v, want BestIndex=1", kmRow)
	}

	// Distance winner: listing 0 (0 km from Sarajevo < Tuzla)
	distRow := findRow(t, doc, "distance_km")
	if distRow.BestIndex == nil || *distRow.BestIndex != 0 {
		t.Errorf("distance_km row = %+v, want BestIndex=0", distRow)
	}

	// Attribute normalization: "1" and "true" on checkbox "klima" must both become true and AllEqual=true.
	klimaRow := findRow(t, doc, "attr:klima")
	if !klimaRow.AllEqual || klimaRow.Values[0] != true || klimaRow.Values[1] != true {
		t.Errorf("klima row = %+v, want AllEqual=true and [true, true]", klimaRow)
	}

	// Gorivo is equal ("Dizel" == "Dizel").
	fuelRow := findRow(t, doc, "attr:gorivo")
	if !fuelRow.AllEqual {
		t.Errorf("gorivo row should have AllEqual=true: %+v", fuelRow)
	}

	// OnlyDiff omits equal rows (gorivo, klima, condition, status, seller_phone_verified).
	diffDoc, err := CompareListings(context.Background(), gw, CompareOptions{
		IDs:      []string{"101", "102"},
		OnlyDiff: true,
	})
	if err != nil {
		t.Fatalf("CompareListings(OnlyDiff): %v", err)
	}
	for _, r := range diffDoc.Rows {
		if r.AllEqual {
			t.Errorf("OnlyDiff returned equal row %q", r.Key)
		}
		if r.Key == "attr:gorivo" || r.Key == "attr:klima" {
			t.Errorf("OnlyDiff should omit %q", r.Key)
		}
	}
}

func TestCompareListingsRealEstatePricePerM2AndCurrency(t *testing.T) {
	gw := &compareMockGateway{
		listings: map[int]domain.ListingDetail{
			201: {
				ID: 201, Title: "Stan 60 m2 Centar", Price: 180000, CategoryID: 23,
				Available: false, Status: "active",
				Attributes: []domain.Attribute{{Code: "kvadrata", Name: "Kvadrata", Type: "number", Value: 60.0}},
			},
			202: {
				ID: 202, Title: "Stan 80 m2 Ilidža", Price: 200000, CategoryID: 23,
				Available: false, Status: "active",
				Attributes: []domain.Attribute{{Code: "kvadrata", Name: "Kvadrata", Type: "number", Value: 80.0}},
			},
		},
	}

	doc, err := CompareListings(context.Background(), gw, CompareOptions{
		IDs:      []string{"201", "202"},
		Currency: "EUR",
	})
	if err != nil {
		t.Fatalf("CompareListings: %v", err)
	}
	// Listing 201: 3000 KM/m2; Listing 202: 2500 KM/m2 -> Listing 202 wins price_per_m2!
	pm2Row := findRow(t, doc, "price_per_m2")
	if pm2Row.BestIndex == nil || *pm2Row.BestIndex != 1 {
		t.Errorf("price_per_m2 row = %+v, want BestIndex=1", pm2Row)
	}
	if doc.Listings[0].Currency != "EUR" {
		t.Errorf("currency = %q, want EUR", doc.Listings[0].Currency)
	}
	// Active real-estate ads with available=false should be treated as effectively available (no unavailable warning).
	for _, w := range doc.Warnings {
		if strings.Contains(w, "unavailable") {
			t.Errorf("unexpected unavailable warning on active real estate: %s", w)
		}
	}
}

func TestCompareListingsRAMAndStorageUnitComparison(t *testing.T) {
	gw := &compareMockGateway{
		listings: map[int]domain.ListingDetail{
			301: {
				ID: 301, Title: "ThinkPad A", Price: 800, CategoryID: 39, Available: true, Status: "active",
				Attributes: []domain.Attribute{
					{Code: "ram", Name: "RAM", Value: "16 GB"},
					{Code: "ssd-kapacitet-gb", Name: "SSD", Value: "512 GB"},
				},
			},
			302: {
				ID: 302, Title: "ThinkPad B", Price: 800, CategoryID: 39, Available: true, Status: "active",
				Attributes: []domain.Attribute{
					{Code: "ram", Name: "RAM", Value: "32 GB"},
					{Code: "ssd-kapacitet-gb", Name: "SSD", Value: "1 TB"},
				},
			},
		},
	}

	doc, err := CompareListings(context.Background(), gw, CompareOptions{IDs: []string{"301", "302"}})
	if err != nil {
		t.Fatalf("CompareListings: %v", err)
	}
	// Tied price -> BestIndex must be nil.
	if priceRow := findRow(t, doc, "price"); priceRow.BestIndex != nil {
		t.Errorf("tied price should have nil BestIndex, got %d", *priceRow.BestIndex)
	}
	if ramRow := findRow(t, doc, "attr:ram"); ramRow.BestIndex == nil || *ramRow.BestIndex != 1 {
		t.Errorf("ram BestIndex = %v, want 1", ramRow.BestIndex)
	}
	if ssdRow := findRow(t, doc, "attr:ssd-kapacitet-gb"); ssdRow.BestIndex == nil || *ssdRow.BestIndex != 1 {
		t.Errorf("ssd BestIndex = %v, want 1 (1 TB > 512 GB)", ssdRow.BestIndex)
	}
}

func TestCompareListingsWarningsAndValidation(t *testing.T) {
	gw := &compareMockGateway{
		listings: map[int]domain.ListingDetail{
			1: {ID: 1, Title: "Laptop", Price: 500, CategoryID: 39, Available: true, Status: "active"},
			2: {ID: 2, Title: "Car", Price: 15000, CategoryID: 18, Available: false, Status: "sold"},
		},
		errs: map[int]error{
			3: errors.New("HTTP 404"),
		},
	}

	// Partial 404 + duplicate ID + cross-category + unavailable listing.
	doc, err := CompareListings(context.Background(), gw, CompareOptions{
		IDs: []string{"1", "1", "2", "3"},
	})
	if err != nil {
		t.Fatalf("CompareListings partial 404: %v", err)
	}
	if len(doc.Listings) != 2 {
		t.Fatalf("expected 2 surviving listings, got %d", len(doc.Listings))
	}
	joined := strings.Join(doc.Warnings, "\n")
	for _, want := range []string{
		"duplicate listing IDs ignored: 1",
		"listing 3 could not be fetched",
		"comparing listings from different categories: 39, 18",
		"listing 2 is unavailable (status: sold)",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("warnings missing %q:\n%s", want, joined)
		}
	}

	// Too few listings (< 2 distinct).
	if _, err := CompareListings(context.Background(), gw, CompareOptions{IDs: []string{"1", "1"}}); err == nil {
		t.Errorf("expected error for < 2 distinct IDs")
	}

	// Too many listings (> 10).
	if _, err := CompareListings(context.Background(), gw, CompareOptions{
		IDs: []string{"1", "2", "3", "4", "5", "6", "7", "8", "9", "10", "11"},
	}); err == nil || !strings.Contains(err.Error(), "at most 10") {
		t.Errorf("expected >10 error, got %v", err)
	}

	// Too few remaining after 404.
	if _, err := CompareListings(context.Background(), gw, CompareOptions{IDs: []string{"1", "3"}}); err == nil {
		t.Errorf("expected error when only 1 listing survives 404")
	}
}
