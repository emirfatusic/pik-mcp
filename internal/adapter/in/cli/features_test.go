package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/mustafaGlobal/pik-mcp/internal/core/domain"
)

type multiSearchGateway struct {
	fakeGateway
	byKeyword map[string]domain.SearchResult
	queries   []domain.SearchQuery
}

func (m *multiSearchGateway) SearchAds(ctx context.Context, q domain.SearchQuery) (domain.SearchResult, error) {
	m.queries = append(m.queries, q)
	m.gotQuery = q
	if m.byKeyword != nil {
		if res, ok := m.byKeyword[q.Keyword]; ok {
			return res, m.err
		}
	}
	return m.result, m.err
}

func TestSearchCmdAttrCommaPreservedByKong(t *testing.T) {
	gw := &multiSearchGateway{
		fakeGateway: fakeGateway{
			attrs: []domain.CategoryAttribute{
				{ID: 265, Type: "enum", Name: "display-incha", DisplayName: "Display", Options: []string{"14", "14.1", "15.6"}},
				{ID: 4784, Type: "number", Name: "ssd-kapacitet-gb", DisplayName: "SSD"},
			},
			result: domain.SearchResult{Meta: domain.SearchMeta{Total: 0, LastPage: 1}},
		},
	}
	var out bytes.Buffer
	code := Run(context.Background(), []string{
		"olx", "search", "-c", "39",
		"--attr", "display-incha:14,14.1",
		"--attr", "ssd-kapacitet-gb>=256",
		"--attr", "ssd-kapacitet-gb<=512",
	}, gw, &out)
	if code != 0 {
		t.Fatalf("Run exit code = %d", code)
	}
	if len(gw.gotQuery.ServerAttributes) != 2 {
		t.Fatalf("server attrs = %+v", gw.gotQuery.ServerAttributes)
	}
	if got := gw.gotQuery.EncodeServerAttributes(); got != "265(14,14.1):4784(256-512)" {
		t.Errorf("encoded attrs = %q, want 265(14,14.1):4784(256-512)", got)
	}
}

func TestSearchCmdORKeywordsMergeAndDedupe(t *testing.T) {
	gw := &multiSearchGateway{
		byKeyword: map[string]domain.SearchResult{
			"1235U": {
				Ads: []domain.Ad{
					{ID: 1, Title: "Lenovo 1235U", Price: 500, Available: true, Status: "active"},
					{ID: 2, Title: "HP 1235U", Price: 650, Available: true, Status: "active"},
				},
				Meta: domain.SearchMeta{Total: 2, LastPage: 1},
			},
			"5650U": {
				Ads: []domain.Ad{
					{ID: 2, Title: "HP 1235U", Price: 650, Available: true, Status: "active"},
					{ID: 3, Title: "ThinkPad 5650U", Price: 700, Available: true, Status: "active"},
				},
				Meta: domain.SearchMeta{Total: 2, LastPage: 1},
			},
		},
	}
	var out bytes.Buffer
	cmd := &SearchCmd{
		Keyword:     "1235U | 5650U",
		OutputFlags: OutputFlags{JSON: true},
	}
	if err := cmd.Run(context.Background(), gw, &out); err != nil {
		t.Fatalf("Run: %v", err)
	}
	var doc domain.SearchDocument
	if err := json.Unmarshal(out.Bytes(), &doc); err != nil {
		t.Fatalf("JSON: %v\n%s", err, out.String())
	}
	if len(doc.Items) != 3 {
		t.Fatalf("merged items = %d, want 3: %+v", len(doc.Items), doc.Items)
	}
	if len(gw.queries) != 2 {
		t.Errorf("expected 2 sub-queries, got %d", len(gw.queries))
	}
}

