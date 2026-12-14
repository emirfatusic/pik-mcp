package domain

import (
	"strings"
	"testing"
	"time"
)

func intPtr(i int) *int { return &i }

func TestTriStateAttributes(t *testing.T) {
	d := ListingDetail{Attributes: []Attribute{
		{Code: "abs", Type: "string", Value: "false"},
		{Code: "airbag", Type: "string", Value: "false"},
		{Code: "esp", Type: "string", Value: "true"},
		{Code: "godiste", Type: "number", Value: float64(2012)},
		{Code: "gorivo", Type: "string", Value: "Benzin"},
	}}
	got := d.TriStateAttributes()
	if got["abs"] != nil {
		t.Errorf("abs false must become nil, got %#v", got["abs"])
	}
	if got["airbag"] != nil {
		t.Errorf("airbag false must become nil, got %#v", got["airbag"])
	}
	if got["esp"] != true {
		t.Errorf("esp = %#v, want true", got["esp"])
	}
	if got["godiste"] != float64(2012) {
		t.Errorf("godiste = %#v", got["godiste"])
	}
	if got["gorivo"] != "Benzin" {
		t.Errorf("gorivo = %#v", got["gorivo"])
	}
}

func TestAttributeSetFindTolerant(t *testing.T) {
	set := AttributeSet{Descriptors: []AttributeDescriptor{
		{ID: 3, Code: "kilometra-a", Name: "Kilometraža", Type: "number"},
		{ID: 7, Code: "gorivo", Name: "Gorivo", Type: "enum", Values: []string{"Dizel", "Benzin"}},
	}}
	for _, want := range []string{"kilometra-a", "Kilometraza", "KILOMETRAŽA", "3"} {
		if d, ok := set.Find(want); !ok || d.ID != 3 {
			t.Errorf("Find(%q) = %+v, %v", want, d, ok)
		}
	}
	if d, ok := set.Find("gorivo"); !ok || d.ID != 7 {
		t.Errorf("Find(gorivo) = %+v, %v", d, ok)
	}
	// The documented AC1 spelling uses fuel for gorivo.
	if d, ok := set.Find("fuel"); !ok || d.ID != 7 {
		t.Errorf("Find(fuel) = %+v, %v", d, ok)
	}
	if d, ok := set.Find("km"); !ok || d.ID != 3 {
		t.Errorf("Find(km) = %+v, %v", d, ok)
	}
	if _, ok := set.Find("nope"); ok {
		t.Error("Find(nope) unexpectedly succeeded")
	}
}

func TestApplyFiltersAvailability(t *testing.T) {
	ads := []Ad{
		{ID: 1, Title: "available", Available: true, Status: "active"},
		{ID: 2, Title: "sold", Available: false, Status: "sold"},
		{ID: 3, Title: "unknown"}, // no availability signal
		{ID: 4, Title: "active-avail-false", Available: false, Status: "active"},
	}
	got := ApplyFilters(ads, nil, ListingFilters{Availability: AvailabilityAvailable})
	if len(got.Ads) != 3 {
		t.Fatalf("available filter kept %d, want 3: %+v", len(got.Ads), got.Ads)
	}
	got = ApplyFilters(ads, nil, ListingFilters{Availability: AvailabilitySold})
	if len(got.Ads) != 1 || got.Ads[0].ID != 2 {
		t.Fatalf("sold filter = %+v, want only id 2", got.Ads)
	}
}

func TestApplyFiltersDistanceAndYear(t *testing.T) {
	ads := []Ad{{
		ID: 1, Year: intPtr(2012), KM: intPtr(100000),
		CityLat: 44.5391, CityLon: 18.6752,
	}}
	near := &GeoPoint{Lat: 44.5391, Lon: 18.6752, Name: "Tuzla"}
	got := ApplyFilters(ads, nil, ListingFilters{Near: near, RadiusKM: 80})
	if len(got.Ads) != 1 || got.Ads[0].DistanceKM == nil || *got.Ads[0].DistanceKM > 1 {
		t.Fatalf("distance filter = %+v", got.Ads)
	}
	got = ApplyFilters(ads, nil, ListingFilters{MinYear: intPtr(2013)})
	if len(got.Ads) != 0 {
		t.Errorf("min-year filter kept %+v", got.Ads)
	}
}

func TestDedupeKeepsCheapest(t *testing.T) {
	ads := []Ad{
		{ID: 79637486, Title: "Skoda Roomster 1.4 2008", BrandID: 5, Year: intPtr(2008), KM: intPtr(180000), Price: 8000, Images: []string{"a", "b"}},
		{ID: 80246546, Title: "Skoda Roomster 1.4 2008 god", BrandID: 5, Year: intPtr(2008), KM: intPtr(180000), Price: 6800, Images: []string{"a"}},
	}
	res := Dedupe(ads, true)
	if res.Groups != 1 {
		t.Fatalf("groups = %d, want 1 (%+v)", res.Groups, ads)
	}
	if ads[0].DuplicateOf == nil || *ads[0].DuplicateOf != 80246546 {
		t.Errorf("expensive ad duplicate_of = %v", ads[0].DuplicateOf)
	}
	if ads[1].DuplicateOf != nil {
		t.Errorf("cheapest ad must be canonical")
	}
	res = Dedupe(ads, false)
	if len(res.Ads) != 1 || res.Ads[0].ID != 80246546 {
		t.Errorf("hidden result = %+v", res.Ads)
	}
}

func TestFacets(t *testing.T) {
	ads := []Ad{
		{Year: intPtr(2012), Fuel: "benzin"},
		{Year: intPtr(2012), Fuel: "dizel"},
		{Year: intPtr(2013), Fuel: "benzin"},
	}
	fs := Facets(ads, []string{"fuel", "year"})
	if len(fs) != 2 {
		t.Fatalf("facets = %+v", fs)
	}
	if fs[0].Values[0].Value != "benzin" || fs[0].Values[0].Count != 2 {
		t.Errorf("fuel facet = %+v", fs[0])
	}
}

func TestCurrency(t *testing.T) {
	if got := FormatMoney(9779, CurrencyEUR); !strings.Contains(got, "EUR") {
		t.Errorf("FormatMoney = %q", got)
	}
	if RoundKM(EURToKM(5000)) != 9779 {
		t.Errorf("budget 5000 EUR = %d KM", RoundKM(EURToKM(5000)))
	}
}

func TestResolveAttributeSpecs(t *testing.T) {
	set := AttributeSet{CategoryID: 18, Descriptors: []AttributeDescriptor{
		{ID: 2, Code: "godiste", Name: "Godište", Type: "number"},
		{ID: 7, Code: "gorivo", Name: "Gorivo", Type: "enum", Values: []string{"Dizel", "Benzin", "Plin"}},
		{ID: 2416, Code: "abs", Name: "ABS", Type: "bool"},
	}}
	fs, err := ResolveAttributeSpecs(set, []string{"gorivo:benzin", "Godiste:2008-2013", "ABS:da"})
	if err != nil {
		t.Fatal(err)
	}
	if len(fs) != 3 {
		t.Fatalf("filters = %+v", fs)
	}
	if fs[0].Encode() != "7(Benzin)" {
		t.Errorf("gorivo encode = %q", fs[0].Encode())
	}
	if fs[1].Encode() != "2(2008-2013)" {
		t.Errorf("godiste encode = %q", fs[1].Encode())
	}
	if fs[2].Encode() != "2416(true)" {
		t.Errorf("abs encode = %q", fs[2].Encode())
	}

	_, err = ResolveAttributeSpecs(set, []string{"gorivo:nuklearno"})
	if err == nil || !strings.Contains(err.Error(), "Dizel") {
		t.Errorf("unknown value error = %v", err)
	}
	_, err = ResolveAttributeSpecs(set, []string{"nepostoji:1"})
	if err == nil || !strings.Contains(err.Error(), "gorivo") {
		t.Errorf("unknown code error = %v", err)
	}
}

func TestParseAgeDuration(t *testing.T) {
	d, err := ParseAgeDuration("7d")
	if err != nil {
		t.Fatal(err)
	}
	if d != 7*24*time.Hour {
		t.Errorf("7d = %v", d)
	}
	if _, err := ParseAgeDuration("nonsense"); err == nil {
		t.Error("expected error")
	}
}

func TestStripHTML(t *testing.T) {
	got := StripHTML("<p>Drugi vlasnik.</p><p>Servisna&nbsp;knjiga<br>ABS</p>")
	want := "Drugi vlasnik.\nServisna knjiga\nABS"
	if got != want {
		t.Errorf("StripHTML = %q, want %q", got, want)
	}
}

