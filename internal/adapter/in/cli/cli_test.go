package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/mustafaGlobal/pik-mcp/internal/adapter/out/pik"
	"github.com/mustafaGlobal/pik-mcp/internal/core/domain"
)

// fakeGateway implements port.PikGateway with canned responses and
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
			args: []string{"pik", "audi"},
			want: []string{"pik", "search", "audi"},
		},
		{
			name: "keyword with flags becomes search",
			args: []string{"pik", "audi", "--price-to", "5000"},
			want: []string{"pik", "search", "audi", "--price-to", "5000"},
		},
		{
			name: "known command untouched",
			args: []string{"pik", "categories"},
			want: []string{"pik", "categories"},
		},
		{
			name: "explicit search untouched",
			args: []string{"pik", "search", "audi"},
			want: []string{"pik", "search", "audi"},
		},
		{
			name: "flag first untouched",
			args: []string{"pik", "--help"},
			want: []string{"pik", "--help"},
		},
		{
			name: "no args untouched",
			args: []string{"pik"},
			want: []string{"pik"},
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

func TestRunBarePrintsUsage(t *testing.T) {
	var out bytes.Buffer
	code := Run(context.Background(), []string{"pik"}, &fakeGateway{}, &out)
	if code != 0 {
		t.Fatalf("got exit code %d, want 0", code)
	}
	usage := out.String()
	if !strings.Contains(usage, "Usage: pik <command>") {
		t.Errorf("expected usage header in output, got:\n%s", usage)
	}
	if strings.Contains(strings.ToLower(usage), "tui") {
		t.Errorf("did not expect TUI reference in usage output, got:\n%s", usage)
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
		"next page: pik search thinkpad -c 39 -p 3",
		"prev page: pik search thinkpad -c 39 -p 1",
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
	gw := &fakeGateway{err: pik.ErrRateLimited}

	err := (&SearchCmd{Keyword: "audi"}).Run(context.Background(), gw, &bytes.Buffer{})
	if !errors.Is(err, pik.ErrRateLimited) {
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
			{ID: 2, Title: "sold", Price: 900, Available: false, Status: "sold"},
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
	if code := Run(context.Background(), []string{"pik", "search", "mercedes", "--json"}, gw, &defaultJSON); code != 0 {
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
		if code := Run(context.Background(), []string{"pik", "search", "mercedes", flag, "--json"}, gw, &jsonOut); code != 0 {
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
		if code := Run(context.Background(), []string{"pik", "search", "mercedes", flag}, gw, &tableOut); code != 0 {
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
		printAds(&buf, items, domain.PageStats{CurrentPage: 1, Pages: 1, Total: 3}, "pik search", opts, []string{"id", "title", "city"}, true)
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
		if code := Run(context.Background(), []string{"pik", "search", "peugeot", "--json"}, gw, &jsonOut); code != 0 {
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
		if code := Run(context.Background(), []string{"pik", "search", "peugeot", "--json", "--slim"}, gw, &slimOut); code != 0 {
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

type pagedFakeGateway struct {
	fakeGateway
	pages       map[int][]domain.Ad
	lastPage    int
	total       int
	perPage     int
	pagesCalled []int
}

func (p *pagedFakeGateway) SearchAds(_ context.Context, q domain.SearchQuery) (domain.SearchResult, error) {
	page := q.Page
	if page <= 0 {
		page = 1
	}
	p.gotQuery = q
	p.pagesCalled = append(p.pagesCalled, page)
	return domain.SearchResult{
		Ads: p.pages[page],
		Meta: domain.SearchMeta{
			Total:       p.total,
			LastPage:    p.lastPage,
			CurrentPage: page,
			PerPage:     p.perPage,
		},
	}, p.err
}

func makePagedTestGateway() *pagedFakeGateway {
	pages := make(map[int][]domain.Ad, 5)
	id := 1
	for pg := 1; pg <= 5; pg++ {
		ads := make([]domain.Ad, 0, 40)
		for i := 0; i < 40; i++ {
			avail := i < 25 // 25 active, 15 sold per page
			status := "active"
			if !avail {
				status = "sold"
			}
			price := float64(500 + (6-pg)*100 + i)
			if pg == 5 && i < 5 {
				price = float64(100 + i) // cheapest items sit on page 5
			}
			ads = append(ads, domain.Ad{
				ID:        id,
				Title:     fmt.Sprintf("ThinkPad T%d", id),
				Price:     price,
				BrandName: "Lenovo",
				Available: avail,
				Status:    status,
			})
			id++
		}
		pages[pg] = ads
	}
	return &pagedFakeGateway{
		pages:    pages,
		lastPage: 5,
		total:    200,
		perPage:  40,
	}
}

func TestSearchLimitFooterAndMeta(t *testing.T) {
	t.Run("truncation reports showing N of M in table footer, stderr, and JSON meta", func(t *testing.T) {
		gw := makePagedTestGateway()
		var out, errBuf bytes.Buffer
		cmd := &SearchCmd{
			Keyword:   "thinkpad",
			Limit:     40,
			Dedupe:    true,
			Explain:   true,
			errWriter: &errBuf,
		}
		if err := cmd.Run(context.Background(), gw, &out); err != nil {
			t.Fatalf("Run table: %v", err)
		}
		// Page 1 has 25 active, Page 2 has 25 active => 50 kept, stops at page 2 (out of 5).
		if len(gw.pagesCalled) != 2 {
			t.Fatalf("expected early stop after 2 pages, got pagesCalled=%v", gw.pagesCalled)
		}
		tableOut := out.String()
		if !strings.Contains(tableOut, "pages 1–2/5 — 200 results (80 fetched) — showing 40 of 50 matching ads (--limit 40)") {
			t.Errorf("table footer missing truncation summary:\n%s", tableOut)
		}
		stderrOut := errBuf.String()
		if !strings.Contains(stderrOut, "showing 40 of 50 matching ads (--limit 40)") {
			t.Errorf("stderr missing truncation summary:\n%s", stderrOut)
		}
		if !strings.Contains(stderrOut, "pagination: early-stop after collecting 40 post-filter items (--limit 40)") {
			t.Errorf("stderr missing explain early-stop reason:\n%s", stderrOut)
		}

		// JSON output includes matched, returned, limited, limit in meta.
		gwJSON := makePagedTestGateway()
		var jsonOut, jsonErr bytes.Buffer
		cmdJSON := &SearchCmd{
			Keyword:     "thinkpad",
			Limit:       40,
			Dedupe:      true,
			OutputFlags: OutputFlags{JSON: true},
			errWriter:   &jsonErr,
		}
		if err := cmdJSON.Run(context.Background(), gwJSON, &jsonOut); err != nil {
			t.Fatalf("Run JSON: %v", err)
		}
		var doc domain.SearchDocument
		if err := json.Unmarshal(jsonOut.Bytes(), &doc); err != nil {
			t.Fatalf("unmarshal JSON: %v\n%s", err, jsonOut.String())
		}
		if len(doc.Items) != 40 {
			t.Fatalf("expected 40 items, got %d", len(doc.Items))
		}
		if !doc.Meta.Limited || doc.Meta.Matched != 50 || doc.Meta.Returned != 40 || doc.Meta.Limit != 40 {
			t.Fatalf("unexpected meta: %+v", doc.Meta)
		}
	})

	t.Run("no truncation when matched <= limit", func(t *testing.T) {
		gw := &fakeGateway{result: domain.SearchResult{
			Ads: []domain.Ad{
				{ID: 1, Title: "ThinkPad X1", Price: 1000, Available: true, Status: "active"},
				{ID: 2, Title: "ThinkPad T14", Price: 1200, Available: true, Status: "active"},
			},
			Meta: domain.SearchMeta{Total: 2, LastPage: 1, CurrentPage: 1, PerPage: 40},
		}}
		var out, errBuf bytes.Buffer
		cmd := &SearchCmd{
			Keyword:     "thinkpad",
			Limit:       10,
			Dedupe:      true,
			OutputFlags: OutputFlags{JSON: true},
			errWriter:   &errBuf,
		}
		if err := cmd.Run(context.Background(), gw, &out); err != nil {
			t.Fatalf("Run: %v", err)
		}
		if strings.Contains(errBuf.String(), "showing ") {
			t.Errorf("did not expect truncation message when matched <= limit, got:\n%s", errBuf.String())
		}
		var doc domain.SearchDocument
		if err := json.Unmarshal(out.Bytes(), &doc); err != nil {
			t.Fatalf("unmarshal JSON: %v", err)
		}
		if doc.Meta.Limited || doc.Meta.Matched != 2 || doc.Meta.Returned != 2 {
			t.Fatalf("unexpected meta when not truncated: %+v", doc.Meta)
		}
	})
}

func TestSearchLimitEarlyStopAccountsForDedupe(t *testing.T) {
	// Page 1 has 4 ads, 3 of which are duplicates from the same seller -> only 2 unique.
	// With --limit 3 and dedupe enabled, must fetch Page 2 as well, and stop before Page 3.
	gw := &pagedFakeGateway{
		lastPage: 4,
		total:    16,
		perPage:  4,
		pages: map[int][]domain.Ad{
			1: {
				{ID: 1, Title: "Laptop Lenovo ThinkPad T14 Gen 2", Price: 800, UserID: 10, Available: true, Status: "active"},
				{ID: 2, Title: "Laptop Lenovo ThinkPad T14 Gen 2", Price: 810, UserID: 10, Available: true, Status: "active"},
				{ID: 3, Title: "Laptop Lenovo ThinkPad T14 Gen 2", Price: 820, UserID: 10, Available: true, Status: "active"},
				{ID: 4, Title: "Dell Latitude 5420", Price: 700, UserID: 20, Available: true, Status: "active"},
			},
			2: {
				{ID: 5, Title: "HP EliteBook 840 G8", Price: 750, UserID: 30, Available: true, Status: "active"},
				{ID: 6, Title: "Apple MacBook Air M1", Price: 1100, UserID: 40, Available: true, Status: "active"},
			},
			3: {
				{ID: 7, Title: "Asus ZenBook 14", Price: 900, UserID: 50, Available: true, Status: "active"},
			},
			4: {
				{ID: 8, Title: "Acer Swift 3", Price: 600, UserID: 60, Available: true, Status: "active"},
			},
		},
	}

	var out, errBuf bytes.Buffer
	cmd := &SearchCmd{
		Keyword:     "laptop",
		Limit:       3,
		Dedupe:      true,
		OutputFlags: OutputFlags{JSON: true},
		errWriter:   &errBuf,
	}
	if err := cmd.Run(context.Background(), gw, &out); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(gw.pagesCalled) != 2 {
		t.Fatalf("expected dedupe-aware early stop on page 2, got pagesCalled=%v", gw.pagesCalled)
	}
	var doc domain.SearchDocument
	if err := json.Unmarshal(out.Bytes(), &doc); err != nil {
		t.Fatalf("unmarshal JSON: %v", err)
	}
	if len(doc.Items) != 3 || doc.Meta.Matched != 4 || doc.Meta.Returned != 3 || !doc.Meta.Limited {
		t.Fatalf("unexpected result/meta: items=%d meta=%+v", len(doc.Items), doc.Meta)
	}
	if !strings.Contains(errBuf.String(), "showing 3 of 4 matching ads (--limit 3)") {
		t.Errorf("stderr missing truncation notice:\n%s", errBuf.String())
	}
}

func TestSearchLimitFullFetchPaths(t *testing.T) {
	sortPrice := "price"
	cases := []struct {
		name         string
		setup        func(*SearchCmd)
		explainMatch string
		checkTopID   int
	}{
		{
			name: "sort-by price fetches all pages",
			setup: func(c *SearchCmd) {
				c.SortBy = &sortPrice
			},
			explainMatch: "--sort-by price",
			checkTopID:   161, // cheapest item on page 5
		},
		{
			name: "all flag fetches all pages",
			setup: func(c *SearchCmd) {
				c.All = true
			},
			explainMatch: "--all",
		},
		{
			name: "price-stats fetches all pages",
			setup: func(c *SearchCmd) {
				c.PriceStats = true
			},
			explainMatch: "--price-stats",
		},
		{
			name: "facets fetches all pages",
			setup: func(c *SearchCmd) {
				c.Facets = "brand"
			},
			explainMatch: "--facets",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			gw := makePagedTestGateway()
			var out, errBuf bytes.Buffer
			cmd := &SearchCmd{
				Keyword:     "thinkpad",
				Limit:       40,
				Dedupe:      true,
				Explain:     true,
				OutputFlags: OutputFlags{JSON: true},
				errWriter:   &errBuf,
			}
			tc.setup(cmd)
			if err := cmd.Run(context.Background(), gw, &out); err != nil {
				t.Fatalf("Run: %v", err)
			}
			if len(gw.pagesCalled) != 5 {
				t.Fatalf("expected full fetch of all 5 pages, got pagesCalled=%v", gw.pagesCalled)
			}
			var doc domain.SearchDocument
			if err := json.Unmarshal(out.Bytes(), &doc); err != nil {
				t.Fatalf("unmarshal JSON: %v", err)
			}
			// 25 active per page * 5 pages = 125 matched, sliced to 40.
			if len(doc.Items) != 40 {
				t.Fatalf("expected 40 returned items, got %d", len(doc.Items))
			}
			if !doc.Meta.Limited || doc.Meta.Matched != 125 || doc.Meta.Returned != 40 {
				t.Fatalf("unexpected meta: %+v", doc.Meta)
			}
			if tc.checkTopID != 0 && doc.Items[0].ID != tc.checkTopID {
				t.Errorf("expected sorted top item ID=%d from page 5, got %d", tc.checkTopID, doc.Items[0].ID)
			}
			stderrOut := errBuf.String()
			if !strings.Contains(stderrOut, "full fetch before applying --limit 40") || !strings.Contains(stderrOut, tc.explainMatch) {
				t.Errorf("expected explain to mention full fetch and %q, got:\n%s", tc.explainMatch, stderrOut)
			}
			if !strings.Contains(stderrOut, "showing 40 of 125 matching ads (--limit 40)") {
				t.Errorf("expected stderr truncation notice, got:\n%s", stderrOut)
			}
		})
	}
}

func TestSearchLimitStreamJSONLEarlyStopAndFooter(t *testing.T) {
	gw := makePagedTestGateway()
	var out, errBuf bytes.Buffer
	cmd := &SearchCmd{
		Keyword:     "thinkpad",
		Limit:       30,
		Dedupe:      false,
		OutputFlags: OutputFlags{Format: "jsonl"},
		errWriter:   &errBuf,
	}
	if err := cmd.Run(context.Background(), gw, &out); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(gw.pagesCalled) != 2 {
		t.Fatalf("expected streaming jsonl early stop after 2 pages, got pagesCalled=%v", gw.pagesCalled)
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 30 {
		t.Fatalf("expected 30 JSONL rows, got %d", len(lines))
	}
	if !strings.Contains(errBuf.String(), "showing 30 of 50 matching ads (--limit 30)") {
		t.Errorf("stderr missing truncation notice:\n%s", errBuf.String())
	}
}

func TestSearchExcludeBrandAndModel(t *testing.T) {
	gw := &fakeGateway{
		brands: []domain.Brand{
			{ID: 55, Name: "Smart"},
			{ID: 11, Name: "BMW"},
			{ID: 23, Name: "Peugeot"},
			{ID: 9, Name: "Audi"},
		},
		result: domain.SearchResult{
			Ads: []domain.Ad{
				{ID: 1, Title: "2014 automatik full oprema", CategoryID: 18, BrandID: 55, Price: 9000, Status: "active", Available: true},
				{ID: 2, Title: "2016 automatik dizel", CategoryID: 18, BrandID: 11, Price: 22000, Status: "active", Available: true},
				{ID: 3, Title: "Peugeot 3008 1.6 HDi", CategoryID: 18, BrandID: 23, Price: 18000, Status: "active", Available: true},
				{ID: 4, Title: "Audi A4 smart oprema", CategoryID: 18, BrandID: 9, Price: 19000, Status: "active", Available: true},
				{ID: 5, Title: "Smart ForTwo cabrio", CategoryID: 18, BrandID: 0, Price: 8500, Status: "active", Available: true},
			},
			Meta: domain.SearchMeta{Total: 5, LastPage: 1},
		},
	}

	// 1. Comma-separated --exclude-brand Smart,BMW + --explain + --json filters
	var out, errBuf bytes.Buffer
	cmd := &SearchCmd{
		Category:     []string{"18"},
		ExcludeBrand: []string{"Smart,BMW"},
		Explain:      true,
		OutputFlags:  OutputFlags{JSON: true},
		errWriter:    &errBuf,
	}
	if err := cmd.Run(context.Background(), gw, &out); err != nil {
		t.Fatalf("Run: %v", err)
	}
	var doc domain.SearchDocument
	if err := json.Unmarshal(out.Bytes(), &doc); err != nil {
		t.Fatalf("unmarshal JSON: %v", err)
	}
	// ID 1 (BrandID 55), ID 2 (BrandID 11), ID 5 (missing BrandID, title fallback "Smart") excluded.
	// ID 3 (Peugeot) and ID 4 (Audi, "smart oprema" does not false-positive because BrandID=9/BrandName="Audi") kept.
	if len(doc.Items) != 2 || doc.Items[0].ID != 3 || doc.Items[1].ID != 4 {
		t.Fatalf("comma-separated ExcludeBrand items = %+v, want IDs [3, 4]", doc.Items)
	}
	foundReport := false
	for _, r := range doc.Filters {
		if r.Name == "exclude_brand" && r.Source == domain.FilterClient && r.Applied {
			foundReport = true
			if r.Value != "Smart,BMW" {
				t.Errorf("exclude_brand report Value = %q, want Smart,BMW", r.Value)
			}
		}
	}
	if !foundReport {
		t.Errorf("missing exclude_brand FilterReport in JSON filters: %+v", doc.Filters)
	}
	if !strings.Contains(errBuf.String(), "exclude_brand=Smart,BMW") {
		t.Errorf("expected --explain stderr to include exclude_brand=Smart,BMW, got:\n%s", errBuf.String())
	}

	// 2. Repeated --exclude-brand flags + --exclude-model "ForTwo,3008"
	out.Reset()
	errBuf.Reset()
	cmd2 := &SearchCmd{
		Category:     []string{"18"},
		ExcludeBrand: []string{"Smart", "BMW"},
		ExcludeModel: []string{"ForTwo,3008"},
		OutputFlags:  OutputFlags{JSON: true, Quiet: true},
		errWriter:    &errBuf,
	}
	if err := cmd2.Run(context.Background(), gw, &out); err != nil {
		t.Fatalf("Run 2: %v", err)
	}
	var doc2 domain.SearchDocument
	if err := json.Unmarshal(out.Bytes(), &doc2); err != nil {
		t.Fatalf("unmarshal JSON 2: %v", err)
	}
	if len(doc2.Items) != 1 || doc2.Items[0].ID != 4 {
		t.Fatalf("repeated ExcludeBrand + ExcludeModel items = %+v, want only ID 4", doc2.Items)
	}

	// 3. Unknown brand name with -c returns an error
	cmdBad := &SearchCmd{
		Category:     []string{"18"},
		ExcludeBrand: []string{"NonExistentBrand"},
		OutputFlags:  OutputFlags{JSON: true, Quiet: true},
	}
	if err := cmdBad.Run(context.Background(), gw, &out); err == nil || !strings.Contains(err.Error(), "unknown brand") {
		t.Fatalf("expected unknown brand error, got %v", err)
	}
}
