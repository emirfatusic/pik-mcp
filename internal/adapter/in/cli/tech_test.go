package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/mustafaGlobal/pik-mcp/internal/core/domain"
)

func TestSearchTechFiltersAndTableColumns(t *testing.T) {
	gw := &fakeGateway{
		result: domain.SearchResult{
			Ads: []domain.Ad{
				{
					ID: 1, CategoryID: 39, Price: 550, State: "used", Available: true, Status: "active",
					Title: `Lenovo ThinkPad T14 i5-1135G7 16GB DDR4 512GB NVMe 14" FHD`,
				},
				{
					ID: 2, CategoryID: 39, Price: 320, State: "used", Available: true, Status: "active",
					Title: `Lenovo ThinkPad T480 i5-8350U 8GB DDR4 256GB SSD 14"`,
				},
				{
					ID: 3, CategoryID: 39, Price: 590, State: "used", Available: true, Status: "active",
					Title: `HP 255 G10 Ryzen 7 5825U 16GB DDR4 512GB NVMe 15.6" FHD`,
				},
			},
			Meta: domain.SearchMeta{Total: 3, LastPage: 1, CurrentPage: 1, PerPage: 40},
		},
	}

	// Table output with tech filters should show CPU/RAM/SSD columns and keep only matching rows.
	var tableBuf bytes.Buffer
	code := Run(context.Background(), []string{
		"pik", "search", "-c", "39",
		"--min-ram", "16",
		"--min-ssd", "512",
		"--ram-type", "ddr4",
		"--min-cpu-gen", "11",
		"--no-link",
	}, gw, &tableBuf)
	if code != 0 {
		t.Fatalf("search table exit code = %d, output:\n%s", code, tableBuf.String())
	}
	out := tableBuf.String()
	headerLine, _, _ := strings.Cut(out, "\n")
	for _, want := range []string{"CPU", "RAM", "SSD", "i5-1135G7", "Ryzen 7 5825U", "16GB", "512GB"} {
		if !strings.Contains(out, want) {
			t.Errorf("expected %q in laptop table output:\n%s", want, out)
		}
	}
	for _, forbid := range []string{"YEAR", "KM", "FUEL"} {
		if strings.Contains(headerLine, forbid) {
			t.Errorf("unexpected column %q in laptop table header:\n%s", forbid, headerLine)
		}
	}
	if strings.Contains(out, "T480") {
		t.Errorf("unexpected filtered-out ad T480 in laptop table output:\n%s", out)
	}

	// Field projection of derived tech fields in JSON.
	var jsonBuf bytes.Buffer
	code = Run(context.Background(), []string{
		"pik", "search", "-c", "39",
		"--cpu", "i5",
		"--min-ram", "16",
		"--json",
		"--fields", "id,price,tech.cpu_model,tech.ram_gb,tech.ssd_gb,title",
	}, gw, &jsonBuf)
	if code != 0 {
		t.Fatalf("search json projection exit code = %d, output:\n%s", code, jsonBuf.String())
	}
	var doc struct {
		Items []struct {
			ID   int `json:"id"`
			Tech struct {
				CPUModel string `json:"cpu_model"`
				RAMGB    int    `json:"ram_gb"`
				SSDGB    int    `json:"ssd_gb"`
			} `json:"tech"`
		} `json:"items"`
	}
	if err := json.Unmarshal(jsonBuf.Bytes(), &doc); err != nil {
		t.Fatalf("unmarshal json: %v\n%s", err, jsonBuf.String())
	}
	if len(doc.Items) != 1 || doc.Items[0].ID != 1 {
		t.Fatalf("got %+v, want single item ID 1", doc.Items)
	}
	if doc.Items[0].Tech.CPUModel != "i5-1135G7" || doc.Items[0].Tech.RAMGB != 16 || doc.Items[0].Tech.SSDGB != 512 {
		t.Errorf("unexpected projected tech: %+v", doc.Items[0].Tech)
	}
}