func TestSearchCmdFieldsAttributesAutoHydrates(t *testing.T) {
	gw := &fakeGateway{
		result: domain.SearchResult{
			Ads:  []domain.Ad{{ID: 10, Title: "ThinkPad L14", Price: 500, Available: true, Status: "active"}},
			Meta: domain.SearchMeta{Total: 1, LastPage: 1},
		},
		listing: map[int]domain.ListingDetail{
			10: {
				ID: 10, Title: "ThinkPad L14", Price: 500, Available: true, Status: "active",
				Attributes: []domain.Attribute{
					{Code: "ram", Type: "enum", Value: "16 GB"},
					{Code: "ssd-kapacitet-gb", Type: "number", Value: float64(256)},
				},
			},
		},
	}

	var jsonOut bytes.Buffer
	cmdJSON := &SearchCmd{
		Keyword:     "L14",
		OutputFlags: OutputFlags{JSON: true, Fields: "id,attributes.ram,attributes.ssd-kapacitet-gb"},
	}
	if err := cmdJSON.Run(context.Background(), gw, &jsonOut); err != nil {
		t.Fatalf("Run JSON: %v", err)
	}
	var doc struct {
		Items []map[string]any `json:"items"`
	}
	if err := json.Unmarshal(jsonOut.Bytes(), &doc); err != nil {
		t.Fatalf("JSON: %v", err)
	}
	attrs, ok := doc.Items[0]["attributes"].(map[string]any)
	if !ok || attrs["ram"] != "16 GB" || attrs["ssd-kapacitet-gb"] != float64(256) {
		t.Fatalf("projected attributes = %#v", doc.Items[0])
	}

	var txtOut bytes.Buffer
	cmdTxt := &SearchCmd{
		Keyword:     "L14",
		OutputFlags: OutputFlags{Fields: "id,attributes.ram"},
	}
	if err := cmdTxt.Run(context.Background(), gw, &txtOut); err != nil {
		t.Fatalf("Run txt: %v", err)
	}
	if !strings.Contains(txtOut.String(), "RAM") || !strings.Contains(txtOut.String(), "16 GB") {
		t.Errorf("human table missing projected attribute:\n%s", txtOut.String())
	}
}

func TestSimilarCmdRanksAndAcceptsURL(t *testing.T) {
	gw := &multiSearchGateway{
		fakeGateway: fakeGateway{
			listing: map[int]domain.ListingDetail{
				79571154: {
					ID: 79571154, Title: `Laptop Lenovo i5 1235U 14"`, Price: 500, State: "used",
					Available: true, Status: "active", CategoryID: 39,
					Brand: domain.Ref{ID: 986, Name: "Lenovo"},
					Attributes: []domain.Attribute{
						{Code: "display-incha", Type: "string", Value: "14.1"},
						{Code: "ram", Type: "string", Value: "8 GB"},
					},
				},
				101: {
					ID: 101, Title: "Lenovo ThinkPad L14 i5 1235U", Price: 520, State: "used",
					Available: true, Status: "active", CategoryID: 39,
					Brand: domain.Ref{ID: 986, Name: "Lenovo"},
					Attributes: []domain.Attribute{
						{Code: "display-incha", Type: "string", Value: "14"},
						{Code: "ram", Type: "string", Value: "8 GB"},
					},
				},
				102: {
					ID: 102, Title: "HP 17 inch Celeron", Price: 450, State: "new",
					Available: true, Status: "active", CategoryID: 39,
					Brand: domain.Ref{ID: 200, Name: "HP"},
					Attributes: []domain.Attribute{
						{Code: "display-incha", Type: "string", Value: "17.3"},
					},
				},
			},
			result: domain.SearchResult{
				Ads: []domain.Ad{
					{ID: 79571154, Title: `Laptop Lenovo i5 1235U 14"`, Price: 500, BrandID: 986, State: "used", Available: true, Status: "active"},
					{ID: 102, Title: "HP 17 inch Celeron", Price: 450, BrandID: 200, State: "new", Available: true, Status: "active"},
					{ID: 101, Title: "Lenovo ThinkPad L14 i5 1235U", Price: 520, BrandID: 986, State: "used", Available: true, Status: "active"},
				},
				Meta: domain.SearchMeta{Total: 3, LastPage: 1},
			},
		},
	}

	var out bytes.Buffer
	code := Run(context.Background(), []string{
		"olx", "similar", "https://olx.ba/artikal/79571154",
		"--limit", "1", "--json",
	}, gw, &out)
	if code != 0 {
		t.Fatalf("Run exit code = %d", code)
	}
	var doc domain.SearchDocument
	if err := json.Unmarshal(out.Bytes(), &doc); err != nil {
		t.Fatalf("JSON: %v\n%s", err, out.String())
	}
	if len(doc.Items) != 1 || doc.Items[0].ID != 101 {
		t.Fatalf("similar items = %+v, want only ID 101 (excluding 79571154)", doc.Items)
	}
	if doc.Items[0].SimilarityScore == nil || *doc.Items[0].SimilarityScore <= 0 {
		t.Errorf("expected positive similarity_score, got %v", doc.Items[0].SimilarityScore)
	}
}

