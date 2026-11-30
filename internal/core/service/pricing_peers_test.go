package service

import (
	"context"
	"math"
	"strings"
	"testing"

	"github.com/mustafaGlobal/pik-mcp/internal/core/domain"
)

// octavia81049682 mirrors the bug report's G2 listing (live data 2026-11-30).
func octavia81049682() domain.ListingDetail {
	return domain.ListingDetail{
		ID: 81049682, Title: "Škoda Octavia 2.0 TDI DSG Style", CategoryID: 18,
		Brand: domain.Ref{ID: 77, Name: "Škoda"}, ModelID: 1450, Model: domain.Ref{ID: 1450, Name: "Octavia"},
		Price: 25500, State: "used", Status: "active", Available: true,
		Attributes: []domain.Attribute{
			{Code: "godiste", Type: "number", Value: float64(2017)},
			{Code: "gorivo", Type: "enum", Value: "Dizel"},
			{Code: "kilometra-a", Type: "number", Value: float64(177500)},
			{Code: "kilovata-kw", Type: "number", Value: float64(110)},
			{Code: "kubikaza", Type: "number", Value: float64(2)},
			{Code: "transmisija", Type: "enum", Value: "Automatik"},
			{Code: "tip", Type: "enum", Value: "Limuzina"},
			{Code: "pogon", Type: "enum", Value: "Prednji"},
		},
	}
}

func TestAdFromDetailReadsMileageAndSpecs(t *testing.T) {
	ad := adFromDetail(octavia81049682())
	if ad.KM == nil || *ad.KM != 177500 {
		t.Fatalf("km = %v (kilometra-a not read)", ad.KM)
	}
	if ad.PowerKW == nil || *ad.PowerKW != 110 {
		t.Fatalf("kW = %v", ad.PowerKW)
	}
	if ad.Transmission != "Automatik" || ad.Body != "Limuzina" {
		t.Fatalf("transmission=%q body=%q", ad.Transmission, ad.Body)
	}
	if ad.EngineCC == nil || *ad.EngineCC != 2000 {
		t.Fatalf("engine cc = %v", ad.EngineCC)
	}
}

func carCategoryAttrs() []domain.CategoryAttribute {
	return []domain.CategoryAttribute{
		{ID: 2, Name: "godiste", DisplayName: "Godište", Type: "number", InputType: "select-range"},
		{ID: 7, Name: "gorivo", DisplayName: "Gorivo", Type: "enum", InputType: "select", Options: []string{"Dizel", "Benzin"}},
		{ID: 52, Name: "transmisija", DisplayName: "Transmisija", Type: "enum", InputType: "select", Options: []string{"Automatik", "Manuelni"}},
		{ID: 3, Name: "kilometra-a", DisplayName: "Kilometraža", Type: "number", InputType: "text-range"},
		{ID: 1144, Name: "kubikaza", DisplayName: "Kubikaža", Type: "number", InputType: "select-range"},
		{ID: 5, Name: "kilovata-kw", DisplayName: "Snaga motora (KW)", Type: "number", InputType: "text-range"},
		{ID: 59, Name: "tip", DisplayName: "Tip", Type: "enum", InputType: "select", Options: []string{"Limuzina", "Karavan"}},
		{ID: 2052, Name: "pogon", DisplayName: "Pogon", Type: "enum", InputType: "select", Options: []string{"Prednji", "Sva četiri"}},
	}
}

func queryHasAttr(q domain.SearchQuery, code string) bool {
	for _, f := range q.ServerAttributes {
		if f.Descriptor.Code == code {
			return true
		}
	}
	return false
}

func carPeers(startID, n int, price float64, km int) []domain.Ad {
	var out []domain.Ad
	for i := 0; i < n; i++ {
		y, k := 2017, km
		out = append(out, domain.Ad{ID: startID + i, Title: "Škoda Octavia", Price: price + float64(i*100), Available: true,
			Status: "active", State: "used", CategoryID: 18, BrandID: 77, ModelID: 1450, Year: &y, KM: &k, Fuel: "dizel"})
	}
	return out
}

