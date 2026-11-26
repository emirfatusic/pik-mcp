package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mustafaGlobal/pik-mcp/internal/core/domain"
)

func TestCompareCmdHumanOnlyDiffAndJSON(t *testing.T) {
	gw := &fakeGateway{
		attrs: []domain.CategoryAttribute{
			{ID: 1, Type: "number", Name: "godiste", DisplayName: "Godište"},
			{ID: 2, Type: "enum", Name: "gorivo", DisplayName: "Gorivo"},
		},
		listing: map[int]domain.ListingDetail{
			10: {
				ID: 10, Title: "Golf 7 TDI", Price: 18500, CategoryID: 18,
				Available: true, Status: "active", State: "used", Views: 120,
				Cities: []domain.City{{ID: 1, Name: "Sarajevo", Location: domain.Coordinates{Lat: "43.8563", Lon: "18.4131"}}},
				User:   domain.User{Username: "auto1", Type: "shop", PhoneVerified: true},
				Attributes: []domain.Attribute{
					{Code: "godiste", Name: "Godište", Value: "2016"},
					{Code: "gorivo", Name: "Gorivo", Value: "Dizel"},
				},
			},
			20: {
				ID: 20, Title: "Golf 7.5 TDI", Price: 22000, CategoryID: 18,
				Available: true, Status: "active", State: "used", Views: 80,
				Cities: []domain.City{{ID: 2, Name: "Tuzla", Location: domain.Coordinates{Lat: "44.5384", Lon: "18.6671"}}},
				User:   domain.User{Username: "priv2", Type: "private", PhoneVerified: false},
				Attributes: []domain.Attribute{
					{Code: "godiste", Name: "Godište", Value: "2019"},
					{Code: "gorivo", Name: "Gorivo", Value: "Dizel"},
				},
			},
		},
	}

	// 1. Human table output with --no-color and --only-diff.
	var tableOut bytes.Buffer
	code := Run(context.Background(), []string{
		"pik", "compare", "10", "https://olx.ba/artikal/20", "--only-diff", "--no-color",
	}, gw, &tableOut)
	if code != 0 {
		t.Fatalf("compare exited %d: %s", code, tableOut.String())
	}
	got := tableOut.String()
	for _, want := range []string{
		"Attribute",
		"#1 Golf 7 TDI (10)",
		"#2 Golf 7.5 TDI (20)",
		"18.500 KM *",
		"22.000 KM",
		"2019 *",
		"Sarajevo",
		"Tuzla",
		"Links:",
		"https://olx.ba/artikal/10",
		"https://olx.ba/artikal/20",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("table output missing %q:\n%s", want, got)
		}
	}
	// Equal attribute "Gorivo" must be hidden by --only-diff.
	if strings.Contains(got, "Gorivo") {
		t.Errorf("--only-diff should omit equal row Gorivo:\n%s", got)
	}
	// --no-color must not emit ANSI escape sequences.
	if strings.Contains(got, "\x1b[") {
		t.Errorf("--no-color output contains ANSI escapes:\n%q", got)
	}

	// 2. JSON output schema validation.
	var jsonOut bytes.Buffer
	code = Run(context.Background(), []string{
		"pik", "compare", "10", "20", "--json", "--near", "43.8563,18.4131",
	}, gw, &jsonOut)
	if code != 0 {
		t.Fatalf("compare --json exited %d", code)
	}
	var doc domain.CompareDocument
	if err := json.Unmarshal(jsonOut.Bytes(), &doc); err != nil {
		t.Fatalf("invalid JSON: %v\n%s", err, jsonOut.String())
	}
	if doc.SchemaVersion != domain.SchemaVersion {
		t.Errorf("schema_version = %d, want %d", doc.SchemaVersion, domain.SchemaVersion)
	}
	if len(doc.Listings) != 2 || doc.Listings[0].ID != 10 || doc.Listings[1].ID != 20 {
		t.Errorf("unexpected listings: %+v", doc.Listings)
	}
	hasDist := false
	for _, r := range doc.Rows {
		if r.Key == "distance_km" {
			hasDist = true
		}
	}
	if !hasDist {
		t.Errorf("expected distance_km row when --near is set")
	}

	// 3. CSV output via --ids-file.
	idsPath := filepath.Join(t.TempDir(), "ids.txt")
	if err := os.WriteFile(idsPath, []byte("# candidate listings\n10\n20\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	var csvOut bytes.Buffer
	code = Run(context.Background(), []string{
		"pik", "compare", "--ids-file", idsPath, "--format", "csv",
	}, gw, &csvOut)
	if code != 0 {
		t.Fatalf("compare --format csv exited %d", code)
	}
	if !strings.Contains(csvOut.String(), "key,label,kind,#1 Golf 7 TDI (10),#2 Golf 7.5 TDI (20)") {
		t.Errorf("unexpected CSV header:\n%s", csvOut.String())
	}

	// 4. Completion includes compare.
	var compOut bytes.Buffer
	if code := Run(context.Background(), []string{"pik", "__complete", "bash", "comp"}, gw, &compOut); code != 0 {
		t.Fatalf("__complete exited %d", code)
	}
	if !strings.Contains(compOut.String(), "compare") {
		t.Errorf("completions missing 'compare':\n%s", compOut.String())
	}
}

func TestDefaultToSearchKeepsCompare(t *testing.T) {
	got := defaultToSearch([]string{"pik", "compare", "10", "20"})
	if len(got) != 4 || got[1] != "compare" {
		t.Errorf("defaultToSearch rewrote compare: %v", got)
	}
}