func TestSearchCategoryByNameAndNearSortOnly(t *testing.T) {
	gw := &fakeGateway{
		result: domain.SearchResult{
			Ads: []domain.Ad{
				{ID: 1, Title: "PS2 Sarajevo", Price: 30, CityID: 10, CityName: "Sarajevo", CityLat: 43.8563, CityLon: 18.4131, Available: true, Status: "active"},
				{ID: 2, Title: "PS2 Tuzla", Price: 35, CityID: 37, CityName: "Tuzla", CityLat: 44.5384, CityLon: 18.6671, Available: true, Status: "active"},
			},
			Meta: domain.SearchMeta{Total: 2, LastPage: 1},
		},
	}

	var out bytes.Buffer
	code := Run(context.Background(), []string{
		"olx", "search", "ps2",
		"-c", "Automobili",
		"--near", "44.5384,18.6671",
		"--sort-by", "distance",
		"--json",
	}, gw, &out)
	if code != 0 {
		t.Fatalf("Run exit code = %d", code)
	}
	if gw.gotQuery.CategoryID == nil || *gw.gotQuery.CategoryID != 18 {
		t.Fatalf("resolved category = %v, want 18", gw.gotQuery.CategoryID)
	}
	var doc domain.SearchDocument
	if err := json.Unmarshal(out.Bytes(), &doc); err != nil {
		t.Fatalf("JSON: %v\n%s", err, out.String())
	}
	if len(doc.Items) != 2 {
		t.Fatalf("expected both near and far items when --sort-by distance has no --radius, got %d", len(doc.Items))
	}
	if doc.Items[0].ID != 2 || doc.Items[1].ID != 1 {
		t.Fatalf("expected Tuzla (2) before Sarajevo (1), got %d then %d", doc.Items[0].ID, doc.Items[1].ID)
	}
}

func TestSearchDeliverySummaryAndRegexExclude(t *testing.T) {
	gw := &fakeGateway{
		result: domain.SearchResult{
			Ads: []domain.Ad{
				{ID: 1, Title: "PlayStation 2 slim", Price: 35, Available: true, Status: "active"},
				{ID: 2, Title: "PlayStation 2 neispravan", Price: 20, Available: true, Status: "active"},
				{ID: 3, Title: "PlayStation 2 fat", Price: 30, Available: true, Status: "active"},
			},
			Meta: domain.SearchMeta{Total: 3, LastPage: 1},
		},
		listing: map[int]domain.ListingDetail{
			1: {ID: 1, Title: "PlayStation 2 slim", Price: 35, Available: true, Status: "active", Shipping: "olx", Additional: domain.Additional{Description: "Sve ispravno, brza posta"}},
			2: {ID: 2, Title: "PlayStation 2 neispravan", Price: 20, Available: true, Status: "active", Shipping: "olx", Additional: domain.Additional{Description: "Za dijelove"}},
			3: {ID: 3, Title: "PlayStation 2 fat", Price: 30, Available: true, Status: "active", Additional: domain.Additional{Description: "Samo licno"}},
		},
	}

	var out bytes.Buffer
	code := Run(context.Background(), []string{
		"olx", "search", "ps2",
		"--delivery",
		"--summary",
		"--exclude-title", "/neisprav|dijelov/",
		"--json",
	}, gw, &out)
	if code != 0 {
		t.Fatalf("Run exit code = %d", code)
	}
	var payload struct {
		Items []map[string]any `json:"items"`
	}
	if err := json.Unmarshal(out.Bytes(), &payload); err != nil {
		t.Fatalf("JSON: %v\n%s", err, out.String())
	}
	if len(payload.Items) != 1 {
		t.Fatalf("items = %+v, want 1 item", payload.Items)
	}
	if payload.Items[0]["id"] != float64(1) {
		t.Errorf("id = %v, want 1", payload.Items[0]["id"])
	}
	if payload.Items[0]["delivery"] != true {
		t.Errorf("delivery = %v, want true", payload.Items[0]["delivery"])
	}
	if payload.Items[0]["description"] != "Sve ispravno, brza posta" {
		t.Errorf("description = %v", payload.Items[0]["description"])
	}
}