func TestSearchVehicleTableUntouched(t *testing.T) {
	car := domain.Ad{
		ID: 10, CategoryID: 18, Price: 15000, State: "used", Available: true, Status: "active",
		Title: "VW Golf 7 1.6 TDI",
		Special: []domain.SpecialLabel{
			{Label: "Godište", Value: 2015},
			{Label: "Kilometraža", Value: 190000},
			{Label: "Gorivo", Value: "Dizel"},
		},
	}
	car.Enrich()
	gw := &fakeGateway{
		result: domain.SearchResult{
			Ads:  []domain.Ad{car},
			Meta: domain.SearchMeta{Total: 1, LastPage: 1, CurrentPage: 1, PerPage: 40},
		},
	}

	var buf bytes.Buffer
	if code := Run(context.Background(), []string{"pik", "search", "-c", "18", "--no-link"}, gw, &buf); code != 0 {
		t.Fatalf("vehicle search exit code = %d, output:\n%s", code, buf.String())
	}
	out := buf.String()
	for _, want := range []string{"YEAR", "KM", "FUEL", "2015", "dizel"} {
		if !strings.Contains(out, want) {
			t.Errorf("expected %q in vehicle table:\n%s", want, out)
		}
	}
	for _, forbid := range []string{"CPU", "RAM", "SSD"} {
		if strings.Contains(out, forbid) {
			t.Errorf("unexpected %q in vehicle table:\n%s", forbid, out)
		}
	}
}

func TestSearchFlatTechFieldsAndORTotalDedup(t *testing.T) {
	gw := &fakeGateway{
		result: domain.SearchResult{
			Ads: []domain.Ad{
				{
					ID: 1, CategoryID: 39, Price: 540, State: "used", Available: true, Status: "active",
					Title: `Laptop Dell latitude 5401, i7-9850h, 32gb ddr4, 512gb m.2.`,
				},
			},
			Meta: domain.SearchMeta{Total: 1, LastPage: 1, CurrentPage: 1, PerPage: 40},
		},
	}

	// Flat field aliases in table output.
	var tableBuf bytes.Buffer
	code := Run(context.Background(), []string{
		"pik", "search", "-c", "39",
		"--fields", "id,title,price,ram_gb,ssd_gb,cpu_model,cpu_gen",
	}, gw, &tableBuf)
	if code != 0 {
		t.Fatalf("table exit code = %d, output:\n%s", code, tableBuf.String())
	}
	out := tableBuf.String()
	for _, want := range []string{"RAM", "SSD", "CPU", "GEN", "32GB", "512GB", "i7-9850H", "9"} {
		if !strings.Contains(out, want) {
			t.Errorf("expected %q in flat --fields table output:\n%s", want, out)
		}
	}

	// Flat field aliases + OR query deduplicated meta.total in JSON output.
	var jsonBuf bytes.Buffer
	code = Run(context.Background(), []string{
		"pik", "search", "32GB | 32 GB", "-c", "39",
		"--fields", "id,price,ram_gb,ssd_gb,cpu_model,cpu_gen",
		"--json",
	}, gw, &jsonBuf)
	if code != 0 {
		t.Fatalf("json exit code = %d, output:\n%s", code, jsonBuf.String())
	}
	var doc struct {
		Items []struct {
			ID   int `json:"id"`
			Tech struct {
				CPUModel string `json:"cpu_model"`
				CPUGen   int    `json:"cpu_gen"`
				RAMGB    int    `json:"ram_gb"`
				SSDGB    int    `json:"ssd_gb"`
			} `json:"tech"`
		} `json:"items"`
		Meta struct {
			Total   int `json:"total"`
			Fetched int `json:"fetched"`
		} `json:"meta"`
	}
	if err := json.Unmarshal(jsonBuf.Bytes(), &doc); err != nil {
		t.Fatalf("unmarshal json: %v\n%s", err, jsonBuf.String())
	}
	if len(doc.Items) != 1 || doc.Items[0].Tech.RAMGB != 32 || doc.Items[0].Tech.SSDGB != 512 || doc.Items[0].Tech.CPUModel != "i7-9850H" || doc.Items[0].Tech.CPUGen != 9 {
		t.Fatalf("unexpected projected tech item: %+v", doc.Items)
	}
	if doc.Meta.Total != 1 || doc.Meta.Fetched != 1 {
		t.Fatalf("expected deduplicated meta.total=1 fetched=1 for OR search, got total=%d fetched=%d", doc.Meta.Total, doc.Meta.Fetched)
	}
}