func TestEngineCCNormalizesLitres(t *testing.T) {
	if got := NormalizeEngineCC(1.9); got != 1900 {
		t.Errorf("NormalizeEngineCC(1.9) = %v, want 1900", got)
	}
	if got := NormalizeEngineCC(1598); got != 1598 {
		t.Errorf("NormalizeEngineCC(1598) = %v, want 1598", got)
	}
}

func TestPriceFromAdUsesCurrentPriceAsDiscounted(t *testing.T) {
	regular := parseFloatAny(int(27300))
	ad := Ad{Price: 26500, HasDiscount: true, OriginalPrice: regular, DiscountedPrice: parseFloatAny(int(27300))}
	p := PriceFromAd(ad)
	if p.Amount != 26500 || p.Regular == nil || *p.Regular != 27300 {
		t.Fatalf("price = %+v", p)
	}
	if p.Discounted == nil || *p.Discounted != 26500 {
		t.Errorf("discounted = %v, want current price 26500", p.Discounted)
	}
	if pct := ad.DiscountPercent(); pct <= 0 {
		t.Errorf("DiscountPercent() = %v, want > 0 even when DiscountedPrice == OriginalPrice", pct)
	}
}

func TestDiscountEndsAtAcceptsUnixAndString(t *testing.T) {
	unix := discountEndsAtString([]byte("1793445940"))
	if unix == nil || *unix != "2026-10-31T11:25:40Z" {
		t.Errorf("unix = %v", unix)
	}
	str := discountEndsAtString([]byte(`"2026-10-31T11:25:40Z"`))
	if str == nil || *str != "2026-10-31T11:25:40Z" {
		t.Errorf("string = %v", str)
	}
	if discountEndsAtString([]byte("null")) != nil {
		t.Error("null should be nil")
	}
}

func TestDedupeDoesNotMergeDifferentYears(t *testing.T) {
	ads := []Ad{
		{ID: 1, Title: "VW Golf 7 1.6 TDI", UserID: 9, Year: intPtr(2015), Price: 10000},
		{ID: 2, Title: "VW Golf 7 1.6 TDI", UserID: 9, Year: intPtr(2018), Price: 15000},
	}
	res := Dedupe(ads, true)
	if res.Groups != 0 || ads[1].DuplicateOf != nil {
		t.Fatalf("different years merged: groups=%d duplicate=%v", res.Groups, ads[1].DuplicateOf)
	}
}

func TestFindAttributeAcceptsEquipmentAliases(t *testing.T) {
	d := ListingDetail{Attributes: []Attribute{
		{Code: "klima", Name: "Klima uređaj", Value: true},
		{Code: "tempomat", Name: "Tempomat", Value: true},
	}}
	for _, name := range []string{"klima", "ac", "air-conditioning", "cruise", "tempomat"} {
		if _, ok := d.FindAttribute(name); !ok {
			t.Errorf("FindAttribute(%q) = not found", name)
		}
	}
	if _, ok := d.FindAttribute("abs"); ok {
		t.Error("FindAttribute(abs) unexpectedly found")
	}
}

func TestRequireAcceptsEnumEquipmentPresence(t *testing.T) {
	ads := []Ad{
		{ID: 1, Title: "with climate"},
		{ID: 2, Title: "no climate"},
		{ID: 3, Title: "old style"},
		{ID: 4, Title: "digital climate"},
		{ID: 5, Title: "both undeclared"},
	}
	details := map[int]*ListingDetail{
		1: {Attributes: []Attribute{{Code: "klima", Name: "Klimatizacija", Value: "Dvozonska"}}},
		2: {Attributes: []Attribute{{Code: "klima", Name: "Klimatizacija", Value: nil}}},
		3: {Attributes: []Attribute{{Code: "tempomat", Name: "Tempomat", Value: true}}},
		4: {Attributes: []Attribute{
			{Code: "klima", Name: "Klimatizacija", Value: nil},
			{Code: "digitalna-klima", Name: "Digitalna klima", Value: true},
		}},
		5: {Attributes: []Attribute{
			{Code: "klima", Name: "Klimatizacija", Value: nil},
			{Code: "digitalna-klima", Name: "Digitalna klima", Value: nil},
		}},
	}
	res := ApplyFilters(ads, details, ListingFilters{Require: []string{"ac"}})
	if len(res.Ads) != 2 || res.Ads[0].ID != 1 || res.Ads[1].ID != 4 {
		t.Fatalf("require ac = %+v, want listings 1 and 4", res.Ads)
	}
}

func TestParseListingID(t *testing.T) {
	tests := []struct {
		in      string
		want    int
		wantErr bool
	}{
		{in: "79571154", want: 79571154},
		{in: "https://olx.ba/artikal/79571154", want: 79571154},
		{in: "https://www.olx.ba/artikal/79571154/laptop-lenovo?ref=1#top", want: 79571154},
		{in: "http://olx.ba/artikal/80511083/", want: 80511083},
		{in: "olx.ba/artikal/12345", want: 12345},
		{in: "https://example.com/artikal/79571154", wantErr: true},
		{in: "0", wantErr: true},
		{in: "not-an-id", wantErr: true},
	}
	for _, tt := range tests {
		got, err := ParseListingID(tt.in)
		if tt.wantErr {
			if err == nil {
				t.Errorf("ParseListingID(%q) = %d, want error", tt.in, got)
			}
			continue
		}
		if err != nil || got != tt.want {
			t.Errorf("ParseListingID(%q) = %d, %v; want %d", tt.in, got, err, tt.want)
		}
	}
}

func TestResolveAttributeOperatorsAndMerging(t *testing.T) {
	set := AttributeSet{CategoryID: 39, Descriptors: []AttributeDescriptor{
		{ID: 265, Code: "display-incha", Name: "Display", Type: "enum", Filterable: true, Values: []string{"14", "14.1", "15.6"}},
		{ID: 4784, Code: "ssd-kapacitet-gb", Name: "SSD", Type: "number", Filterable: true},
		{ID: 5054, Code: "model-procesora", Name: "Model procesora", Type: "string", Filterable: true},
	}}

	fs, err := ResolveAttributeSpecs(set, []string{
		"display-incha:14|14.1",
		"display-incha:14",
		"ssd-kapacitet-gb>=256",
		"ssd-kapacitet-gb<=512",
		"model-procesora:1235U",
	})
	if err != nil {
		t.Fatalf("ResolveAttributeSpecs: %v", err)
	}
	if len(fs) != 3 {
		t.Fatalf("merged filters = %d (%+v), want 3", len(fs), fs)
	}
	if got := fs[0].Encode(); got != "265(14,14.1)" {
		t.Errorf("enum OR encode = %q, want 265(14,14.1)", got)
	}
	if got := fs[1].Encode(); got != "4784(256-512)" {
		t.Errorf("numeric merged encode = %q, want 4784(256-512)", got)
	}
	if !fs[2].NeedsClientCheck() || fs[2].Values[0] != "1235U" {
		t.Errorf("string filter = %+v", fs[2])
	}

	strict, err := ResolveAttributeSpec(set, "ssd-kapacitet-gb>256")
	if err != nil {
		t.Fatalf("strict >: %v", err)
	}
	if !strict.StrictMin || !strict.NeedsClientCheck() || strict.Encode() != "4784(256-)" {
		t.Errorf("strict filter = %+v", strict)
	}

	if _, err := ResolveAttributeSpec(set, "display-incha>=14"); err == nil {
		t.Error("expected error for >= on enum attribute")
	}
}

func TestApplyFiltersAttrChecksStrictAndString(t *testing.T) {
	set := AttributeSet{CategoryID: 39, Descriptors: []AttributeDescriptor{
		{ID: 4784, Code: "ssd-kapacitet-gb", Type: "number", Filterable: true},
		{ID: 5054, Code: "model-procesora", Type: "string", Filterable: true},
	}}
	fs, err := ResolveAttributeSpecs(set, []string{"ssd-kapacitet-gb>256", "model-procesora:1235U"})
	if err != nil {
		t.Fatal(err)
	}
	ads := []Ad{{ID: 1}, {ID: 2}, {ID: 3}}
	details := map[int]*ListingDetail{
		1: {ID: 1, Attributes: []Attribute{
			{Code: "ssd-kapacitet-gb", Type: "number", Value: float64(256)},
			{Code: "model-procesora", Type: "string", Value: "I5 1235U"},
		}},
		2: {ID: 2, Attributes: []Attribute{
			{Code: "ssd-kapacitet-gb", Type: "number", Value: float64(512)},
			{Code: "model-procesora", Type: "string", Value: "Intel Core i5-1235U"},
		}},
		3: {ID: 3, Attributes: []Attribute{
			{Code: "ssd-kapacitet-gb", Type: "number", Value: float64(512)},
			{Code: "model-procesora", Type: "string", Value: "i5-1135G7"},
		}},
	}
	res := ApplyFilters(ads, details, ListingFilters{AttrChecks: fs})
	if len(res.Ads) != 1 || res.Ads[0].ID != 2 {
		t.Fatalf("filtered = %+v, want only ID 2", res.Ads)
	}
}