func TestSearchTitleRegexAndFastCount(t *testing.T) {
	gw := &fakeGateway{
		result: domain.SearchResult{
			Ads: []domain.Ad{
				{ID: 1, Title: "ThinkPad L14 i5-1235U", Price: 500, Available: true, Status: "active"},
				{ID: 2, Title: "Latitude 5420 i5-1135G7", Price: 500, Available: true, Status: "active"},
			},
			Meta: domain.SearchMeta{Total: 2, LastPage: 1},
		},
	}

	var out bytes.Buffer
	code := Run(context.Background(), []string{
		"olx", "search",
		"--title-regex", "/1235u/",
		"--json",
	}, gw, &out)
	if code != 0 {
		t.Fatalf("Run exit code = %d", code)
	}
	var payload struct {
		Items []map[string]any `json:"items"`
	}
	if err := json.Unmarshal(out.Bytes(), &payload); err != nil {
		t.Fatalf("JSON: %v\n%s", err, out.String())
	}
	if len(payload.Items) != 1 || payload.Items[0]["id"] != float64(1) {
		t.Fatalf("items = %+v, want only ID 1", payload.Items)
	}

	var countOut bytes.Buffer
	code = Run(context.Background(), []string{
		"olx", "search", "--fast-count",
	}, gw, &countOut)
	if code != 0 {
		t.Fatalf("fast-count exit code = %d", code)
	}
	if strings.TrimSpace(countOut.String()) != "2" {
		t.Errorf("fast-count = %q, want 2", countOut.String())
	}

	var idsOut bytes.Buffer
	code = Run(context.Background(), []string{
		"olx", "search", "--title-regex", "/1235u/", "--ids-only",
	}, gw, &idsOut)
	if code != 0 {
		t.Fatalf("ids-only exit code = %d", code)
	}
	if strings.TrimSpace(idsOut.String()) != "1" {
		t.Errorf("ids-only = %q, want 1", idsOut.String())
	}

	var jsonlOut bytes.Buffer
	code = Run(context.Background(), []string{
		"olx", "search", "--no-dedupe", "--jsonl",
	}, gw, &jsonlOut)
	if code != 0 {
		t.Fatalf("streaming jsonl exit code = %d", code)
	}
	if lines := strings.Count(strings.TrimSpace(jsonlOut.String()), "\n") + 1; lines != 2 {
		t.Errorf("streaming jsonl lines = %d, want 2\n%s", lines, jsonlOut.String())
	}

	// Both streaming (--no-dedupe) and buffered (default dedupe) --jsonl --slim
	// must omit per-item schema_version.
	for _, tc := range []struct {
		name string
		args []string
	}{
		{name: "streaming", args: []string{"olx", "search", "--no-dedupe", "--jsonl", "--slim"}},
		{name: "buffered", args: []string{"olx", "search", "--jsonl", "--slim"}},
	} {
		var slimOut bytes.Buffer
		if code := Run(context.Background(), tc.args, gw, &slimOut); code != 0 {
			t.Fatalf("%s jsonl --slim exit code = %d", tc.name, code)
		}
		for _, line := range strings.Split(strings.TrimSpace(slimOut.String()), "\n") {
			var obj map[string]any
			if err := json.Unmarshal([]byte(line), &obj); err != nil {
				t.Fatalf("%s invalid jsonl line %q: %v", tc.name, line, err)
			}
			if _, has := obj["schema_version"]; has {
				t.Errorf("%s jsonl --slim must omit schema_version, got %s", tc.name, line)
			}
		}
	}
}

