package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/mustafaGlobal/pik-mcp/internal/adapter/out/olx"
	"github.com/mustafaGlobal/pik-mcp/internal/core/domain"
)

// fakeGateway implements port.OlxGateway with canned responses and
// records the search query it was called with.
type fakeGateway struct {
	result   domain.SearchResult
	err      error
	gotQuery domain.SearchQuery

	attrs   []domain.CategoryAttribute
	listing map[int]domain.ListingDetail
	brands  []domain.Brand
}

func (f *fakeGateway) SearchAds(_ context.Context, q domain.SearchQuery) (domain.SearchResult, error) {
	f.gotQuery = q
	return f.result, f.err
}

func (f *fakeGateway) Listing(_ context.Context, id int) (domain.ListingDetail, error) {
	if f.err != nil {
		return domain.ListingDetail{}, f.err
	}
	if d, ok := f.listing[id]; ok {
		return d, nil
	}
	return domain.ListingDetail{ID: id}, nil
}

func (f *fakeGateway) Categories(context.Context) ([]domain.Category, error) {
	return []domain.Category{
		{ID: 1, Name: "Vozila", SubCategories: []domain.Category{
			{ID: 18, Name: "Automobili"},
		}},
		{ID: 5, Name: "Tehnika"},
	}, nil
}

func (f *fakeGateway) CategoryAttributes(context.Context, int) ([]domain.CategoryAttribute, error) {
	return f.attrs, nil
}

func (f *fakeGateway) Locations(context.Context) ([]domain.Country, error) { return nil, nil }

func (f *fakeGateway) Cities(context.Context, int) ([]domain.City, error) { return nil, nil }

func (f *fakeGateway) Brands(context.Context, int) ([]domain.Brand, domain.BrandMeta, error) {
	return f.brands, domain.BrandMeta{}, nil
}

func (f *fakeGateway) Models(context.Context, int, int) ([]domain.Model, error) { return nil, nil }

func intPtr(i int) *int { return &i }

func TestDefaultToSearch(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want []string
	}{
		{
			name: "bare keyword becomes search",
			args: []string{"olx", "audi"},
			want: []string{"olx", "search", "audi"},
		},
		{
			name: "keyword with flags becomes search",
			args: []string{"olx", "audi", "--price-to", "5000"},
			want: []string{"olx", "search", "audi", "--price-to", "5000"},
		},
		{
			name: "known command untouched",
			args: []string{"olx", "categories"},
			want: []string{"olx", "categories"},
		},
		{
			name: "explicit search untouched",
			args: []string{"olx", "search", "audi"},
			want: []string{"olx", "search", "audi"},
		},
		{
			name: "flag first untouched",
			args: []string{"olx", "--help"},
			want: []string{"olx", "--help"},
		},
		{
			name: "no args untouched",
			args: []string{"olx"},
			want: []string{"olx"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := defaultToSearch(tt.args)
			if strings.Join(got, " ") != strings.Join(tt.want, " ") {
				t.Errorf("got %v, want %v", got, tt.want)
			}
		})
	}
}