func TestBuildSimilarQueriesAndScoreSimilarity(t *testing.T) {
	src := ListingDetail{
		ID:         79571154,
		Title:      `Laptop Lenovo i5 1235U 12gen. 14" 256SSD`,
		Price:      500,
		State:      "used",
		CategoryID: 39,
		Brand:      Ref{ID: 986, Name: "Lenovo"},
		Attributes: []Attribute{
			{Code: "display-incha", Type: "string", Value: "14.1"},
			{Code: "ram", Type: "string", Value: "8 GB"},
			{Code: "model-procesora", Type: "string", Value: "I5 1235U"},
		},
	}
	qs := BuildSimilarQueries(src, SimilarOptions{PriceMargin: 0.5})
	if len(qs) < 2 {
		t.Fatalf("expected >= 2 queries, got %+v", qs)
	}
	if qs[0].PriceFrom == nil || *qs[0].PriceFrom != 250 || qs[0].PriceTo == nil || *qs[0].PriceTo != 750 {
		t.Errorf("price window = %v..%v", qs[0].PriceFrom, qs[0].PriceTo)
	}

	exact := Ad{ID: 10, Title: `Lenovo ThinkPad L14 Gen3 i5 1235U 14"`, BrandID: 986, BrandName: "Lenovo", Price: 520, State: "used"}
	exactDet := &ListingDetail{ID: 10, Attributes: []Attribute{
		{Code: "display-incha", Type: "string", Value: "14"},
		{Code: "ram", Type: "string", Value: "8 GB"},
		{Code: "model-procesora", Type: "string", Value: "i5-1235U"},
	}}
	far := Ad{ID: 11, Title: "HP Gaming 17.3 i7", BrandID: 200, BrandName: "HP", Price: 1800, State: "new"}
	if s1, s2 := ScoreSimilarity(src, exact, exactDet), ScoreSimilarity(src, far, nil); s1 <= s2 {
		t.Errorf("expected exact match (%v) > far match (%v)", s1, s2)
	}
}

func TestDeliveryAndRegexFilters(t *testing.T) {
	if (ListingDetail{}).HasDelivery() {
		t.Error("empty detail should not have delivery")
	}
	if (ListingDetail{Shipping: "none"}).HasDelivery() {
		t.Error("shipping=none should not have delivery")
	}
	if !(ListingDetail{Shipping: "pik"}).HasDelivery() {
		t.Error("shipping=pik should have delivery")
	}
	if !(ListingDetail{FreeDelivery: true}).HasDelivery() {
		t.Error("free_delivery=true should have delivery")
	}
	if !(ListingDetail{User: User{DeliveryEnabled: true}}).HasDelivery() {
		t.Error("user.delivery_enabled=true should have delivery")
	}

	if err := ValidateTextPattern("/neisprav|dijelov/"); err != nil {
		t.Fatalf("ValidateTextPattern valid: %v", err)
	}
	if err := ValidateTextPattern("/[invalid/"); err == nil {
		t.Fatal("ValidateTextPattern expected error for invalid regex")
	}

	ads := []Ad{
		{ID: 1, Title: "PlayStation 2 slim ispravan"},
		{ID: 2, Title: "PlayStation 2 za dijelove"},
		{ID: 3, Title: "PlayStation 2 čipovan"},
		{ID: 4, Title: "PlayStation 2 bez opreme"},
	}
	details := map[int]*ListingDetail{
		1: {ID: 1, Shipping: "pik", Additional: Additional{Description: "Sve radi, saljem brzom postom"}},
		2: {ID: 2, Shipping: "pik", Additional: Additional{Description: "Ne radi laser"}},
		3: {ID: 3, User: User{DeliveryEnabled: true}, Additional: Additional{Description: "Čipovan, ali PRODATO"}},
		4: {ID: 4, Additional: Additional{Description: "Samo licno preuzimanje"}},
	}

	got := ApplyFilters(ads, details, ListingFilters{
		Delivery:     true,
		ExcludeTitle: []string{"/neisprav|dijelov/"},
		DescExcludes: []string{"re:prodato|ne radi"},
		DescContains: []string{"/saljem|čipovan/"},
	})
	if len(got.Ads) != 1 || got.Ads[0].ID != 1 {
		t.Fatalf("filtered ads = %+v, want only ID 1", got.Ads)
	}
}

func TestTitleContainsFilter(t *testing.T) {
	ads := []Ad{
		{ID: 1, Title: "Lenovo ThinkPad L14 Gen 3 i5-1235U", Status: "active", Available: true},
		{ID: 2, Title: "HP EliteBook 845 G8 Ryzen 5 5650U", Status: "active", Available: true},
		{ID: 3, Title: "Dell Latitude 5400 i5-8365U", Status: "active", Available: true},
	}
	got := ApplyFilters(ads, nil, ListingFilters{
		TitleContains: []string{"/1235u|5650u/"},
	})
	if len(got.Ads) != 2 || got.Ads[0].ID != 1 || got.Ads[1].ID != 2 {
		t.Fatalf("filtered ads = %+v, want IDs 1 and 2", got.Ads)
	}
}

func TestDiscountNoisePriceStatsAndCategory(t *testing.T) {
	orig1, orig2 := 500.0, 400.0
	ads := []Ad{
		{ID: 1, Title: "Lenovo ThinkPad L490", CategoryID: 39, CategoryName: "Laptopi", Price: 350, HasDiscount: true, OriginalPrice: &orig1, Status: "active", Available: true},
		{ID: 2, Title: "Rolex Sat Replika", CategoryID: 244, Price: 100, HasDiscount: true, OriginalPrice: &orig2, Status: "active", Available: true},
		{ID: 3, Title: "iPhone 13 za dijelove neispravan", CategoryID: 31, Price: 150, Status: "active", Available: true},
		{ID: 4, Title: "Honor Magic5 Lite", CategoryID: 31, Price: 450, HasDiscount: false, Status: "active", Available: true},
	}

	got := ApplyFilters(ads, nil, ListingFilters{
		OnlyDiscounted: true,
		MinDiscount:    25,
		ExcludeNoise:   true,
	})
	if len(got.Ads) != 1 || got.Ads[0].ID != 1 {
		t.Fatalf("filtered ads = %+v, want only ID 1", got.Ads)
	}

	SortAds(ads, SortByDiscount, SortOrderDesc)
	if ads[0].ID != 2 || ads[1].ID != 1 {
		t.Fatalf("sorted by discount desc = [%d, %d], want [2, 1]", ads[0].ID, ads[1].ID)
	}

	ps := ComputePriceStats(ads)
	if ps == nil || ps.Count != 4 || ps.Min != 100 || ps.Max != 450 || ps.Median != 250 || ps.Mean != 262.5 {
		t.Fatalf("price stats = %+v", ps)
	}

	item := NewSearchItem(ads[1], nil)
	if item.Category == nil || item.Category.ID != 39 || item.Category.Name != "Laptopi" {
		t.Fatalf("item.Category = %+v", item.Category)
	}

	if q := ExtractDealBenchmarkQuery("APPLE mobitel iPhone 13 Pro Max 128GB Gold ***KAO NOV***", ""); q != "APPLE iPhone 13" {
		t.Fatalf("ExtractDealBenchmarkQuery = %q", q)
	}
	if q := ExtractDealBenchmarkQuery("Gigabyte gaming monitor 27\" GS27QA FAST IPS 2K QHD 180Hz 1ms", ""); q != "Gigabyte 27 GS27QA" {
		t.Fatalf("ExtractDealBenchmarkQuery monitor = %q", q)
	}
	if q := ExtractDealBenchmarkQuery("Akumulatorski štapni usisivač Xiaomi G20 Lite 18.000Pa usisivač", "Xiaomi"); q != "Xiaomi G20 Lite" {
		t.Fatalf("ExtractDealBenchmarkQuery vacuum = %q", q)
	}
	if q := ExtractDealBenchmarkQuery("Stapni usisivac Xiaomi Vacuum Cleaner G20 Lite", "Xiaomi"); q != "Xiaomi G20 Lite" {
		t.Fatalf("ExtractDealBenchmarkQuery vacuum cleaner = %q", q)
	}
	if q := ExtractDealBenchmarkQuery("STAPNI BEZICNI USISIVAC ! AKCIJA! NOVO!USISIVACI", ""); q != "" {
		t.Fatalf("ExtractDealBenchmarkQuery generic vacuum = %q", q)
	}
	if q := ExtractDealBenchmarkQuery("Aku set bušilica Graphite 58G000+punjač i baterija 2Ah 58GE131", "Graphite"); q != "Graphite 58G000 punjač" {
		t.Fatalf("ExtractDealBenchmarkQuery drill = %q", q)
	}
	if q := ExtractDealBenchmarkQuery(`HP 17.3" , i7-6700HQ; 16GB DDR4`, ""); q != "HP i7 6700HQ" {
		t.Fatalf("ExtractDealBenchmarkQuery laptop display size = %q", q)
	}
	if q := ExtractDealBenchmarkQuery(`Lenovo IdeaPad 15,6"FHD Ryzen 5 5500U`, ""); q != "Lenovo IdeaPad Ryzen" {
		t.Fatalf("ExtractDealBenchmarkQuery comma display size = %q", q)
	}
	vehCases := []struct {
		title, brand, want string
	}{
		{"Mercedes-Benz A 160", "Mercedes-Benz", "Mercedes-Benz A 160"},
		{"Mercedes-Benz A 160 2009 god Benzin 70KW 061014594", "Mercedes-Benz", "Mercedes-Benz A 160"},
		{"Mercedes C 200", "Mercedes-Benz", "Mercedes-Benz C 200"},
		{"Audi A3 god 2013 Navigacija", "Audi", "Audi A3"},
		{"Audi A6,Facelift,2.7tdi,140kw,S_line", "Audi", "Audi A6"},
		{"BMW 318 moze zamjena", "BMW", "BMW 318"},
		{"BMW X-Drive", "BMW", ""},
		{"Škoda Octavia RS (optic )", "Škoda", "Škoda Octavia"},
		{"Škoda Octavia RS 2.0 TSI", "Škoda", "Škoda Octavia RS"},
		{"VW Golf 6 1.6 TDI", "Volkswagen", "Volkswagen Golf 6"},
	}
	for _, tc := range vehCases {
		if got := ExtractDealBenchmarkQuery(tc.title, tc.brand); got != tc.want {
			t.Fatalf("ExtractDealBenchmarkQuery(%q, %q) = %q, want %q", tc.title, tc.brand, got, tc.want)
		}
	}

	modelOnlyCases := []struct {
		title, brand, want string
	}{
		{"VW Golf 6 1.6 TDI", "Volkswagen", "Golf 6"},
		{"Golf 6 1.6 TDI", "Volkswagen", "Golf 6"},
		{"Mercedes-Benz A 160 2009 god", "Mercedes-Benz", "A 160"},
		{"BMW e90 e91 318d 105 kw", "BMW", "e90 e91"},
		{"BMW prodajem hitno", "BMW", ""},
		{"Škoda Octavia RS 2.0 TSI", "Škoda", "Octavia RS"},
		{"Stapni usisivac Xiaomi Vacuum Cleaner G20 Lite", "Xiaomi", "G20 Lite"},
	}
	for _, tc := range modelOnlyCases {
		if got := ExtractDealModelQuery(tc.title, tc.brand); got != tc.want {
			t.Fatalf("ExtractDealModelQuery(%q, %q) = %q, want %q", tc.title, tc.brand, got, tc.want)
		}
	}
}