func TestFieldsAutoHydrateUpdatedAtAndSellerUsername(t *testing.T) {
	gw := &fakeGateway{
		result: domain.SearchResult{
			Ads: []domain.Ad{
				{ID: 10, Title: "HP ZBook 15 G4", Price: 550, State: "used", UserType: "shop", BrandName: "HP", Available: true, Status: "active", Date: 1700007200},
			},
			Meta: domain.SearchMeta{Total: 1, LastPage: 1},
		},
		listing: map[int]domain.ListingDetail{
			10: {
				ID: 10, Title: "HP ZBook 15 G4", Price: 550, State: "used", Available: true, Status: "active",
				CreatedAt: 1700000000, Date: 1700007200,
				User:       domain.User{ID: 55, Username: "pcstore", Type: "shop"},
				Additional: domain.Additional{UpdatedAt: 1700003600},
			},
		},
	}

	var jsonOut bytes.Buffer
	code := Run(context.Background(), []string{
		"olx", "search", "zbook", "--fields", "id,updated_at,seller.username,seller_type", "--json",
	}, gw, &jsonOut)
	if code != 0 {
		t.Fatalf("Run exit code = %d", code)
	}
	var doc struct {
		Items []map[string]any `json:"items"`
	}
	if err := json.Unmarshal(jsonOut.Bytes(), &doc); err != nil {
		t.Fatalf("JSON: %v\n%s", err, jsonOut.String())
	}
	item := doc.Items[0]
	if item["updated_at"] == nil || item["updated_at"] == "" {
		t.Errorf("expected hydrated updated_at, got %#v", item)
	}
	seller, _ := item["seller"].(map[string]any)
	if seller["username"] != "pcstore" || seller["type"] != "shop" {
		t.Errorf("expected hydrated seller.username & seller.type, got %#v", item["seller"])
	}

	// Non-vehicle results should use compact general columns instead of car columns.
	var tblOut bytes.Buffer
	code = Run(context.Background(), []string{"olx", "search", "zbook"}, gw, &tblOut)
	if code != 0 {
		t.Fatalf("table Run exit code = %d", code)
	}
	tbl := tblOut.String()
	header := strings.SplitN(tbl, "\n", 2)[0]
	for _, unwanted := range []string{"YEAR", "FUEL", "KM", "CC", "KW", "REG"} {
		if strings.Contains(header, unwanted) {
			t.Errorf("non-vehicle table header should omit %s:\n%s", unwanted, tbl)
		}
	}
	for _, wanted := range []string{"BRAND", "STATE", "HP", "used"} {
		if !strings.Contains(tbl, wanted) {
			t.Errorf("non-vehicle table missing %s:\n%s", wanted, tbl)
		}
	}
}