func TestSearchCmdMapsFlagsToQuery(t *testing.T) {
	gw := &fakeGateway{}
	state := "used"
	listingType := "sell"
	sortBy := "price"
	sortOrder := "asc"
	cmd := SearchCmd{
		Keyword:     "audi a4",
		Category:    []string{"18"},
		PriceFrom:   intPtr(1000),
		PriceTo:     intPtr(5000),
		State:       &state,
		ListingType: &listingType,
		SortBy:      &sortBy,
		SortOrder:   &sortOrder,
		PerPage:     25,
		Page:        2,
	}

	if err := cmd.Run(context.Background(), gw, &bytes.Buffer{}); err != nil {
		t.Fatalf("Run: %v", err)
	}

	q := gw.gotQuery
	if q.Keyword != "audi a4" {
		t.Errorf("keyword = %q", q.Keyword)
	}
	if q.CategoryID == nil || *q.CategoryID != 18 {
		t.Errorf("category = %v", q.CategoryID)
	}
	if q.PriceFrom == nil || *q.PriceFrom != 1000 {
		t.Errorf("price from = %v", q.PriceFrom)
	}
	if q.PriceTo == nil || *q.PriceTo != 5000 {
		t.Errorf("price to = %v", q.PriceTo)
	}
	if q.State != "used" {
		t.Errorf("state = %q", q.State)
	}
	if q.ListingType != "sell" {
		t.Errorf("listing type = %q", q.ListingType)
	}
	if q.SortBy != "price" {
		t.Errorf("sort by = %q", q.SortBy)
	}
	if q.SortOrder != "asc" {
		t.Errorf("sort order = %q", q.SortOrder)
	}
	if q.PerPage != 25 {
		t.Errorf("per page = %d", q.PerPage)
	}
	if q.Page != 2 {
		t.Errorf("page = %d", q.Page)
	}
}

func TestSearchCmdPrintsResults(t *testing.T) {
	gw := &fakeGateway{result: domain.SearchResult{
		Ads: []domain.Ad{
			{ID: 76710968, Title: "Lenovo ThinkPad P15", State: "used", Price: 1850, Available: true, Status: "active", Date: 1787389065},
		},
		Meta: domain.SearchMeta{Total: 200, LastPage: 5, CurrentPage: 2, PerPage: 40},
	}}
	var out bytes.Buffer

	cmd := &SearchCmd{Keyword: "thinkpad", Page: 2, Category: []string{"39"}, Dedupe: true}
	if err := cmd.Run(context.Background(), gw, &out); err != nil {
		t.Fatalf("Run: %v", err)
	}

	got := out.String()
	for _, want := range []string{
		"ID", "TITLE", "PRICE", "LINK",
		"Lenovo ThinkPad P15", "1.850 KM",
		"https://olx.ba/artikal/76710968",
		"page 2/5 — 200 results",
		"next page: olx search thinkpad -c 39 -p 3",
		"prev page: olx search thinkpad -c 39 -p 1",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("output missing %q:\n%s", want, got)
		}
	}

	// Column order: id before title before price before link.
	row := strings.Split(strings.TrimSpace(got), "\n")[1]
	if !(strings.Index(row, "76710968") < strings.Index(row, "Lenovo") &&
		strings.Index(row, "Lenovo") < strings.Index(row, "1.850 KM") &&
		strings.Index(row, "1.850 KM") < strings.Index(row, "https://")) {
		t.Errorf("columns out of order: %q", row)
	}
}

func TestSearchCmdEmptyResult(t *testing.T) {
	gw := &fakeGateway{result: domain.SearchResult{}}
	var out bytes.Buffer

	if err := (&SearchCmd{Keyword: "zzz"}).Run(context.Background(), gw, &out); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if !strings.Contains(out.String(), "no results") {
		t.Errorf("expected 'no results', got %q", out.String())
	}
}

func TestSearchCountPrintsZeroAndIgnoresLimit(t *testing.T) {
	gw := &fakeGateway{result: domain.SearchResult{}}
	var out bytes.Buffer
	if err := (&SearchCmd{Keyword: "zzz", Count: true}).Run(context.Background(), gw, &out); err != nil {
		t.Fatalf("empty count: %v", err)
	}
	if strings.TrimSpace(out.String()) != "0" {
		t.Errorf("empty count = %q, want 0", out.String())
	}

	gw.result = domain.SearchResult{
		Ads: []domain.Ad{
			{ID: 1, Title: "one", Price: 100, Available: true, Status: "active"},
			{ID: 2, Title: "two", Price: 200, Available: true, Status: "active"},
		},
		Meta: domain.SearchMeta{Total: 2, LastPage: 1, CurrentPage: 1, PerPage: 40},
	}
	out.Reset()
	if err := (&SearchCmd{Keyword: "cars", Count: true, Limit: 1, Dedupe: true}).Run(context.Background(), gw, &out); err != nil {
		t.Fatalf("count: %v", err)
	}
	if strings.TrimSpace(out.String()) != "2" {
		t.Errorf("count = %q, want 2 before --limit", out.String())
	}
}