func TestBumpedAtPriceBreakdownsAndDescriptionSpecMatching(t *testing.T) {
	ad := Ad{ID: 1, Title: "HP ZBook 15 G4", Date: 1700003600, Available: true}
	cardItem := NewSearchItem(ad, nil)
	if cardItem.BumpedAt == nil || cardItem.RefreshedAt == nil || *cardItem.BumpedAt != *cardItem.RefreshedAt {
		t.Fatalf("expected BumpedAt and RefreshedAt from ad.Date, got bumped=%v refreshed=%v", cardItem.BumpedAt, cardItem.RefreshedAt)
	}
	if cardItem.CreatedAt != nil {
		t.Fatalf("expected CreatedAt nil on unhydrated card without ad.CreatedAt, got %q", *cardItem.CreatedAt)
	}
	if cardItem.DetailsFetched == nil || *cardItem.DetailsFetched {
		t.Fatalf("expected DetailsFetched=false on unhydrated card, got %v", cardItem.DetailsFetched)
	}
	if cardItem.VerifiedActive == nil || *cardItem.VerifiedActive {
		t.Fatalf("expected VerifiedActive=false on unhydrated card, got %v", cardItem.VerifiedActive)
	}

	det := &ListingDetail{
		ID:        1,
		Title:     "HP ZBook 15 G4",
		CreatedAt: 1700000000,
		Date:      1700007200,
		Available: true,
		Additional: Additional{
			UpdatedAt: 1700003600,
		},
	}
	detItem := NewSearchItem(ad, det)
	if detItem.CreatedAt == nil || detItem.UpdatedAt == nil || detItem.BumpedAt == nil {
		t.Fatalf("expected all timestamps populated, got created=%v updated=%v bumped=%v", detItem.CreatedAt, detItem.UpdatedAt, detItem.BumpedAt)
	}
	if *detItem.CreatedAt == *detItem.BumpedAt {
		t.Errorf("expected CreatedAt (%s) != BumpedAt (%s)", *detItem.CreatedAt, *detItem.BumpedAt)
	}

	ads := []Ad{
		{ID: 1, Price: 400, Available: true, UserType: "private"},
		{ID: 2, Price: 500, Available: false, UserType: "private"},
		{ID: 3, Price: 600, Available: true, UserType: "shop"},
		{ID: 4, Price: 800, Available: true, UserType: "shop"},
	}
	ps := ComputePriceStats(ads)
	if ps == nil || ps.P25 != 475 || ps.Median != 550 || ps.P75 != 650 {
		t.Fatalf("price quartiles = %+v", ps)
	}
	if ps.Active == nil || ps.Active.Count != 3 || ps.Sold == nil || ps.Sold.Count != 1 || ps.Sold.Median != 500 {
		t.Fatalf("availability breakdown = active:%+v sold:%+v", ps.Active, ps.Sold)
	}
	if ps.Private == nil || ps.Private.Count != 2 || ps.Private.Median != 450 || ps.Shop == nil || ps.Shop.Count != 2 || ps.Shop.Median != 700 {
		t.Fatalf("seller breakdown = private:%+v shop:%+v", ps.Private, ps.Shop)
	}

	src := ListingDetail{
		ID:         10,
		Title:      "HP ZBook",
		CategoryID: 39,
		Brand:      Ref{ID: 456, Name: "HP"},
		Additional: Additional{Description: "Procesor Intel Core i7-7700HQ, grafika Quadro M1200 4GB"},
		Attributes: []Attribute{{Code: "graficka-karta-model", Type: "string", Value: "Quadro M1200"}},
	}
	qs := BuildSimilarQueries(src, SimilarOptions{})
	joined := ""
	for _, q := range qs {
		joined += " " + q.Keyword
	}
	if !containsFold(joined, "7700HQ") {
		t.Errorf("expected description spec keyword 7700HQ in queries: %+v", qs)
	}

	cand := Ad{ID: 20, Title: "HP ZBook 15", Price: 550, BrandID: 456}
	withSpec := &ListingDetail{ID: 20, Title: "HP ZBook 15", Additional: Additional{Description: "i7-7700HQ Quadro M1200 16GB"}}
	withoutSpec := &ListingDetail{ID: 21, Title: "HP ZBook 15", Additional: Additional{Description: "Intel Celeron"}}
	if s1, s2 := ScoreSimilarity(src, cand, withSpec), ScoreSimilarity(src, cand, withoutSpec); s1 <= s2 {
		t.Errorf("expected description hardware match score (%v) > mismatch (%v)", s1, s2)
	}
}

func containsFold(haystack, needle string) bool {
	return len(needle) > 0 && len(haystack) >= len(needle) &&
		(NormaliseText(haystack) != "" && stringsContains(NormaliseText(haystack), NormaliseText(needle)))
}

func stringsContains(s, sub string) bool {
	return len(sub) == 0 || (len(s) >= len(sub) && indexString(s, sub) >= 0)
}

func indexString(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}