func TestSimilarCmdQueryModeAndPriceStats(t *testing.T) {
	gw := &multiSearchGateway{
		fakeGateway: fakeGateway{
			result: domain.SearchResult{
				Ads: []domain.Ad{
					{ID: 1, Title: "HP ZBook 15 G4 i7-7700HQ", Price: 500, UserType: "private", Available: true, Status: "active"},
					{ID: 2, Title: "HP ZBook 15 G4 i7-7700HQ", Price: 600, UserType: "shop", Available: true, Status: "active"},
					{ID: 3, Title: "HP ZBook 15 G4 i7-7700HQ", Price: 450, UserType: "private", Available: false, Status: "sold"},
					{ID: 4, Title: "HP ZBook 15 G4 za dijelove neispravan", Price: 150, UserType: "private", Available: true, Status: "active"},
				},
				Meta: domain.SearchMeta{Total: 4, LastPage: 1},
			},
			listing: map[int]domain.ListingDetail{
				1: {ID: 1, Title: "HP ZBook 15 G4 i7-7700HQ", Price: 500, Available: true, Status: "active", User: domain.User{Type: "private"}},
				2: {ID: 2, Title: "HP ZBook 15 G4 i7-7700HQ", Price: 600, Available: true, Status: "active", User: domain.User{Type: "shop"}},
				3: {ID: 3, Title: "HP ZBook 15 G4 i7-7700HQ", Price: 450, Available: false, Status: "sold", User: domain.User{Type: "private"}},
			},
		},
	}

	var out bytes.Buffer
	code := Run(context.Background(), []string{
		"olx", "similar",
		"--query", "HP ZBook 15 G4 i7-7700HQ",
		"--include-sold",
		"--exclude-noise",
		"--price-stats",
		"--json",
	}, gw, &out)
	if code != 0 {
		t.Fatalf("Run exit code = %d", code)
	}
	var doc domain.SearchDocument
	if err := json.Unmarshal(out.Bytes(), &doc); err != nil {
		t.Fatalf("JSON: %v\n%s", err, out.String())
	}
	if len(doc.Items) != 3 {
		t.Fatalf("expected 3 non-noise items, got %d", len(doc.Items))
	}
	ps := doc.Meta.PriceStats
	if ps == nil || ps.Count != 3 || ps.Median != 500 || ps.Sold == nil || ps.Sold.Median != 450 || ps.Shop == nil || ps.Shop.Median != 600 {
		t.Fatalf("unexpected price_stats: %+v", ps)
	}
}

