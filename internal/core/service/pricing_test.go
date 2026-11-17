package service

import (
	"context"
	"testing"

	"github.com/mustafaGlobal/pik-mcp/internal/core/domain"
)

type pricingStubGateway struct {
	searchFn  func(domain.SearchQuery) (domain.SearchResult, error)
	listingFn func(int) (domain.ListingDetail, error)
	attrsFn   func(int) ([]domain.CategoryAttribute, error)
}

func (g *pricingStubGateway) SearchAds(_ context.Context, q domain.SearchQuery) (domain.SearchResult, error) {
	if g.searchFn != nil {
		return g.searchFn(q)
	}
	return domain.SearchResult{}, nil
}

func (g *pricingStubGateway) Listing(_ context.Context, id int) (domain.ListingDetail, error) {
	if g.listingFn != nil {
		return g.listingFn(id)
	}
	return domain.ListingDetail{ID: id}, nil
}

func (g *pricingStubGateway) Categories(context.Context) ([]domain.Category, error) { return nil, nil }
func (g *pricingStubGateway) CategoryAttributes(_ context.Context, catID int) ([]domain.CategoryAttribute, error) {
	if g.attrsFn != nil {
		return g.attrsFn(catID)
	}
	return nil, nil
}
func (g *pricingStubGateway) Locations(context.Context) ([]domain.Country, error) { return nil, nil }
func (g *pricingStubGateway) Cities(context.Context, int) ([]domain.City, error)  { return nil, nil }
func (g *pricingStubGateway) Brands(context.Context, int) ([]domain.Brand, domain.BrandMeta, error) {
	return nil, domain.BrandMeta{}, nil
}
func (g *pricingStubGateway) Models(context.Context, int, int) ([]domain.Model, error) {
	return nil, nil
}

func TestSuggestListingPrice_ByIDAndComparison(t *testing.T) {
	gw := &pricingStubGateway{
		listingFn: func(id int) (domain.ListingDetail, error) {
			return domain.ListingDetail{
				ID:         id,
				Title:      "Volkswagen Golf 7 2.0 TDI",
				CategoryID: 18,
				Brand:      domain.Ref{ID: 5, Name: "Volkswagen"},
				ModelID:    42,
				Model:      domain.Ref{ID: 42, Name: "Golf"},
				Price:      24500,
				State:      "used",
				Status:     "inactive",
				Attributes: []domain.Attribute{
					{Code: "godiste", Name: "Godište", Type: "number", Value: float64(2016)},
					{Code: "gorivo", Name: "Gorivo", Type: "string", Value: "Dizel"},
					{Code: "kilovata-kw", Name: "Kilovata (KW)", Type: "number", Value: float64(110)},
				},
			}, nil
		},
		searchFn: func(q domain.SearchQuery) (domain.SearchResult, error) {
			// Verify no self-anchoring price window was imposed.
			if q.PriceFrom != nil || q.PriceTo != nil {
				t.Fatalf("expected unbiased benchmark search without price bounds, got from=%v to=%v", q.PriceFrom, q.PriceTo)
			}
			return domain.SearchResult{
				Ads: []domain.Ad{
					{ID: 100, Title: "Golf 7 2.0 TDI", CategoryID: 18, BrandID: 5, ModelID: 42, Price: 24500, Available: true, Status: "active"}, // self, excluded
					{ID: 101, Title: "Golf 7 2.0 TDI 2016", CategoryID: 18, BrandID: 5, ModelID: 42, Price: 18000, Available: true, Status: "active"},
					{ID: 102, Title: "Golf 7 2.0 TDI 2016", CategoryID: 18, BrandID: 5, ModelID: 42, Price: 19000, Available: true, Status: "active"},
					{ID: 103, Title: "Golf 7 2.0 TDI 2016", CategoryID: 18, BrandID: 5, ModelID: 42, Price: 20000, Available: true, Status: "active"},
					{ID: 104, Title: "Golf 7 2.0 TDI 2016", CategoryID: 18, BrandID: 5, ModelID: 42, Price: 21000, Available: true, Status: "active"},
					{ID: 105, Title: "Golf 7 2.0 TDI 2016", CategoryID: 18, BrandID: 5, ModelID: 42, Price: 22000, Available: true, Status: "active"},
				},
				Meta: domain.SearchMeta{Total: 6, CurrentPage: 1, LastPage: 1},
			}, nil
		},
	}

	res, err := SuggestListingPrice(context.Background(), gw, PriceSuggestRequest{IDOrURL: "100"})
	if err != nil {
		t.Fatalf("SuggestListingPrice: %v", err)
	}
	if res.SampleSize != 5 || res.Stats == nil {
		t.Fatalf("expected 5 peers, got %+v", res)
	}
	if res.Stats.Median != 20000 {
		t.Fatalf("expected median 20000, got %.2f", res.Stats.Median)
	}
	if res.FastSalePriceKM == nil || *res.FastSalePriceKM != res.Stats.P25 {
		t.Fatalf("expected fast-sale == p25 (%.2f), got %v", res.Stats.P25, res.FastSalePriceKM)
	}
	if res.CompetitivePriceKM == nil || *res.CompetitivePriceKM >= res.Stats.Median || *res.CompetitivePriceKM < *res.FastSalePriceKM {
		t.Fatalf("unexpected competitive price: %v (fast=%v median=%.2f)", res.CompetitivePriceKM, res.FastSalePriceKM, res.Stats.Median)
	}
	if res.Comparison == nil || res.Comparison.Position != "overpriced" {
		t.Fatalf("expected overpriced comparison for 24500 vs median 20000, got %+v", res.Comparison)
	}
}