func TestWordBoundaryVehicleNoiseForeignAndBuckets(t *testing.T) {
	if err := ValidateTextPattern("word:rata"); err != nil {
		t.Fatalf("ValidateTextPattern(word:rata): %v", err)
	}
	if err := ValidateTextPattern("word:"); err == nil {
		t.Fatal("expected error for empty word: pattern")
	}

	ads := []Ad{
		{ID: 1, CategoryID: 18, Title: "Opel Corsa 4 vrata", Price: 6000, Available: true, Status: "active"},
		{ID: 2, CategoryID: 18, Title: "Golf 6 rata 200 KM", Price: 6000, Available: true, Status: "active"},
		{ID: 3, CategoryID: 18, Title: "Skoda Fabia stranac", Price: 4000, Available: true, Status: "active"},
		{ID: 4, CategoryID: 18, Title: "BMW E46 nije havarisan", Price: 5000, Available: true, Status: "active"},
		{ID: 5, CategoryID: 18, Title: "Peugeot 307 havarisan", Price: 2000, Available: true, Status: "active"},
	}
	fres := ApplyFilters(ads, nil, ListingFilters{
		Availability:   AvailabilityAvailable,
		ExcludeNoise:   true,
		ExcludeForeign: true,
		ExcludeTitle:   []string{"word:rata"},
	})
	if len(fres.Ads) != 2 || fres.Ads[0].ID != 1 || fres.Ads[1].ID != 4 {
		t.Fatalf("expected IDs [1, 4], got %+v", fres.Ads)
	}

	// Detail-level foreign check (strane-tablice: true).
	det := &ListingDetail{
		ID:         1,
		CategoryID: 18,
		Attributes: []Attribute{{Code: "strane-tablice", Value: true}},
	}
	if !IsForeignVehicle(ads[0], det) {
		t.Fatal("expected strane-tablice=true to be flagged as foreign vehicle")
	}
	detDesc := &ListingDetail{
		ID:         4,
		CategoryID: 18,
		Additional: Additional{Description: "Auto u dobrom stanju, nije udaren, potrebno uraditi carinu"},
	}
	if !IsForeignVehicle(ads[3], detDesc) {
		t.Fatal("expected 'potrebno uraditi carinu' in description to be flagged as foreign")
	}

	// Budget buckets (count & explicit ranges).
	maxBudget := 15000
	buckets, err := ParseBudgetBuckets("3", nil, &maxBudget)
	if err != nil {
		t.Fatalf("ParseBudgetBuckets(3): %v", err)
	}
	if len(buckets) != 3 || buckets[0].Min != 0 || buckets[0].Max != 5000 || buckets[2].Max != 15000 {
		t.Fatalf("unexpected auto buckets: %+v", buckets)
	}

	deals := []DealItem{
		{SearchItem: SearchItem{ID: 1, Price: PriceInfo{Amount: 3000}}, VsMarketPct: 20},
		{SearchItem: SearchItem{ID: 2, Price: PriceInfo{Amount: 4500}}, VsMarketPct: 35},
		{SearchItem: SearchItem{ID: 3, Price: PriceInfo{Amount: 7000}}, VsMarketPct: 25},
		{SearchItem: SearchItem{ID: 4, Price: PriceInfo{Amount: 13000}}, VsMarketPct: 40},
	}
	selected := SelectBucketDeals(deals, buckets, 1)
	if len(selected) != 3 || selected[0].ID != 2 || selected[1].ID != 3 || selected[2].ID != 4 {
		t.Fatalf("SelectBucketDeals = %+v, want IDs [2, 3, 4]", selected)
	}
	if selected[0].BudgetRange != "0-5000 KM" || selected[2].BudgetRange != "10001-15000 KM" {
		t.Fatalf("unexpected BudgetRange labels: %q, %q", selected[0].BudgetRange, selected[2].BudgetRange)
	}
}

func TestExactNumberAttrFuelHPAndModelHydration(t *testing.T) {
	set := AttributeSet{CategoryID: 18, Descriptors: []AttributeDescriptor{
		{ID: 1144, Code: "kubikaza", Name: "Kubikaža", Type: "number", Filterable: true},
		{ID: 7, Code: "gorivo", Name: "Gorivo", Type: "enum", Filterable: true, Values: []string{"Dizel", "Benzin", "Hibrid", "Mild Hibrid", "Plug in Hibrid"}},
	}}

	f, err := ResolveAttributeSpec(set, "kubikaza:1.5")
	if err != nil {
		t.Fatalf("ResolveAttributeSpec(kubikaza:1.5): %v", err)
	}
	if got := f.Encode(); got != "1144(1.5-1.5)" {
		t.Fatalf("kubikaza encode = %q, want 1144(1.5-1.5)", got)
	}
	if !f.MatchDetail(&ListingDetail{Attributes: []Attribute{{Code: "kubikaza", Type: "number", Value: 1.5}}}) {
		t.Fatalf("expected kubikaza:1.5 to match detail 1.5")
	}

	if got := CanonicalFuelList("benzin, mhev | phev"); got != "Benzin,Mild Hibrid,Plug in Hibrid" {
		t.Fatalf("CanonicalFuelList = %q", got)
	}
	if !MatchAnyFuel("Mild Hibrid", "benzin,mhev") {
		t.Fatalf("expected Mild Hibrid to match benzin,mhev")
	}
	if MatchAnyFuel("Dizel", "benzin,mhev") {
		t.Fatalf("did not expect Dizel to match benzin,mhev")
	}

	if kw := HPToKW(150); kw != 110 {
		t.Fatalf("HPToKW(150) = %d, want 110", kw)
	}
	minHP, maxHP := 150, 150
	minKW, maxKW := ResolvePowerBounds(nil, nil, &minHP, &maxHP)
	if minKW == nil || *minKW != 110 || maxKW == nil || *maxKW != 110 {
		t.Fatalf("ResolvePowerBounds(150 HP) = (%v, %v), want (110, 110)", minKW, maxKW)
	}

	ad := Ad{ID: 100, Title: "Škoda Octavia", ModelName: "Octavia", Available: true}
	det := &ListingDetail{
		ID:         100,
		Title:      "Škoda Octavia",
		Model:      Ref{ID: 1450, Name: "Octavia"},
		Attributes: []Attribute{{Code: "konjskih-snaga", Type: "number", Value: 150}},
	}
	item := NewSearchItem(ad, det)
	if item.Model == nil || item.Model.ID != 1450 {
		t.Fatalf("expected hydrated model ID 1450, got %+v", item.Model)
	}
	if item.PowerKW == nil || *item.PowerKW != 110 {
		t.Fatalf("expected fallback PowerKW 110 from konjskih-snaga 150, got %v", item.PowerKW)
	}
}

func TestTriStateAttributesBoolNumericAndApplyAttributeSet(t *testing.T) {
	set := AttributeSetFor(39, []CategoryAttribute{
		{ID: 274, Name: "bluetooth", DisplayName: "Bluetooth", InputType: "checkbox", Type: "bool"},
		{ID: 2465, Name: "ssd", DisplayName: "SSD", InputType: "checkbox", Type: "bool"},
		{ID: 5201, Name: "broj-usb-portova", DisplayName: "Broj USB portova", InputType: "select", Options: []string{"1", "2", "3"}},
		{ID: 4784, Name: "ssd-kapacitet-gb", DisplayName: "SSD kapacitet (GB)", InputType: "text-range", Type: "number"},
	})
	d := ListingDetail{
		CategoryID: 39,
		Attributes: []Attribute{
			{ID: 274, Code: "bluetooth", Type: "string", Value: "1"},
			{ID: 2465, Code: "ssd", Type: "string", Value: "0"},
			{ID: 5201, Code: "broj-usb-portova", Type: "string", Value: "1"},
			{ID: 4784, Code: "ssd-kapacitet-gb", Type: "string", Value: "512"},
		},
	}
	d.ApplyAttributeSet(set)
	got := d.TriStateAttributes()
	if got["bluetooth"] != true {
		t.Errorf("bluetooth = %#v, want true", got["bluetooth"])
	}
	if got["ssd"] != nil {
		t.Errorf("ssd = %#v, want nil", got["ssd"])
	}
	if got["broj-usb-portova"] != "1" {
		t.Errorf("broj-usb-portova = %#v, want \"1\"", got["broj-usb-portova"])
	}
	if got["ssd-kapacitet-gb"] != float64(512) {
		t.Errorf("ssd-kapacitet-gb = %#v, want 512", got["ssd-kapacitet-gb"])
	}
}

func TestExcludeNoiseDetailGeneralCategory(t *testing.T) {
	ads := []Ad{
		{ID: 1, CategoryID: 39, Title: "Lenovo Legion 5 PRO", Price: 500, Available: true, Status: "active"},
		{ID: 2, CategoryID: 39, Title: "Dell Latitude 5430", Price: 750, Available: true, Status: "active"},
		{ID: 3, CategoryID: 39, Title: "HP EliteBook 845 G8", Price: 620, Available: true, Status: "active"},
	}
	details := map[int]*ListingDetail{
		1: {ID: 1, CategoryID: 39, Available: true, Additional: Additional{Description: "Nisam uspio da ga upalim nakon gasenja."}},
		2: {ID: 2, CategoryID: 39, Available: true, Additional: Additional{Description: "Potpuno ispravan. Ne radimo zamjene ni otkup."}},
		3: {ID: 3, CategoryID: 39, Available: true, Additional: Additional{Description: "Pukao ekran u uglu, prodaje se za dijelove."}},
	}
	fres := ApplyFilters(ads, details, ListingFilters{ExcludeNoise: true})
	if len(fres.Ads) != 1 || fres.Ads[0].ID != 2 {
		t.Fatalf("expected only ID 2 (clean listing with 'Ne radimo zamjene'), got %+v", fres.Ads)
	}
}