func TestRelativeAgeColumnAndSchemaPreservation(t *testing.T) {
	now := time.Now().UTC()
	strPtr := func(s string) *string { return &s }
	ts := func(d time.Duration) *string {
		return strPtr(now.Add(d).Format(time.RFC3339))
	}

	opts := renderOptions{Currency: domain.CurrencyKM}

	t.Run("tableField age buckets and edge cases", func(t *testing.T) {
		cases := []struct {
			name      string
			createdAt *string
			want      string
		}{
			{name: "nil", createdAt: nil, want: "—"},
			{name: "empty", createdAt: strPtr(""), want: "—"},
			{name: "future clock skew", createdAt: ts(2 * time.Hour), want: "<1h"},
			{name: "under 1h", createdAt: ts(-25 * time.Minute), want: "<1h"},
			{name: "hours", createdAt: ts(-3*time.Hour - 15*time.Minute), want: "3h"},
			{name: "days", createdAt: ts(-2*24*time.Hour - 2*time.Hour), want: "2d"},
			{name: "months", createdAt: ts(-122 * 24 * time.Hour), want: "4m"},
			{name: "years", createdAt: ts(-400 * 24 * time.Hour), want: "1y"},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				item := domain.SearchItem{ID: 1, Title: "Car", CreatedAt: tc.createdAt}
				if got := tableField(item, "age", opts); got != tc.want {
					t.Errorf("tableField(age) = %q, want %q", got, tc.want)
				}
			})
		}
	})

	t.Run("printAds --fields age renders AGE header and compact durations", func(t *testing.T) {
		items := []domain.SearchItem{
			{ID: 1, Title: "Golf 3h", Price: domain.PriceInfo{Amount: 10000}, CreatedAt: ts(-3*time.Hour - 10*time.Minute)},
			{ID: 2, Title: "Golf 2d", Price: domain.PriceInfo{Amount: 11000}, CreatedAt: ts(-2*24*time.Hour - time.Hour)},
			{ID: 3, Title: "Golf 4m", Price: domain.PriceInfo{Amount: 12000}, CreatedAt: ts(-122 * 24 * time.Hour)},
			{ID: 4, Title: "Golf 1y", Price: domain.PriceInfo{Amount: 13000}, CreatedAt: ts(-400 * 24 * time.Hour)},
			{ID: 5, Title: "Golf skew", Price: domain.PriceInfo{Amount: 14000}, CreatedAt: ts(30 * time.Minute)},
			{ID: 6, Title: "Golf nil", Price: domain.PriceInfo{Amount: 15000}, CreatedAt: nil},
		}
		var buf bytes.Buffer
		printAds(&buf, items, domain.PageStats{CurrentPage: 1, Pages: 1, Total: 6}, "olx search", opts, []string{"id", "title", "age"}, true)
		out := buf.String()
		lines := strings.Split(strings.TrimSpace(out), "\n")
		if len(lines) < 7 {
			t.Fatalf("expected header + 6 rows, got:\n%s", out)
		}
		if !strings.Contains(lines[0], "AGE") {
			t.Errorf("expected AGE column header, got %q", lines[0])
		}
		wantVals := []string{"3h", "2d", "4m", "1y", "<1h", "—"}
		for i, want := range wantVals {
			if !strings.Contains(lines[i+1], want) {
				t.Errorf("row %d (%q) missing %q", i+1, lines[i+1], want)
			}
		}
	})

	t.Run("default table uses AGE while JSON and JSONL retain ISO timestamps", func(t *testing.T) {
		twoDaysAgo := now.Add(-2*24*time.Hour - time.Hour).Truncate(time.Second)
		gw := &fakeGateway{
			result: domain.SearchResult{
				Ads: []domain.Ad{
					{
						ID: 55, Title: "VW Golf 7", Price: 18500, Year: intPtr(2016),
						Available: true, Status: "active", Date: twoDaysAgo.Unix(),
					},
				},
				Meta: domain.SearchMeta{Total: 1, LastPage: 1, CurrentPage: 1, PerPage: 40},
			},
		}

		var tblOut bytes.Buffer
		if code := Run(context.Background(), []string{"olx", "search", "golf"}, gw, &tblOut); code != 0 {
			t.Fatalf("table Run exit code = %d\n%s", code, tblOut.String())
		}
		tblLines := strings.Split(strings.TrimSpace(tblOut.String()), "\n")
		if !strings.Contains(tblLines[0], "AGE") || strings.Contains(tblLines[0], "DATE") {
			t.Errorf("default table header should use AGE instead of DATE, got %q", tblLines[0])
		}
		if !strings.Contains(tblLines[1], "2d") {
			t.Errorf("default table row should contain relative age 2d, got %q", tblLines[1])
		}

		wantISO := twoDaysAgo.UTC().Format(time.RFC3339)

		var jsonOut bytes.Buffer
		if code := Run(context.Background(), []string{"olx", "search", "golf", "--json"}, gw, &jsonOut); code != 0 {
			t.Fatalf("json Run exit code = %d\n%s", code, jsonOut.String())
		}
		var doc struct {
			Items []map[string]any `json:"items"`
		}
		if err := json.Unmarshal(jsonOut.Bytes(), &doc); err != nil {
			t.Fatalf("decode json: %v", err)
		}
		if doc.Items[0]["created_at"] != nil {
			t.Errorf("unhydrated json created_at = %#v, want nil (must not swap with bumped_at)", doc.Items[0]["created_at"])
		}
		if doc.Items[0]["bumped_at"] != wantISO || doc.Items[0]["refreshed_at"] != wantISO {
			t.Errorf("json bumped_at/refreshed_at = %#v / %#v, want %q", doc.Items[0]["bumped_at"], doc.Items[0]["refreshed_at"], wantISO)
		}
		if _, hasAge := doc.Items[0]["age"]; hasAge {
			t.Errorf("default schema v1 json should not inject derived age field, got %#v", doc.Items[0])
		}

		var jsonlOut bytes.Buffer
		if code := Run(context.Background(), []string{"olx", "search", "golf", "--jsonl"}, gw, &jsonlOut); code != 0 {
			t.Fatalf("jsonl Run exit code = %d\n%s", code, jsonlOut.String())
		}
		var lineItem map[string]any
		if err := json.Unmarshal([]byte(strings.Split(strings.TrimSpace(jsonlOut.String()), "\n")[0]), &lineItem); err != nil {
			t.Fatalf("decode jsonl: %v", err)
		}
		if lineItem["created_at"] != nil {
			t.Errorf("unhydrated jsonl created_at = %#v, want nil", lineItem["created_at"])
		}
		if lineItem["bumped_at"] != wantISO || lineItem["refreshed_at"] != wantISO {
			t.Errorf("jsonl bumped_at/refreshed_at = %#v / %#v, want %q", lineItem["bumped_at"], lineItem["refreshed_at"], wantISO)
		}
	})
}