func ladderGateway(search func(domain.SearchQuery) []domain.Ad) *pricingStubGateway {
	return &pricingStubGateway{
		listingFn: func(int) (domain.ListingDetail, error) { return octavia81049682(), nil },
		attrsFn:   func(int) ([]domain.CategoryAttribute, error) { return carCategoryAttrs(), nil },
		searchFn: func(q domain.SearchQuery) (domain.SearchResult, error) {
			ads := search(q)
			return domain.SearchResult{Ads: ads, Meta: domain.SearchMeta{Total: len(ads), LastPage: 1, CurrentPage: 1}}, nil
		},
	}
}

func containsString(xs []string, want string) bool {
	for _, x := range xs {
		if x == want {
			return true
		}
	}
	return false
}

func TestSuggestPriceUsesTightPeersFirst(t *testing.T) {
	gw := ladderGateway(func(q domain.SearchQuery) []domain.Ad {
		if queryHasAttr(q, "kilometra-a") && queryHasAttr(q, "transmisija") && queryHasAttr(q, "kilovata-kw") {
			return carPeers(1000, 6, 22000, 177500)
		}
		return carPeers(2000, 25, 15000, 250000) // the broad, mixed peer set of the bug report
	})
	out, err := SuggestListingPrice(context.Background(), gw, PriceSuggestRequest{IDOrURL: "81049682"})
	if err != nil {
		t.Fatal(err)
	}
	if out.SampleSize != 6 || out.Stats == nil || out.Stats.Median < 22000 || out.Stats.Median > 22500 {
		t.Fatalf("sample=%d stats=%+v", out.SampleSize, out.Stats)
	}
	if len(out.WideningSteps) != 1 || out.WideningSteps[0].Level != 0 || out.WideningSteps[0].Peers != 6 {
		t.Fatalf("steps = %+v", out.WideningSteps)
	}
	for _, f := range []string{"transmisija:Automatik", "kilovata-kw:99-121", "tip:Limuzina", "pogon:Prednji", "godiste:2016-2018", "kilometra-a:127500-227500"} {
		if !containsString(out.AppliedFilters, f) {
			t.Errorf("applied_filters missing %q: %v", f, out.AppliedFilters)
		}
	}
	if len(out.Peers) != 6 || !out.KMAdjusted {
		t.Fatalf("peers=%d km_adjusted=%v", len(out.Peers), out.KMAdjusted)
	}
}

func TestSuggestPriceWidensStepByStep(t *testing.T) {
	gw := ladderGateway(func(q domain.SearchQuery) []domain.Ad {
		switch {
		case queryHasAttr(q, "kilometra-a"):
			return carPeers(1000, 2, 22000, 177500)
		case queryHasAttr(q, "tip"):
			return carPeers(1000, 5, 22000, 177500)
		default:
			return carPeers(2000, 25, 15000, 250000)
		}
	})
	out, err := SuggestListingPrice(context.Background(), gw, PriceSuggestRequest{IDOrURL: "81049682"})
	if err != nil {
		t.Fatal(err)
	}
	if len(out.WideningSteps) != 2 || out.WideningSteps[0].Peers != 2 || out.WideningSteps[1].Level != 1 || out.WideningSteps[1].Peers != 5 {
		t.Fatalf("steps = %+v", out.WideningSteps)
	}
	if out.SampleSize != 5 || out.PeerMatchLevel == nil || *out.PeerMatchLevel != 1 {
		t.Fatalf("sample=%d level=%v", out.SampleSize, out.PeerMatchLevel)
	}
	if containsString(out.AppliedFilters, "kilometra-a:127500-227500") {
		t.Fatalf("km filter must be dropped at level 1: %v", out.AppliedFilters)
	}
}