func TestSearchCmdPropagatesGatewayError(t *testing.T) {
	gw := &fakeGateway{err: olx.ErrRateLimited}

	err := (&SearchCmd{Keyword: "audi"}).Run(context.Background(), gw, &bytes.Buffer{})
	if !errors.Is(err, olx.ErrRateLimited) {
		t.Errorf("expected ErrRateLimited, got %v", err)
	}
}

func TestCategoriesCmdPrintsTree(t *testing.T) {
	gw := &fakeGateway{}
	var out bytes.Buffer

	if err := (&CategoriesCmd{}).Run(context.Background(), gw, &out); err != nil {
		t.Fatalf("Run: %v", err)
	}

	got := out.String()
	for _, want := range []string{"[1] Vozila", "  [18] Automobili", "[5] Tehnika"} {
		if !strings.Contains(got, want) {
			t.Errorf("output missing %q:\n%s", want, got)
		}
	}
}

func TestNormalizeArgs(t *testing.T) {
	got := normalizeArgs([]string{"search", "--dedupe=off", "--dedupe=on", "--search", "-c 18"})
	want := []string{"search", "--no-dedupe", "--dedupe", "--search=-c 18"}
	if strings.Join(got, " ") != strings.Join(want, " ") {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestSearchCmdJSONDefaultsToAvailable(t *testing.T) {
	gw := &fakeGateway{result: domain.SearchResult{
		Ads: []domain.Ad{
			{ID: 1, Title: "available", Price: 1000, Available: true, Status: "active"},
			{ID: 2, Title: "sold", Price: 900, Available: false, Status: "active"},
		},
		Meta: domain.SearchMeta{Total: 2, LastPage: 1, CurrentPage: 1, PerPage: 40},
	}}
	var out bytes.Buffer
	cmd := &SearchCmd{Keyword: "x", OutputFlags: OutputFlags{JSON: true, Fields: "id,title,price.amount"}}
	if err := cmd.Run(context.Background(), gw, &out); err != nil {
		t.Fatalf("Run: %v", err)
	}
	var doc struct {
		SchemaVersion int              `json:"schema_version"`
		Items         []map[string]any `json:"items"`
	}
	if err := json.Unmarshal(out.Bytes(), &doc); err != nil {
		t.Fatalf("JSON: %v\n%s", err, out.String())
	}
	if doc.SchemaVersion != domain.SchemaVersion {
		t.Errorf("schema = %d", doc.SchemaVersion)
	}
	if len(doc.Items) != 1 || doc.Items[0]["id"] != float64(1) {
		t.Fatalf("items = %#v", doc.Items)
	}
	if _, ok := doc.Items[0]["price"].(map[string]any); !ok {
		t.Errorf("projection should keep nested price.amount: %#v", doc.Items[0])
	}
	if _, ok := doc.Items[0]["title"]; !ok {
		t.Errorf("projection dropped title: %#v", doc.Items[0])
	}
}

func TestSearchCmdExcludesInactiveAvailableTrueAndSurfacesWithIncludeSold(t *testing.T) {
	gw := &fakeGateway{result: domain.SearchResult{
		Ads: []domain.Ad{
			{ID: 1, Title: "Active Car", CategoryID: 18, Price: 12000, Available: true, Status: "active"},
			{ID: 78811920, Title: "Mercedes-Benz B 180", CategoryID: 18, Price: 12500, Available: true, Status: "inactive"},
		},
		Meta: domain.SearchMeta{Total: 2, LastPage: 1, CurrentPage: 1, PerPage: 40},
	}}

	// Default search excludes available:true + status:"inactive".
	var defaultJSON bytes.Buffer
	if code := Run(context.Background(), []string{"olx", "search", "mercedes", "--json"}, gw, &defaultJSON); code != 0 {
		t.Fatalf("default search exit code = %d", code)
	}
	var defDoc domain.SearchDocument
	if err := json.Unmarshal(defaultJSON.Bytes(), &defDoc); err != nil {
		t.Fatalf("unmarshal default: %v", err)
	}
	if len(defDoc.Items) != 1 || defDoc.Items[0].ID != 1 {
		t.Fatalf("default search kept %+v, want only ID 1", defDoc.Items)
	}

	// --include-sold / --all-statuses surfaces it with available:false and STATUS=inactive.
	for _, flag := range []string{"--include-sold", "--all-statuses"} {
		var jsonOut bytes.Buffer
		if code := Run(context.Background(), []string{"olx", "search", "mercedes", flag, "--json"}, gw, &jsonOut); code != 0 {
			t.Fatalf("%s JSON exit code = %d", flag, code)
		}
		var doc domain.SearchDocument
		if err := json.Unmarshal(jsonOut.Bytes(), &doc); err != nil {
			t.Fatalf("unmarshal %s: %v", flag, err)
		}
		if len(doc.Items) != 2 {
			t.Fatalf("%s kept %d items, want 2", flag, len(doc.Items))
		}
		if doc.Items[1].ID != 78811920 || doc.Items[1].Available || doc.Items[1].Status != "inactive" {
			t.Fatalf("%s item[1] = %+v, want ID=78811920 Available=false Status=inactive", flag, doc.Items[1])
		}

		var tableOut bytes.Buffer
		if code := Run(context.Background(), []string{"olx", "search", "mercedes", flag}, gw, &tableOut); code != 0 {
			t.Fatalf("%s table exit code = %d", flag, code)
		}
		table := tableOut.String()
		if !strings.Contains(table, "STATUS") || !strings.Contains(table, "inactive") {
			t.Fatalf("%s table missing STATUS/inactive:\n%s", flag, table)
		}
	}
}

func TestSearchCmdDottedFieldsInHumanOutput(t *testing.T) {
	gw := &fakeGateway{result: domain.SearchResult{
		Ads:  []domain.Ad{{ID: 1, Title: "nested", Price: 6999, Available: true, Status: "active"}},
		Meta: domain.SearchMeta{Total: 1, LastPage: 1, CurrentPage: 1, PerPage: 40},
	}}
	var out bytes.Buffer
	cmd := &SearchCmd{Keyword: "x", OutputFlags: OutputFlags{Fields: "id,title,price.amount"}}
	if err := cmd.Run(context.Background(), gw, &out); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if !strings.Contains(out.String(), "6999") {
		t.Errorf("human projection missing nested price: %q", out.String())
	}
}

func TestSearchCmdValidatedAttributeFilter(t *testing.T) {
	gw := &fakeGateway{
		attrs: []domain.CategoryAttribute{
			{ID: 7, Type: "enum", Name: "gorivo", DisplayName: "Gorivo", Options: []string{"Dizel", "Benzin"}},
			{ID: 2, Type: "number", Name: "godiste", DisplayName: "Godište"},
		},
		result: domain.SearchResult{Meta: domain.SearchMeta{Total: 0, LastPage: 1}},
	}
	cmd := &SearchCmd{Category: []string{"18"}, Attr: []string{"gorivo:benzin", "godiste:2008-2013"}, PerPage: 5}
	var out bytes.Buffer
	if err := cmd.Run(context.Background(), gw, &out); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(gw.gotQuery.ServerAttributes) != 2 {
		t.Fatalf("server attrs = %+v", gw.gotQuery.ServerAttributes)
	}
	if enc := gw.gotQuery.EncodeServerAttributes(); enc != "7(Benzin):2(2008-2013)" {
		t.Errorf("encoded attrs = %q", enc)
	}
	if !strings.Contains(out.String(), "no results") {
		t.Errorf("output = %q", out.String())
	}
}

func TestSearchCmdRejectsUnknownAttribute(t *testing.T) {
	gw := &fakeGateway{
		attrs: []domain.CategoryAttribute{
			{ID: 7, Type: "enum", Name: "gorivo", DisplayName: "Gorivo", Options: []string{"Dizel", "Benzin"}},
		},
	}
	cmd := &SearchCmd{Category: []string{"18"}, Attr: []string{"gorivo:nuklearno"}}
	err := cmd.Run(context.Background(), gw, &bytes.Buffer{})
	if err == nil || !strings.Contains(err.Error(), "Dizel") {
		t.Fatalf("error = %v", err)
	}
}

func TestCityPlaceholderAndCantonFallback(t *testing.T) {
	opts := renderOptions{Currency: domain.CurrencyKM}

	t.Run("tableField city and canton cases", func(t *testing.T) {
		cases := []struct {
			name       string
			city       *domain.CityInfo
			wantCity   string
			wantCanton string
			wantCSVC   string
		}{
			{
				name:       "nil city",
				city:       nil,
				wantCity:   "—",
				wantCanton: "—",
				wantCSVC:   "",
			},
			{
				name:       "empty city name and empty canton",
				city:       &domain.CityInfo{ID: 81046, Name: "", Canton: ""},
				wantCity:   "—",
				wantCanton: "—",
				wantCSVC:   "",
			},
			{
				name:       "empty city name with canton fallback",
				city:       &domain.CityInfo{ID: 0, Name: "", CantonID: 9, Canton: "Kanton Sarajevo"},
				wantCity:   "Kanton Sarajevo",
				wantCanton: "Kanton Sarajevo",
				wantCSVC:   "Kanton Sarajevo",
			},
			{
				name:       "named city",
				city:       &domain.CityInfo{ID: 120, Name: "Tuzla", CantonID: 3, Canton: "Tuzlanski kanton"},
				wantCity:   "Tuzla",
				wantCanton: "Tuzlanski kanton",
				wantCSVC:   "Tuzla",
			},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				item := domain.SearchItem{ID: 1, Title: "Test", City: tc.city}
				if got := tableField(item, "city", opts); got != tc.wantCity {
					t.Errorf("tableField(city) = %q, want %q", got, tc.wantCity)
				}
				if got := tableField(item, "canton", opts); got != tc.wantCanton {
					t.Errorf("tableField(canton) = %q, want %q", got, tc.wantCanton)
				}
				if got := csvField(item, "city", opts); got != tc.wantCSVC {
					t.Errorf("csvField(city) = %q, want %q", got, tc.wantCSVC)
				}
			})
		}
	})

	t.Run("printAds table renders em-dash and canton fallback", func(t *testing.T) {
		items := []domain.SearchItem{
			{ID: 81046222, Title: "Peugeot 508", Price: domain.PriceInfo{Amount: 15000, Currency: domain.CurrencyKM}, City: nil, Status: "active", Available: true},
			{ID: 75005015, Title: "Citroen C4 Picasso", Price: domain.PriceInfo{Amount: 12000, Currency: domain.CurrencyKM}, City: &domain.CityInfo{ID: 99999, Name: ""}, Status: "active", Available: true},
			{ID: 75005016, Title: "VW Golf", Price: domain.PriceInfo{Amount: 14000, Currency: domain.CurrencyKM}, City: &domain.CityInfo{ID: 0, Name: "", Canton: "Zeničko-dobojski kanton"}, Status: "active", Available: true},
		}
		var buf bytes.Buffer
		printAds(&buf, items, domain.PageStats{CurrentPage: 1, Pages: 1, Total: 3}, "olx search", opts, []string{"id", "title", "city"}, true)
		out := buf.String()
		if strings.Contains(out, "?") {
			t.Fatalf("unexpected '?' placeholder in table output:\n%s", out)
		}
		lines := strings.Split(strings.TrimSpace(out), "\n")
		if len(lines) < 4 {
			t.Fatalf("expected header + 3 rows, got:\n%s", out)
		}
		if !strings.Contains(lines[1], "81046222") || !strings.Contains(lines[1], "—") {
			t.Errorf("expected nil city row to contain '—': %q", lines[1])
		}
		if !strings.Contains(lines[2], "75005015") || !strings.Contains(lines[2], "—") {
			t.Errorf("expected empty city name row to contain '—': %q", lines[2])
		}
		if !strings.Contains(lines[3], "75005016") || !strings.Contains(lines[3], "Zeničko-dobojski kanton") {
			t.Errorf("expected canton fallback row to contain canton name: %q", lines[3])
		}
	})

	t.Run("search JSON and slim omit placeholder", func(t *testing.T) {
		gw := &fakeGateway{result: domain.SearchResult{
			Ads: []domain.Ad{
				{ID: 81046222, Title: "Peugeot 508", Price: 15000, CityID: 0, Available: true, Status: "active"},
			},
			Meta: domain.SearchMeta{Total: 1, LastPage: 1, CurrentPage: 1, PerPage: 40},
		}}

		var jsonOut bytes.Buffer
		if code := Run(context.Background(), []string{"olx", "search", "peugeot", "--json"}, gw, &jsonOut); code != 0 {
			t.Fatalf("search --json exited %d", code)
		}
		var rawDoc map[string]any
		if err := json.Unmarshal(jsonOut.Bytes(), &rawDoc); err != nil {
			t.Fatalf("decode json: %v", err)
		}
		items := rawDoc["items"].([]any)
		first := items[0].(map[string]any)
		if cityVal, exists := first["city"]; !exists || cityVal != nil {
			t.Fatalf("expected city: null in JSON, got exists=%v val=%#v", exists, cityVal)
		}

		var slimOut bytes.Buffer
		if code := Run(context.Background(), []string{"olx", "search", "peugeot", "--json", "--slim"}, gw, &slimOut); code != 0 {
			t.Fatalf("search --json --slim exited %d", code)
		}
		var slimDoc map[string]any
		if err := json.Unmarshal(slimOut.Bytes(), &slimDoc); err != nil {
			t.Fatalf("decode slim json: %v", err)
		}
		slimFirst := slimDoc["items"].([]any)[0].(map[string]any)
		if _, exists := slimFirst["city"]; exists {
			t.Fatalf("expected nil city omitted under --slim, got %#v", slimFirst["city"])
		}
	})

	t.Run("resolver logs debug note under verbose for unmapped city_id", func(t *testing.T) {
		ads := []domain.Ad{
			{ID: 81046222, Title: "Peugeot 508", CityID: 999999},
			{ID: 75005015, Title: "Citroen C4", CityID: 999999},
		}
		resQuiet := newResolver(context.Background(), &fakeGateway{})
		var quietLog bytes.Buffer
		resQuiet.setVerbose(false, &quietLog)
		resQuiet.Enrich(ads)
		if quietLog.Len() != 0 {
			t.Fatalf("expected no log when verbose=false, got %q", quietLog.String())
		}

		resVerbose := newResolver(context.Background(), &fakeGateway{})
		var verboseLog bytes.Buffer
		resVerbose.setVerbose(true, &verboseLog)
		resVerbose.Enrich(ads)
		got := verboseLog.String()
		if !strings.Contains(got, "999999") {
			t.Fatalf("expected debug note for missing city_id 999999, got %q", got)
		}
		if strings.Count(got, "999999") != 1 {
			t.Fatalf("expected one deduplicated log entry for missing city_id, got %q", got)
		}
	})
}
