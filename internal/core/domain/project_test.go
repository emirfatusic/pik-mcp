package domain

import (
	"encoding/json"
	"testing"
	"time"
)

func TestPruneCategories(t *testing.T) {
	cats := []Category{
		{
			ID: 1, Name: "Vozila",
			SubCategories: []Category{
				{
					ID: 18, Name: "Automobili",
					SubCategories: []Category{{ID: 180, Name: "Oldtimeri"}},
				},
			},
		},
		{ID: 2, Name: "Nekretnine"},
	}

	d0, ok := PruneCategories(cats, 0, 0)
	if !ok || len(d0) != 2 || len(d0[0].SubCategories) != 0 {
		t.Fatalf("maxDepth=0 failed: ok=%v, %+v", ok, d0)
	}

	d1, ok := PruneCategories(cats, 0, 1)
	if !ok || len(d1[0].SubCategories) != 1 || len(d1[0].SubCategories[0].SubCategories) != 0 {
		t.Fatalf("maxDepth=1 failed: ok=%v, %+v", ok, d1)
	}

	sub, ok := PruneCategories(cats, 1, 0)
	if !ok || len(sub) != 1 || sub[0].ID != 18 || len(sub[0].SubCategories) != 0 {
		t.Fatalf("parentID=1 maxDepth=0 failed: ok=%v, %+v", ok, sub)
	}

	if _, ok := PruneCategories(cats, 9999, 1); ok {
		t.Fatal("expected ok=false for missing parentID")
	}
}

func TestShapeSearchDocumentCompactAndFields(t *testing.T) {
	year := 2015
	doc := SearchDocument{
		SchemaVersion: SchemaVersion,
		Items: []SearchItem{
			{
				SchemaVersion: SchemaVersion,
				ID:            42,
				Title:         "Golf 7",
				URL:           "https://olx.ba/artikal/42",
				Year:          &year,
				Price:         PriceInfo{Amount: 18000, Currency: CurrencyKM, AmountEUR: 9203.25},
				Images:        []string{"https://img.example/1.jpg"},
				PhotoCount:    1,
				Available:     true,
				Status:        "active",
			},
		},
		Meta: PageStats{Total: 1, Pages: 1, CurrentPage: 1, PerPage: 20, Fetched: 1},
	}

	compactVal, err := ShapeSearchDocument(doc, nil, true)
	if err != nil {
		t.Fatalf("ShapeSearchDocument compact: %v", err)
	}
	raw, _ := json.Marshal(compactVal)
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatalf("unmarshal compact: %v", err)
	}
	items := m["items"].([]any)
	item := items[0].(map[string]any)
	if _, has := item["km"]; has {
		t.Errorf("expected null km field to be omitted in compact mode: %v", item)
	}
	if _, has := item["images"]; has {
		t.Errorf("expected images array to be omitted in compact mode: %v", item)
	}
	if _, has := item["schema_version"]; has {
		t.Errorf("expected nested schema_version to be omitted in compact mode: %v", item)
	}
	if int(item["year"].(float64)) != 2015 {
		t.Errorf("expected year=2015 preserved, got %v", item["year"])
	}

	projVal, err := ShapeSearchDocument(doc, []string{"id", "title", "price.amount"}, true)
	if err != nil {
		t.Fatalf("ShapeSearchDocument fields: %v", err)
	}
	pm := projVal.(map[string]any)
	pitems := pm["items"].([]any)
	pi := pitems[0].(map[string]any)
	if len(pi) != 3 || pi["title"] != "Golf 7" {
		t.Fatalf("unexpected projected item: %v", pi)
	}
}

func TestCompactDetailDoc(t *testing.T) {
	d := &DetailDoc{
		SchemaVersion: SchemaVersion,
		ID:            10,
		Title:         "Listing",
		Slug:          "listing-10",
		Seller: SellerInfo{
			Type:     SellerShop,
			Username: "shop1",
			Medals:   []Medal{{Type: "badge", Text: "Gold"}},
		},
		Cities: []CityInfo{{ID: 120, Name: "Tuzla"}},
		City:   &CityInfo{ID: 120, Name: "Tuzla"},
		Images: []string{"https://img.example/1.jpg"},
	}

	compact, err := CompactDetailDoc(d, nil, false)
	if err != nil {
		t.Fatalf("CompactDetailDoc: %v", err)
	}
	m := compact.(map[string]any)
	if _, has := m["slug"]; has {
		t.Errorf("expected slug omitted in compact DetailDoc")
	}
	if _, has := m["cities"]; has {
		t.Errorf("expected single-entry cities omitted in compact DetailDoc")
	}
	seller := m["seller"].(map[string]any)
	if _, has := seller["medals"]; has {
		t.Errorf("expected seller medals omitted in compact DetailDoc")
	}
	if _, has := m["images"]; !has {
		t.Errorf("expected images preserved in compact DetailDoc")
	}

	fullVal, err := CompactDetailDoc(d, nil, true)
	if err != nil {
		t.Fatalf("CompactDetailDoc full: %v", err)
	}
	fd := fullVal.(DetailDoc)
	if len(fd.Seller.Medals) != 1 || fd.Slug != "listing-10" {
		t.Fatalf("expected full DetailDoc to keep medals and slug: %+v", fd)
	}
}