func TestKMAdjustment(t *testing.T) {
	cases := []struct {
		price         float64
		peerKM, srcKM int
		want          float64
	}{
		{20000, 227500, 177500, 21000}, // peer drove 50,000 km more: worth +5% at the source's mileage
		{20000, 127500, 177500, 19000},
		{20000, 477500, 177500, 23000}, // clamped at +15%
		{20000, 0, 177500, 17000},      // clamped at -15%
	}
	for _, c := range cases {
		if got := kmAdjustedPrice(c.price, c.peerKM, c.srcKM); math.Abs(got-c.want) > 0.01 {
			t.Errorf("kmAdjustedPrice(%v,%d,%d) = %v, want %v", c.price, c.peerKM, c.srcKM, got, c.want)
		}
	}
}

func TestPriceConfidenceLevels(t *testing.T) {
	cases := []struct {
		count, level int
		truncated    bool
		want         string
	}{
		{20, 0, false, "high"},
		{20, 1, false, "high"},
		{20, 0, true, "medium"}, // sample capped: more peers existed than were used
		{10, 2, false, "medium"},
		{20, 3, false, "low"},
		{10, 3, false, "low"},
		{6, 0, false, "low"},
		{2, 0, false, "insufficient"},
	}
	for _, c := range cases {
		if got := peerConfidence(c.count, c.level, c.truncated); got != c.want {
			t.Errorf("peerConfidence(%d, level %d, truncated %v) = %q, want %q", c.count, c.level, c.truncated, got, c.want)
		}
	}
}

func TestLegacyCarBenchmarkIsLowConfidence(t *testing.T) {
	gw := ladderGateway(func(q domain.SearchQuery) []domain.Ad {
		if len(q.ServerAttributes) > 1 {
			return nil // no spec-matched peers at any level
		}
		return carPeers(2000, 30, 20000, 177500) // the broad brand/model/year set
	})
	out, err := SuggestListingPrice(context.Background(), gw, PriceSuggestRequest{IDOrURL: "81049682"})
	if err != nil {
		t.Fatal(err)
	}
	if out.Confidence != "low" {
		t.Fatalf("legacy mixed-peer benchmark must be low confidence, got %q (sample %d)", out.Confidence, out.SampleSize)
	}
	if out.Comparison == nil || !strings.HasPrefix(out.Comparison.Summary, "low confidence: ") {
		t.Fatalf("comparison summary must carry the caveat: %+v", out.Comparison)
	}
}

func TestNonCarConfidenceUnchanged(t *testing.T) {
	gw := &pricingStubGateway{
		listingFn: func(id int) (domain.ListingDetail, error) {
			return domain.ListingDetail{ID: id, Title: "Samsung Galaxy S24", CategoryID: 31, Price: 900, State: "used", Status: "active", Available: true}, nil
		},
		searchFn: func(q domain.SearchQuery) (domain.SearchResult, error) {
			var ads []domain.Ad
			for i := 0; i < 6; i++ {
				ads = append(ads, domain.Ad{ID: 100 + i, CategoryID: 31, Title: "Samsung Galaxy S24", Price: 700 + float64(i*20), State: "used", Available: true, Status: "active"})
			}
			return domain.SearchResult{Ads: ads, Meta: domain.SearchMeta{LastPage: 1, CurrentPage: 1}}, nil
		},
	}
	out, err := SuggestListingPrice(context.Background(), gw, PriceSuggestRequest{IDOrURL: "5"})
	if err != nil {
		t.Fatal(err)
	}
	if out.SampleSize != 6 || out.Confidence != priceConfidence(6) {
		t.Fatalf("non-car confidence changed: sample=%d confidence=%q", out.SampleSize, out.Confidence)
	}
	if out.Comparison != nil && strings.HasPrefix(out.Comparison.Summary, "low confidence: ") {
		t.Fatalf("non-car summary must be unchanged: %q", out.Comparison.Summary)
	}
}

func TestDealsKWBandBuckets(t *testing.T) {
	if lo, hi := dealsKWBand(110); lo != 88 || hi != 132 {
		t.Fatalf("band(110) = %d-%d", lo, hi)
	}
	a1, b1 := dealsKWBand(105)
	a2, b2 := dealsKWBand(110)
	if a1 != a2 || b1 != b2 {
		t.Fatalf("105 kW and 110 kW must share one benchmark band: %d-%d vs %d-%d", a1, b1, a2, b2)
	}
}
