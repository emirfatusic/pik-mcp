package service

import (
	"context"
	"sync"
	"testing"

	"github.com/mustafaGlobal/pik-mcp/internal/core/domain"
)

func kwFilter(q domain.SearchQuery) *domain.AttributeFilter {
	for i := range q.ServerAttributes {
		if q.ServerAttributes[i].Descriptor.Code == "kilovata-kw" {
			return &q.ServerAttributes[i]
		}
	}
	return nil
}

func TestSimilarAddsServerPowerFilter(t *testing.T) {
	var mu sync.Mutex
	var sawKW bool
	gw := &pricingStubGateway{
		attrsFn: func(int) ([]domain.CategoryAttribute, error) { return carCategoryAttrs(), nil },
		listingFn: func(id int) (domain.ListingDetail, error) {
			d := octavia81049682()
			d.ID = id
			return d, nil
		},
		searchFn: func(q domain.SearchQuery) (domain.SearchResult, error) {
			if f := kwFilter(q); f != nil {
				mu.Lock()
				sawKW = f.Min != nil && *f.Min == 88 && f.Max != nil && *f.Max == 132 && queryHasAttr(q, "transmisija")
				mu.Unlock()
				ads := carPeers(1000, 6, 24000, 180000)
				return domain.SearchResult{Ads: ads, Meta: domain.SearchMeta{LastPage: 1, CurrentPage: 1}}, nil
			}
			ads := carPeers(2000, 20, 24000, 180000) // cards without kW: 1.6 TDI and 2.0 TDI alike
			return domain.SearchResult{Ads: ads, Meta: domain.SearchMeta{LastPage: 1, CurrentPage: 1}}, nil
		},
	}
	doc, err := FindSimilar(context.Background(), gw, SimilarRequest{IDOrURL: "81049682", Limit: 10, MaxPages: 1})
	if err != nil {
		t.Fatal(err)
	}
	if !sawKW {
		t.Fatal("find_similar must query peers with a server-side kW ±20% and gearbox filter")
	}
	if len(doc.Items) == 0 {
		t.Fatal("no similar items")
	}
	for _, it := range doc.Items {
		if it.ID >= 2000 {
			t.Fatalf("kW-unverified card %d ranked although enough kW-matched peers exist", it.ID)
		}
	}
}

func TestDealsBenchmarkAddsPowerFilter(t *testing.T) {
	var mu sync.Mutex
	var sawKW bool
	kw := 110
	gw := &pricingStubGateway{
		attrsFn: func(int) ([]domain.CategoryAttribute, error) { return carCategoryAttrs(), nil },
		searchFn: func(q domain.SearchQuery) (domain.SearchResult, error) {
			if f := kwFilter(q); f != nil {
				mu.Lock()
				sawKW = f.Min != nil && *f.Min == 88 && f.Max != nil && *f.Max == 132
				mu.Unlock()
			}
			ads := carPeers(1000, 5, 30000, 180000)
			cand := carPeers(1, 1, 20000, 180000)[0]
			cand.PowerKW = &kw
			ads = append(ads, cand)
			return domain.SearchResult{Ads: ads, Meta: domain.SearchMeta{LastPage: 1, CurrentPage: 1}}, nil
		},
	}
	_, err := FindDeals(context.Background(), gw, DealsRequest{
		CategoryIDs: []int{18}, BrandIDs: []int{77}, ModelIDs: []int{1450},
		HasPrice: true, MinDiscount: 15, MaxPages: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !sawKW {
		t.Fatal("deal benchmark for a car with known kW must filter peers by kW ±20% server-side")
	}
}