func TestExcludeNoiseLaptopAccessoriesAndTablets(t *testing.T) {
	ads := []Ad{
		{ID: 1, CategoryID: 39, Title: "didakta.ba Docking HP Thunderbolt 4 Ultra 180W G6 9X481UT", Price: 578, Available: true, Status: "active"},
		{ID: 2, CategoryID: 39, Title: "didakta.ba LENOVO ThinkPad USB C Dock", Price: 503, Available: true, Status: "active"},
		{ID: 3, CategoryID: 39, Title: "10.1 ANDROID TABLET + TASTATURA I MIŠ | NOV", Price: 179, Available: true, Status: "active"},
		{ID: 4, CategoryID: 39, Title: "Lenovo ThinkPad T14 i5-1135G7 16GB + Docking station", Price: 590, Available: true, Status: "active"},
		{ID: 5, CategoryID: 39, Title: "Laptop Dell Latitude 5401 sa dockom", Price: 540, Available: true, Status: "active"},
	}
	fres := ApplyFilters(ads, nil, ListingFilters{ExcludeNoise: true})
	if len(fres.Ads) != 2 || fres.Ads[0].ID != 4 || fres.Ads[1].ID != 5 {
		t.Fatalf("expected only real laptops (IDs 4, 5), got %+v", fres.Ads)
	}
}

func TestAvailableTrueWithInactiveStatusIsUnavailable(t *testing.T) {
	statuses := []string{"inactive", "finished", "expired", "hidden", "sold"}
	ads := []Ad{
		{ID: 1, CategoryID: 18, Title: "Active Car", Price: 12000, Available: true, Status: "active"},
	}
	for i, st := range statuses {
		ad := Ad{
			ID:         10 + i,
			CategoryID: 18,
			Title:      "Stale " + st,
			Price:      12500,
			Available:  true,
			Status:     st,
		}
		if ad.IsAvailable() {
			t.Errorf("Ad{Available: true, Status: %q}.IsAvailable() = true, want false", st)
		}
		det := ListingDetail{
			ID:         ad.ID,
			CategoryID: 18,
			Title:      ad.Title,
			Price:      ad.Price,
			Available:  true,
			Status:     st,
		}
		if det.IsAvailable() {
			t.Errorf("ListingDetail{Available: true, Status: %q}.IsAvailable() = true, want false", st)
		}
		if doc := NewDetailDoc(det); doc.Available {
			t.Errorf("NewDetailDoc(%q).Available = true, want false", st)
		}
		if item := NewSearchItem(ad, &det); item.Available || item.Status != st {
			t.Errorf("NewSearchItem(%q) = {Available:%v, Status:%q}, want {false, %q}", st, item.Available, item.Status, st)
		}
		ads = append(ads, ad)
	}

	// Default AvailabilityAvailable excludes every non-active status even when Available==true.
	availRes := ApplyFilters(ads, nil, ListingFilters{Availability: AvailabilityAvailable})
	if len(availRes.Ads) != 1 || availRes.Ads[0].ID != 1 {
		t.Fatalf("AvailabilityAvailable kept %+v, want only ID 1", availRes.Ads)
	}

	// AvailabilityAll keeps all of them, and NewSearchItem emits available: false for non-active ones.
	allRes := ApplyFilters(ads, nil, ListingFilters{Availability: AvailabilityAll})
	if len(allRes.Ads) != 1+len(statuses) {
		t.Fatalf("AvailabilityAll kept %d, want %d", len(allRes.Ads), 1+len(statuses))
	}
	for _, ad := range allRes.Ads[1:] {
		if item := NewSearchItem(ad, nil); item.Available {
			t.Errorf("NewSearchItem for %+v had Available=true, want false", ad)
		}
	}

	// AvailabilitySold captures non-active listings even when raw Available==true.
	soldRes := ApplyFilters(ads, nil, ListingFilters{Availability: AvailabilitySold})
	if len(soldRes.Ads) != len(statuses) {
		t.Fatalf("AvailabilitySold kept %d, want %d", len(soldRes.Ads), len(statuses))
	}

	// Post-detail hydration also excludes listings whose detail flips status to inactive.
	cardAds := []Ad{
		{ID: 78811920, CategoryID: 18, Title: "Mercedes-Benz B 180", Price: 12500, Available: true, Status: "active"},
	}
	details := map[int]*ListingDetail{
		78811920: {ID: 78811920, CategoryID: 18, Title: "Mercedes-Benz B 180", Price: 12500, Available: true, Status: "inactive"},
	}
	hydrated := ApplyFilters(cardAds, details, ListingFilters{Availability: AvailabilityAvailable})
	if len(hydrated.Ads) != 0 {
		t.Fatalf("expected hydrated inactive listing to be excluded, got %+v", hydrated.Ads)
	}
}

func TestExpandedVehicleNoiseAndNegations(t *testing.T) {
	noiseTitles := []string{
		"Mazda CX-5 dizel 4x4 motor neispravan",
		"Ford Focus 2012 (kvar na racunaru mjenjaca)",
		"Golf 6 1.6 TDI neispravna turbina",
		"Passat B7 neispravno vozilo",
		"Audi A4 motor u kvaru",
		"Skoda Octavia za dijelove",
		"Opel Astra za delove",
		"Renault Megane havarisano",
		"BMW 320d lupano zadnje krilo",
		"Peugeot 308 oštećen motor",
		"Seat Leon ostecen mjenjac",
		"VW Touran ne pali",
		"Ford Mondeo ne vozi",
		"BMW F30 pukao lanac",
		"VW Golf Plus mehatronika ima problem",
		"Audi A6 problem sa mjenjacem",
		"Mercedes B180 mjenjač ne radi",
	}
	for _, title := range noiseTitles {
		if !IsNoiseTitle(title) {
			t.Errorf("IsNoiseTitle(%q) = false, want true", title)
		}
		res := ApplyFilters([]Ad{{ID: 1, CategoryID: 18, Title: title, Price: 5000, Available: true, Status: "active"}}, nil, ListingFilters{ExcludeNoise: true})
		if len(res.Ads) != 0 {
			t.Errorf("ApplyFilters(ExcludeNoise) kept title %q, want excluded", title)
		}
	}

	cleanTitles := []string{
		"VW Golf 7 auto je bez kvarova",
		"Audi A4 nikada nije imao kvarova",
		"BMW E46 nije udaren",
		"Mercedes C220 nije lupan",
		"Škoda Octavia nije u kvaru",
		"Passat B8 nije bio udaren ni lupan",
		"Peugeot 3008 bez ikakvih kvarova",
		"Toyota Corolla neoštećeno vozilo",
		"Stan u mirnom kvartu",
		"Kvarcni sat Casio",
		"Laptop Dell, ne radimo zamjene",
	}
	for _, title := range cleanTitles {
		if IsNoiseTitle(title) {
			t.Errorf("IsNoiseTitle(%q) = true, want false", title)
		}
		res := ApplyFilters([]Ad{{ID: 1, CategoryID: 18, Title: title, Price: 15000, Available: true, Status: "active"}}, nil, ListingFilters{ExcludeNoise: true})
		if len(res.Ads) != 1 {
			t.Errorf("ApplyFilters(ExcludeNoise) excluded clean title %q, want kept", title)
		}
	}

	// Hydrated description noise & negations (with and without Bosnian diacritics).
	descCases := []struct {
		name     string
		desc     string
		wantKeep bool
	}{
		{name: "mehatronika problem", desc: "Auto očuvano. Mehatronika ima problem u trecoj brzini.", wantKeep: false},
		{name: "ostecenom diacritic", desc: "Toyota RAV4 kupljena sa oštećenom bregastom ... odjavljena", wantKeep: false},
		{name: "ostecenom ascii", desc: "Kupljena sa ostecenom bregastom osovinom.", wantKeep: false},
		{name: "kvar in parens", desc: "Uvezen, (kvar na mjenjaču), cijena fiksna.", wantKeep: false},
		{name: "neispravan in desc", desc: "Motor neispravan, ostalo sve uredno.", wantKeep: false},
		{name: "pukao lanac", desc: "Auto je top, pukao lanac u voznji.", wantKeep: false},
		{name: "bez kvarova", desc: "Auto je bez kvarova i bez ulaganja.", wantKeep: true},
		{name: "nikada nije imao kvarova", desc: "Auto u vlasništvu 5 godina, nikada nije imao kvarova.", wantKeep: true},
		{name: "nije udaren ni lupan", desc: "Vozilo nije udaren ni lupan, redovno održavano.", wantKeep: true},
		{name: "sitna ostecenja", desc: "Uredno stanje, sitna oštećenja od gradske vožnje, bez većih oštećenja.", wantKeep: true},
		{name: "nije u kvaru", desc: "Motor radi mirno, nije u kvaru.", wantKeep: true},
		{name: "clause boundary", desc: "Auto nije udaren, ali je mjenjač neispravan.", wantKeep: false},
	}
	for i, tc := range descCases {
		id := 100 + i
		ads := []Ad{{ID: id, CategoryID: 18, Title: "VW Golf 7 2.0 TDI", Price: 14000, Available: true, Status: "active"}}
		details := map[int]*ListingDetail{
			id: {ID: id, CategoryID: 18, Available: true, Status: "active", Additional: Additional{Description: tc.desc}},
		}
		res := ApplyFilters(ads, details, ListingFilters{ExcludeNoise: true})
		gotKeep := len(res.Ads) == 1
		if gotKeep != tc.wantKeep {
			t.Errorf("%s (%q): gotKeep=%v, want %v", tc.name, tc.desc, gotKeep, tc.wantKeep)
		}
	}
}