func TestPrintPaginationMultiPageAllAndPartial(t *testing.T) {
	var allBuf bytes.Buffer
	printPagination(&allBuf, domain.PageStats{
		Total: 111, Pages: 3, CurrentPage: 3, PagesFetched: 3, Fetched: 111,
	}, "pik search Lenovo -c 39")
	gotAll := allBuf.String()
	if !strings.Contains(gotAll, "all 3 pages — 111 results") {
		t.Errorf("expected 'all 3 pages' summary, got:\n%s", gotAll)
	}
	if strings.Contains(gotAll, "next page:") || strings.Contains(gotAll, "prev page:") {
		t.Errorf("expected no next/prev page hints when all pages fetched, got:\n%s", gotAll)
	}

	var partialBuf bytes.Buffer
	printPagination(&partialBuf, domain.PageStats{
		Total: 200, Pages: 5, CurrentPage: 2, PagesFetched: 2, Fetched: 80,
	}, "pik search Lenovo -c 39")
	gotPartial := partialBuf.String()
	if !strings.Contains(gotPartial, "pages 1–2/5 — 200 results (80 fetched)") {
		t.Errorf("expected partial multi-page summary, got:\n%s", gotPartial)
	}
	if !strings.Contains(gotPartial, "next page: pik search Lenovo -c 39 -p 3") {
		t.Errorf("expected next page hint -p 3, got:\n%s", gotPartial)
	}
	if strings.Contains(gotPartial, "prev page:") {
		t.Errorf("expected no prev page hint starting from page 1, got:\n%s", gotPartial)
	}
}

func TestSearchORPaginationAndSortByHint(t *testing.T) {
	gw := &fakeGateway{
		result: domain.SearchResult{
			Ads:  []domain.Ad{{ID: 1, CategoryID: 39, Title: "ThinkPad L490", Price: 350, Available: true, Status: "active"}},
			Meta: domain.SearchMeta{CurrentPage: 1, LastPage: 4, PerPage: 40, Total: 150},
		},
	}
	var out bytes.Buffer
	code := Run(context.Background(), []string{
		"pik", "search", "ThinkPad | Latitude", "-c", "39",
		"--sort-by", "created", "--per-page", "40",
	}, gw, &out)
	if code != 0 {
		t.Fatalf("exit code = %d, output:\n%s", code, out.String())
	}
	got := out.String()
	if !strings.Contains(got, "page 1/4 — 300 results (1 fetched)") {
		t.Errorf("expected multi-page OR pagination summary, got:\n%s", got)
	}
	if !strings.Contains(got, "next page:") || !strings.Contains(got, "--sort-by created") || strings.Contains(got, "--sort-by created_at") {
		t.Errorf("expected next page hint with '--sort-by created', got:\n%s", got)
	}
}

func TestPrintPaginationShowsMatchedCountWhenFiltered(t *testing.T) {
	var singleBuf bytes.Buffer
	printPagination(&singleBuf, domain.PageStats{
		Total: 5, Pages: 1, CurrentPage: 1, Fetched: 5, Matched: 1, Returned: 1,
	}, "pik search OnePlus -c 31 --exclude-noise")
	if got := singleBuf.String(); !strings.Contains(got, "page 1/1 — 5 results (1 matched)") {
		t.Errorf("expected '(1 matched)' on filtered single-page footer, got:\n%s", got)
	}

	var multiBuf bytes.Buffer
	printPagination(&multiBuf, domain.PageStats{
		Total: 200, Pages: 5, CurrentPage: 2, PagesFetched: 2, Fetched: 80, Matched: 35, Returned: 35,
	}, "pik search Lenovo -c 39 --exclude-noise")
	if got := multiBuf.String(); !strings.Contains(got, "pages 1–2/5 — 200 results (80 fetched, 35 matched)") {
		t.Errorf("expected '(80 fetched, 35 matched)' on filtered multi-page footer, got:\n%s", got)
	}

	var singularBuf bytes.Buffer
	printPagination(&singularBuf, domain.PageStats{
		Total: 1, Pages: 1, CurrentPage: 1, Fetched: 1, Matched: 1, Returned: 1,
	}, "pik search Ps2 -c 292")
	if got := singularBuf.String(); !strings.Contains(got, "page 1/1 — 1 result\n") {
		t.Errorf("expected singular '1 result' on single-result footer, got:\n%s", got)
	}
}

func TestHasVehicleFieldsIgnoresNonVehicleCategories(t *testing.T) {
	kw := 850
	items := []domain.SearchItem{
		{
			ID:       77728165,
			Title:    "Cooler Master V850 neispravan",
			Category: &domain.Ref{ID: 147, Name: "Napojne jedinice"},
			PowerKW:  &kw,
		},
	}
	if hasVehicleFields(items) {
		t.Fatal("non-vehicle category item should not trigger vehicle table columns")
	}

	carItems := []domain.SearchItem{
		{
			ID:       1,
			Title:    "VW Golf 7",
			Category: &domain.Ref{ID: 18, Name: "Automobili"},
			PowerKW:  &kw,
		},
	}
	if !hasVehicleFields(carItems) {
		t.Fatal("vehicle category item with PowerKW should trigger vehicle table columns")
	}
}