func TestFlatTechFieldAliasesProjection(t *testing.T) {
	ram := 32
	ssd := 512
	gen := 9
	doc := SearchDocument{
		SchemaVersion: SchemaVersion,
		Items: []SearchItem{
			{
				ID:    100,
				Title: "Dell Latitude 5401",
				Price: PriceInfo{Amount: 540, Currency: CurrencyKM},
				Tech: &TechSpecs{
					CPUVendor: "intel",
					CPUTier:   "i7",
					CPUModel:  "i7-9850H",
					CPUGen:    &gen,
					RAMGB:     &ram,
					SSDGB:     &ssd,
				},
			},
		},
		Meta: PageStats{Total: 1, Pages: 1, CurrentPage: 1, PerPage: 40, Fetched: 1},
	}

	fields := SplitFields("id,title,ram_gb,ssd_gb,cpu_model,cpu_gen,cpu")
	projVal, err := ShapeSearchDocument(doc, fields, true)
	if err != nil {
		t.Fatalf("ShapeSearchDocument: %v", err)
	}
	pm := projVal.(map[string]any)
	items := pm["items"].([]any)
	item := items[0].(map[string]any)
	tech, ok := item["tech"].(map[string]any)
	if !ok {
		t.Fatalf("expected nested tech map in projected item, got %v", item)
	}
	if int(tech["ram_gb"].(float64)) != 32 || int(tech["ssd_gb"].(float64)) != 512 || tech["cpu_model"] != "i7-9850H" || int(tech["cpu_gen"].(float64)) != 9 || tech["cpu"] != "i7-9850H" {
		t.Fatalf("unexpected projected tech fields: %v", tech)
	}
}

func TestSlimItemDataOmitsSchemaVersionAndImages(t *testing.T) {
	item := SearchItem{
		SchemaVersion: SchemaVersion,
		ID:            7,
		Title:         "ThinkPad T590",
		Images:        []string{"https://img.example/1.jpg"},
		Available:     true,
	}

	slimmed, err := SlimItemData(item, false)
	if err != nil {
		t.Fatalf("SlimItemData: %v", err)
	}
	m, ok := slimmed.(map[string]any)
	if !ok {
		t.Fatalf("expected map[string]any, got %T", slimmed)
	}
	if _, has := m["schema_version"]; has {
		t.Errorf("expected schema_version omitted in SlimItemData, got %v", m)
	}
	if _, has := m["images"]; has {
		t.Errorf("expected images omitted in SlimItemData, got %v", m)
	}
	if m["title"] != "ThinkPad T590" {
		t.Errorf("expected title preserved, got %v", m["title"])
	}
}

func TestRelativeAgeAndProjection(t *testing.T) {
	now := time.Date(2026, 11, 22, 12, 0, 0, 0, time.UTC)

	cases := []struct {
		name   string
		ts     string
		want   string
		wantOK bool
	}{
		{name: "empty", ts: "", want: "", wantOK: false},
		{name: "invalid", ts: "not-a-timestamp", want: "", wantOK: false},
		{name: "future clock skew", ts: now.Add(2 * time.Hour).Format(time.RFC3339), want: "<1h", wantOK: true},
		{name: "under one hour", ts: now.Add(-45 * time.Minute).Format(time.RFC3339), want: "<1h", wantOK: true},
		{name: "hours", ts: now.Add(-3*time.Hour - 20*time.Minute).Format(time.RFC3339), want: "3h", wantOK: true},
		{name: "23 hours", ts: now.Add(-23 * time.Hour).Format(time.RFC3339), want: "23h", wantOK: true},
		{name: "days", ts: now.Add(-2*24*time.Hour - 5*time.Hour).Format(time.RFC3339), want: "2d", wantOK: true},
		{name: "29 days", ts: now.Add(-29 * 24 * time.Hour).Format(time.RFC3339), want: "29d", wantOK: true},
		{name: "1 month", ts: now.Add(-30 * 24 * time.Hour).Format(time.RFC3339), want: "1m", wantOK: true},
		{name: "4 months", ts: now.Add(-120 * 24 * time.Hour).Format(time.RFC3339), want: "4m", wantOK: true},
		{name: "1 year", ts: now.Add(-365 * 24 * time.Hour).Format(time.RFC3339), want: "1y", wantOK: true},
		{name: "2 years", ts: now.Add(-750 * 24 * time.Hour).Format(time.RFC3339), want: "2y", wantOK: true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := RelativeAge(tc.ts, now)
			if ok != tc.wantOK || got != tc.want {
				t.Errorf("RelativeAge(%q) = (%q, %v), want (%q, %v)", tc.ts, got, ok, tc.want, tc.wantOK)
			}
		})
	}

	// Projecting age in JSON works from created_at, and handles nil created_at.
	recent := time.Now().UTC().Add(-48 * time.Hour).Format(time.RFC3339)
	doc := SearchDocument{
		SchemaVersion: SchemaVersion,
		Items: []SearchItem{
			{ID: 1, Title: "With Date", CreatedAt: &recent},
			{ID: 2, Title: "Without Date", CreatedAt: nil},
		},
	}
	projected, err := ProjectItems(doc.Items, []string{"id", "age"})
	if err != nil {
		t.Fatalf("ProjectItems: %v", err)
	}
	if projected[0]["age"] != "2d" {
		t.Errorf("projected[0][age] = %#v, want \"2d\"", projected[0]["age"])
	}
	if val, exists := projected[1]["age"]; !exists || val != nil {
		t.Errorf("projected[1][age] = (%#v, exists=%v), want (nil, true)", val, exists)
	}
}