func TestExpandedForeignVehicleDetectionAndNegations(t *testing.T) {
	cases := []struct {
		name        string
		title       string
		desc        string
		wantForeign bool
	}{
		{
			name:        "description nije ocarinjeno with emoji",
			title:       "Opel Astra K 1.6 CDTI",
			desc:        "⚠️ Vozilo trenutno nije ocarinjeno.",
			wantForeign: true,
		},
		{
			name:        "description nije ocarinjen",
			title:       "Golf 7",
			desc:        "Auto tek dovezeno, nije ocarinjen.",
			wantForeign: true,
		},
		{
			name:        "description nije ocarinjena",
			title:       "Škoda Fabia",
			desc:        "Škoda nije ocarinjena, moguće po dogovoru.",
			wantForeign: true,
		},
		{
			name:        "description na stranim tablama",
			title:       "Audi A4 B9",
			desc:        "Vozilo na stranim tablama, nalazi se u Sarajevu.",
			wantForeign: true,
		},
		{
			name:        "description bez carine",
			title:       "Passat B8",
			desc:        "Cijena je bez carine.",
			wantForeign: true,
		},
		{
			name:        "description za dijelove bez papira",
			title:       "BMW E90",
			desc:        "Prodaje se za dijelove bez papira.",
			wantForeign: true,
		},
		{
			name:        "description nije registrovan u bih",
			title:       "Renault Clio",
			desc:        "Auto nije registrovan u BiH.",
			wantForeign: true,
		},
		{
			name:        "sve placeno do registracije and ocarinjen",
			title:       "Opel Astra K",
			desc:        "Vozilo ocarinjeno, sve plaćeno do registracije.",
			wantForeign: false,
		},
		{
			name:        "nije stranac ocarinjen sve placeno",
			title:       "VW Passat B8",
			desc:        "Auto nije stranac, ocarinjen, sve placeno do registracije.",
			wantForeign: false,
		},
		{
			name:        "nije registrovan u bih but sve placeno do registracije",
			title:       "Peugeot 308",
			desc:        "Tek uvezen, nije registrovan u BiH, sve plaćeno do registracije.",
			wantForeign: false,
		},
		{
			name:        "nije na stranim tablama",
			title:       "Ford Focus",
			desc:        "Vozilo nije na stranim tablama, domaće table.",
			wantForeign: false,
		},
	}

	for i, tc := range cases {
		ad := Ad{ID: 200 + i, CategoryID: 18, Title: tc.title, Price: 12000, Available: true, Status: "active"}
		det := &ListingDetail{ID: ad.ID, CategoryID: 18, Available: true, Status: "active", Additional: Additional{Description: tc.desc}}
		if got := IsForeignVehicle(ad, det); got != tc.wantForeign {
			t.Errorf("%s: IsForeignVehicle() = %v, want %v", tc.name, got, tc.wantForeign)
		}
		res := ApplyFilters([]Ad{ad}, map[int]*ListingDetail{ad.ID: det}, ListingFilters{ExcludeForeign: true})
		gotKept := len(res.Ads) == 1
		if gotKept == tc.wantForeign {
			t.Errorf("%s: ApplyFilters(ExcludeForeign) kept=%v, want %v", tc.name, gotKept, !tc.wantForeign)
		}
	}
}

func TestNewSearchItemCityHandling(t *testing.T) {
	// Empty city produces nil City so JSON emits null.
	empty := NewSearchItem(Ad{ID: 1, Title: "No city"}, &ListingDetail{
		ID:     1,
		Cities: []City{{}},
	})
	if empty.City != nil {
		t.Fatalf("expected nil City for zero-value city, got %+v", empty.City)
	}

	// Canton-only ad populates City with Canton.
	cantonOnly := NewSearchItem(Ad{ID: 2, Title: "Canton only", CantonID: 9, CantonName: "Kanton Sarajevo"}, nil)
	if cantonOnly.City == nil || cantonOnly.City.Canton != "Kanton Sarajevo" || cantonOnly.City.Name != "" {
		t.Fatalf("unexpected canton-only City: %+v", cantonOnly.City)
	}

	// Hydrating detail preserves resolved Canton name when MainCity matches.
	hydrated := NewSearchItem(
		Ad{ID: 3, Title: "Hydrated", CityID: 120, CityName: "Tuzla", CantonID: 3, CantonName: "Tuzlanski kanton"},
		&ListingDetail{ID: 3, Cities: []City{{ID: 120, Name: "Tuzla", CantonID: 3}}},
	)
	if hydrated.City == nil || hydrated.City.Name != "Tuzla" || hydrated.City.Canton != "Tuzlanski kanton" {
		t.Fatalf("expected hydrated City to preserve canton name, got %+v", hydrated.City)
	}
}

func TestApplyFiltersExcludeBrandAndModel(t *testing.T) {
	ads := []Ad{
		{ID: 1, Title: "2014 automatik full oprema", BrandID: 55, Status: "active", Available: true},
		{ID: 2, Title: "Prodajem auto hitno", BrandID: 99, BrandName: "Škoda", Status: "active", Available: true},
		{ID: 3, Title: "Smart ForTwo 2015 automatik", BrandID: 0, BrandName: "", Status: "active", Available: true},
		{ID: 4, Title: "Smartwatch Apple Ultra", BrandID: 0, BrandName: "", Status: "active", Available: true},
		{ID: 5, Title: "Audi A4 smart key", BrandID: 9, BrandName: "Audi", Status: "active", Available: true},
		{ID: 6, Title: "Audi A6 2.0 TDI", BrandID: 9, BrandName: "", Status: "active", Available: true},
	}
	res := ApplyFilters(ads, nil, ListingFilters{
		ExcludeBrandIDs: []int{55},
		ExcludeBrands:   []string{"Smart", "skoda"},
	})
	if !res.Verified["exclude_brand"] {
		t.Errorf("expected verified[exclude_brand] = true")
	}
	var keptIDs []int
	for _, a := range res.Ads {
		keptIDs = append(keptIDs, a.ID)
	}
	// 1 excluded by BrandID=55 despite generic title;
	// 2 excluded by BrandName="Škoda" matching "skoda" (diacritic + case insensitivity);
	// 3 excluded by title word-boundary fallback when brand metadata is missing;
	// 4 kept ("Smartwatch" does not match word boundary "smart");
	// 5 kept ("Audi" BrandName present -> no title fallback on "smart key");
	// 6 kept (BrandID=9 checked against resolved IDs -> no title fallback).
	if len(keptIDs) != 3 || keptIDs[0] != 4 || keptIDs[1] != 5 || keptIDs[2] != 6 {
		t.Fatalf("ExcludeBrands kept IDs = %v, want [4 5 6]", keptIDs)
	}

	// Brand ID passed via ExcludeBrands string slice (without ExcludeBrandIDs).
	resIDStr := ApplyFilters([]Ad{
		{ID: 10, Title: "2014 automatik", BrandID: 55},
		{ID: 11, Title: "2014 automatik 55 kW", BrandID: 9},
	}, nil, ListingFilters{ExcludeBrands: []string{"55"}})
	if len(resIDStr.Ads) != 1 || resIDStr.Ads[0].ID != 11 {
		t.Fatalf("ExcludeBrands numeric ID string kept = %+v, want [11]", resIDStr.Ads)
	}

	// Model exclusions: ID match, hydrated detail Brand/Model match, diacritic/case insensitivity, and title fallback.
	modelAds := []Ad{
		{ID: 20, Title: "Auto bez modela u naslovu", ModelID: 1599, Status: "active", Available: true},
		{ID: 21, Title: "Peugeot 3008 1.6 HDi", Status: "active", Available: true},
		{ID: 22, Title: "Peugeot 308 1.6 HDi", Status: "active", Available: true},
		{ID: 23, Title: "Smart ForTwo 1.0", Status: "active", Available: true},
		{ID: 24, Title: "Gradski auto", Status: "active", Available: true},
		{ID: 25, Title: "Peugeot 208 zamjena za 3008", Status: "active", Available: true},
	}
	modelDetails := map[int]*ListingDetail{
		24: {ID: 24, ModelID: 777, Model: Ref{ID: 777, Name: "ForTwo"}, Brand: Ref{ID: 55, Name: "Smart"}, Status: "active", Available: true},
		25: {ID: 25, ModelID: 888, Model: Ref{ID: 888, Name: "208"}, Brand: Ref{ID: 23, Name: "Peugeot"}, Status: "active", Available: true},
	}
	resModel := ApplyFilters(modelAds, modelDetails, ListingFilters{
		ExcludeModelIDs: []int{1599},
		ExcludeModels:   []string{"fortwo", "3008"},
	})
	if !resModel.Verified["exclude_model"] {
		t.Errorf("expected verified[exclude_model] = true")
	}
	var keptModelIDs []int
	for _, a := range resModel.Ads {
		keptModelIDs = append(keptModelIDs, a.ID)
	}
	// 20 excluded by ModelID=1599;
	// 21 excluded by title fallback "3008";
	// 22 kept ("308" != "3008");
	// 23 excluded by title fallback "ForTwo" (case-insensitive);
	// 24 excluded by hydrated d.Model.Name="ForTwo";
	// 25 kept (hydrated d.Model.Name="208" -> no title fallback on "zamjena za 3008").
	if len(keptModelIDs) != 2 || keptModelIDs[0] != 22 || keptModelIDs[1] != 25 {
		t.Fatalf("ExcludeModels kept IDs = %v, want [22 25]", keptModelIDs)
	}
}