func TestSuggestListingPrice_SyntheticAndRealEstateM2(t *testing.T) {
	peers := map[int]domain.ListingDetail{
		201: {ID: 201, Title: "Stan 60 m2", CategoryID: 23, Price: 180000, Status: "active", Attributes: []domain.Attribute{
			{Code: "kvadrata", Value: float64(60)},
			{Code: "stanje", Value: "Novogradnja"},
		}},
		202: {ID: 202, Title: "Stan 70 m2", CategoryID: 23, Price: 224000, Status: "active", Attributes: []domain.Attribute{
			{Code: "kvadrata", Value: float64(70)},
			{Code: "stanje", Value: "Novogradnja"},
		}},
		203: {ID: 203, Title: "Stan 80 m2", CategoryID: 23, Price: 280000, Status: "active", Attributes: []domain.Attribute{
			{Code: "kvadrata", Value: float64(80)},
			{Code: "stanje", Value: "Novogradnja"},
		}},
		204: {ID: 204, Title: "Stan 65 m2", CategoryID: 23, Price: 130000, Status: "active", Attributes: []domain.Attribute{
			{Code: "kvadrata", Value: float64(65)},
			{Code: "stanje", Value: "Renoviran"},
		}},
	}
	gw := &pricingStubGateway{
		listingFn: func(id int) (domain.ListingDetail, error) {
			return peers[id], nil
		},
		searchFn: func(domain.SearchQuery) (domain.SearchResult, error) {
			return domain.SearchResult{
				Ads: []domain.Ad{
					{ID: 201, Title: "Stan 60 m2", CategoryID: 23, Price: 180000, Status: "active"},
					{ID: 202, Title: "Stan 70 m2", CategoryID: 23, Price: 224000, Status: "active"},
					{ID: 203, Title: "Stan 80 m2", CategoryID: 23, Price: 280000, Status: "active"},
					{ID: 204, Title: "Stan 65 m2", CategoryID: 23, Price: 130000, Status: "active"},
				},
				Meta: domain.SearchMeta{Total: 4, CurrentPage: 1, LastPage: 1},
			}, nil
		},
	}

	area := 65.0
	ask := 205000.0
	res, err := SuggestListingPrice(context.Background(), gw, PriceSuggestRequest{
		Title:       "Stan 65 m2 Novo Sarajevo",
		CategoryID:  23,
		AttrSpecs:   []string{"stanje:Novogradnja"},
		AreaM2:      &area,
		AskingPrice: &ask,
	})
	if err != nil {
		t.Fatalf("SuggestListingPrice real estate: %v", err)
	}
	if res.BenchmarkUnit != "KM/m2" || res.UnitStats == nil {
		t.Fatalf("expected KM/m2 unit stats, got %+v", res)
	}
	// Novogradnja peers: 3000, 3200, 3500 -> median 3200 KM/m2.
	if res.SampleSize != 3 || res.UnitStats.Median != 3200 {
		t.Fatalf("expected 3 condition-matched peers with median 3200 KM/m2, got n=%d median=%.2f", res.SampleSize, res.UnitStats.Median)
	}
	// Scaled to 65 m2 -> median 208,000 KM; ask 205,000 KM is competitive!
	if res.Stats == nil || res.Stats.Median != 208000 {
		t.Fatalf("expected scaled median 208000 KM, got %+v", res.Stats)
	}
	if res.Comparison == nil || res.Comparison.Position != "competitive" {
		t.Fatalf("expected competitive position for 205k vs 208k median, got %+v", res.Comparison)
	}
}

func TestSuggestListingPrice_ValidationAndEmpty(t *testing.T) {
	gw := &pricingStubGateway{}
	if _, err := SuggestListingPrice(context.Background(), gw, PriceSuggestRequest{}); err == nil {
		t.Fatal("expected error when neither id nor title/category given")
	}

	res, err := SuggestListingPrice(context.Background(), gw, PriceSuggestRequest{Title: "Rare Item", CategoryID: 10})
	if err != nil {
		t.Fatalf("unexpected error on empty market: %v", err)
	}
	if res.Confidence != "insufficient" || res.SampleSize != 0 {
		t.Fatalf("expected insufficient confidence on empty market, got %+v", res)
	}
}