func TestExcludeNoisePhoneListingsAndNegations(t *testing.T) {
	titleCases := []struct {
		title    string
		wantKeep bool
	}{
		{title: "IPHONE 14 PRO MAX 128GB ZAKLJUČAN NA RATE", wantKeep: false},
		{title: "iPhone 13 iCloud locked 128GB", wantKeep: false},
		{title: "iPhone 14 128GB nije zaključan, otključan na sve mreže", wantKeep: true},
	}
	for _, tc := range titleCases {
		res := ApplyFilters([]Ad{{ID: 1, CategoryID: 31, Title: tc.title, Price: 499, Available: true, Status: "active"}}, nil, ListingFilters{ExcludeNoise: true})
		if gotKeep := len(res.Ads) == 1; gotKeep != tc.wantKeep {
			t.Errorf("title %q: gotKeep=%v, want %v", tc.title, gotKeep, tc.wantKeep)
		}
	}

	descCases := []struct {
		name     string
		desc     string
		wantKeep bool
	}{
		{name: "black spot", desc: "Galaxy s24 dobro očuvan. Ima u donjem lijevom ćošku crnu tačku.", wantKeep: false},
		{name: "cracked glass", desc: "Napuklo zadnje staklo, napuklo prednje staklo, displej radi.", wantKeep: false},
		{name: "shattered rear glass", desc: "Zadnje staklo razbijeno, ostalo ispravno.", wantKeep: false},
		{name: "broken ultrawide", desc: "Mjenjana kamera ne radi na 0.5 ostalo sve ispravno.", wantKeep: false},
		{name: "broken face id", desc: "Sve radi osim Face ID ne radi.", wantKeep: false},
		{name: "negated razbijeno", desc: "Mobitel kao nov, ima zaštitno staklo, nije ništa razbijeno, sve ispravno.", wantKeep: true},
		{name: "clean phone", desc: "Telefon u perfektnom stanju, bez tragova oštećenja, sve radi.", wantKeep: true},
	}
	for i, tc := range descCases {
		id := 500 + i
		ads := []Ad{{ID: id, CategoryID: 31, Title: "Samsung Galaxy S24", Price: 500, Available: true, Status: "active"}}
		details := map[int]*ListingDetail{
			id: {ID: id, CategoryID: 31, Available: true, Status: "active", Additional: Additional{Description: tc.desc}},
		}
		res := ApplyFilters(ads, details, ListingFilters{ExcludeNoise: true})
		if gotKeep := len(res.Ads) == 1; gotKeep != tc.wantKeep {
			t.Errorf("%s (%q): gotKeep=%v, want %v", tc.name, tc.desc, gotKeep, tc.wantKeep)
		}
	}
}

func TestPriceFromAdEURDisplayPrice(t *testing.T) {
	// 500 EUR * 1.95583 = 977.915 KM -> should confirm without mismatch warning.
	p1 := PriceFromAd(Ad{ID: 1, Price: 978, DisplayPrice: "500 EUR", ShowPrice: true})
	if p1.Confirmed == nil || !*p1.Confirmed || p1.Warning != "" {
		t.Fatalf("expected 500 EUR / 978 KM to confirm cleanly, got confirmed=%v warning=%q", p1.Confirmed, p1.Warning)
	}
	p2 := PriceFromAd(Ad{ID: 2, Price: 2347, DisplayPrice: "1.200 €", ShowPrice: true})
	if p2.Confirmed == nil || !*p2.Confirmed || p2.Warning != "" {
		t.Fatalf("expected 1.200 € / 2347 KM to confirm cleanly, got confirmed=%v warning=%q", p2.Confirmed, p2.Warning)
	}
	// Real mismatch: 500 EUR (~978 KM) vs numeric 500 KM should still warn.
	p3 := PriceFromAd(Ad{ID: 3, Price: 500, DisplayPrice: "500 EUR", ShowPrice: true})
	if p3.Confirmed == nil || *p3.Confirmed || p3.Warning == "" {
		t.Fatalf("expected 500 EUR / 500 KM to flag mismatch warning, got confirmed=%v warning=%q", p3.Confirmed, p3.Warning)
	}
}

func TestIsSponsoredExcludeSponsoredAndSellerPhoneVerified(t *testing.T) {
	ads := []Ad{
		{ID: 1, Title: "Sponsored Laptop", Price: 400, Sponsored: 1, Available: true, Status: "active"},
		{ID: 2, Title: "Organic Laptop", Price: 350, Sponsored: 0, Available: true, Status: "active"},
	}
	if item := NewSearchItem(ads[0], nil); !item.IsSponsored {
		t.Fatalf("expected IsSponsored=true for Sponsored=1")
	}
	if item := NewSearchItem(ads[1], nil); item.IsSponsored {
		t.Fatalf("expected IsSponsored=false for Sponsored=0")
	}

	pre := ApplyPreDetailFilters(ads, ListingFilters{ExcludeSponsored: true})
	if len(pre.Ads) != 1 || pre.Ads[0].ID != 2 {
		t.Fatalf("ApplyPreDetailFilters(ExcludeSponsored) kept %+v, want only ID 2", pre.Ads)
	}

	det := ListingDetail{
		ID:        2,
		Title:     "Organic Laptop",
		Price:     350,
		Status:    "active",
		Available: true,
		User:      User{ID: 99, Username: "servis_ba", Type: "private", PhoneVerified: true},
	}
	doc := NewDetailDoc(det)
	if doc.Seller.PhoneVerified == nil || !*doc.Seller.PhoneVerified {
		t.Fatalf("expected DetailDoc.Seller.PhoneVerified=true, got %v", doc.Seller.PhoneVerified)
	}
	item := NewSearchItem(ads[1], &det)
	if item.Seller.PhoneVerified == nil || !*item.Seller.PhoneVerified {
		t.Fatalf("expected SearchItem.Seller.PhoneVerified=true, got %v", item.Seller.PhoneVerified)
	}
}

func TestAdEnrichPowerKWRestrictedToVehicles(t *testing.T) {
	psu := Ad{
		ID:         77728165,
		Title:      "Cooler Master V850 neispravan",
		CategoryID: 147,
		Special:    []SpecialLabel{{Label: "Snaga", Value: "850"}},
	}
	psu.Enrich()
	if psu.PowerKW != nil {
		t.Fatalf("expected nil PowerKW for non-vehicle PSU listing, got %d", *psu.PowerKW)
	}

	car := Ad{
		ID:         100,
		Title:      "VW Golf 7 2.0 TDI",
		CategoryID: 18,
		Special:    []SpecialLabel{{Label: "Snaga", Value: "110"}},
	}
	car.Enrich()
	if car.PowerKW == nil || *car.PowerKW != 110 {
		t.Fatalf("expected PowerKW=110 for vehicle listing, got %v", car.PowerKW)
	}
}
