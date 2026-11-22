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

func TestShowCmdJSONAndResume(t *testing.T) {
	gw := &fakeGateway{listing: map[int]domain.ListingDetail{
		1: {ID: 1, Title: "one", Price: 1000, Available: true, Attributes: []domain.Attribute{
			{ID: 7, Code: "gorivo", Name: "Gorivo", Type: "string", Value: "Benzin"},
			{ID: 9, Code: "abs", Name: "ABS", Type: "bool", Value: "true"},
		}},
		2: {ID: 2, Title: "two", Price: 2000, Available: true},
	}}
	var out bytes.Buffer
	cmd := &ShowCmd{IDs: []string{"1"}, OutputFlags: OutputFlags{JSON: true}}
	if err := cmd.Run(context.Background(), gw, &out); err != nil {
		t.Fatalf("Run: %v", err)
	}
	var doc map[string]any
	if err := json.Unmarshal(out.Bytes(), &doc); err != nil {
		t.Fatalf("JSON: %v\n%s", err, out.String())
	}
	if doc["id"] != float64(1) {
		t.Errorf("id = %#v", doc["id"])
	}
	attrs, ok := doc["attributes"].(map[string]any)
	if !ok || attrs["gorivo"] != "Benzin" || attrs["abs"] != true {
		t.Errorf("attributes = %#v", doc["attributes"])
	}

	path := filepath.Join(t.TempDir(), "details.jsonl")
	first := &ShowCmd{IDs: []string{"https://olx.ba/artikal/1", "https://www.olx.ba/artikal/2/some-slug"}, OutputFlags: OutputFlags{JSONL: true, Out: path}}
	if err := first.Run(context.Background(), gw, &bytes.Buffer{}); err != nil {
		t.Fatalf("first run: %v", err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if lines := strings.Count(strings.TrimSpace(string(raw)), "\n") + 1; lines != 2 {
		t.Fatalf("first run lines = %d\n%s", lines, raw)
	}
	second := &ShowCmd{IDs: []string{"1", "2"}, Resume: true, OutputFlags: OutputFlags{JSONL: true, Out: path}}
	if err := second.Run(context.Background(), gw, &bytes.Buffer{}); err != nil {
		t.Fatalf("resume run: %v", err)
	}
	raw, _ = os.ReadFile(path)
	if lines := strings.Count(strings.TrimSpace(string(raw)), "\n") + 1; lines != 2 {
		t.Errorf("resume duplicated rows (%d lines)\n%s", lines, raw)
	}
}

func TestShowCmdCompactAndPhotoCount(t *testing.T) {
	gw := &fakeGateway{listing: map[int]domain.ListingDetail{
		10: {
			ID: 10, Title: "Lenovo ThinkPad L14 Gen 3", Price: 500, Available: true,
			Images:     []string{"a.jpg", "b.jpg", "c.jpg"},
			Cities:     []domain.City{{ID: 1, Name: "Banja Luka"}},
			Additional: domain.Additional{Description: "i5-1235U\n16GB DDR4"},
		},
	}}
	var jsonOut bytes.Buffer
	if err := (&ShowCmd{IDs: []string{"10"}, OutputFlags: OutputFlags{JSON: true}}).Run(context.Background(), gw, &jsonOut); err != nil {
		t.Fatalf("json Run: %v", err)
	}
	var doc map[string]any
	if err := json.Unmarshal(jsonOut.Bytes(), &doc); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if doc["photo_count"] != float64(3) {
		t.Errorf("photo_count = %#v, want 3", doc["photo_count"])
	}

	var compactOut bytes.Buffer
	if err := (&ShowCmd{IDs: []string{"10"}, Compact: true}).Run(context.Background(), gw, &compactOut); err != nil {
		t.Fatalf("compact Run: %v", err)
	}
	got := compactOut.String()
	for _, want := range []string{"ID", "PRICE", "CITY", "PHOTOS", "URL", "Banja Luka", "Lenovo ThinkPad L14 Gen 3", "i5-1235U 16GB DDR4", "https://olx.ba/artikal/10"} {
		if !strings.Contains(got, want) {
			t.Errorf("compact output missing %q:\n%s", want, got)
		}
	}

	var compactNoLink bytes.Buffer
	if err := (&ShowCmd{IDs: []string{"10"}, Compact: true, NoLink: true}).Run(context.Background(), gw, &compactNoLink); err != nil {
		t.Fatalf("compact --no-link Run: %v", err)
	}
	if strings.Contains(compactNoLink.String(), "https://olx.ba/artikal/10") {
		t.Errorf("expected --no-link to omit URL:\n%s", compactNoLink.String())
	}

	var envOut bytes.Buffer
	if err := (&ShowCmd{IDs: []string{"10"}, Envelope: true, OutputFlags: OutputFlags{JSON: true}}).Run(context.Background(), gw, &envOut); err != nil {
		t.Fatalf("envelope Run: %v", err)
	}
	var env map[string]any
	if err := json.Unmarshal(envOut.Bytes(), &env); err != nil {
		t.Fatalf("envelope JSON: %v", err)
	}
	if env["schema_version"] != float64(domain.SchemaVersion) {
		t.Errorf("schema_version = %#v", env["schema_version"])
	}
	items, ok := env["items"].([]any)
	if !ok || len(items) != 1 {
		t.Errorf("items = %#v, want 1 item", env["items"])
	}

	var slimEnvOut bytes.Buffer
	if err := (&ShowCmd{IDs: []string{"10"}, Envelope: true, OutputFlags: OutputFlags{JSON: true, Slim: true}}).Run(context.Background(), gw, &slimEnvOut); err != nil {
		t.Fatalf("slim envelope Run: %v", err)
	}
	var slimEnv map[string]any
	if err := json.Unmarshal(slimEnvOut.Bytes(), &slimEnv); err != nil {
		t.Fatalf("slim envelope JSON: %v", err)
	}
	slimItem := slimEnv["items"].([]any)[0].(map[string]any)
	for _, omitted := range []string{"images", "schema_version", "distance_km"} {
		if _, exists := slimItem[omitted]; exists {
			t.Errorf("expected --slim to omit %q on show item", omitted)
		}
	}

	var emptyOut bytes.Buffer
	err := (&ShowCmd{IDs: []string{"999"}, OutputFlags: OutputFlags{JSON: true}}).Run(context.Background(), &fakeGateway{err: context.Canceled}, &emptyOut)
	if err == nil {
		t.Fatal("expected error when all listings fail")
	}
	if strings.TrimSpace(emptyOut.String()) != "[]" {
		t.Errorf("expected valid empty JSON array [] when 0 listings succeed, got %q", emptyOut.String())
	}
}

func TestShowCmdNormalizesBoolStringsAndEnvelopeResume(t *testing.T) {
	gw := &fakeGateway{
		attrs: []domain.CategoryAttribute{
			{ID: 274, Name: "bluetooth", DisplayName: "Bluetooth", InputType: "checkbox", Type: "bool"},
			{ID: 5201, Name: "broj-usb-portova", DisplayName: "Broj USB portova", InputType: "select", Options: []string{"1", "2"}},
		},
		listing: map[int]domain.ListingDetail{
			1: {
				ID: 1, CategoryID: 39, Title: "One", Price: 500, Available: true,
				Attributes: []domain.Attribute{
					{ID: 274, Code: "bluetooth", Type: "string", Value: "1"},
					{ID: 5201, Code: "broj-usb-portova", Type: "string", Value: "1"},
				},
			},
			2: {ID: 2, CategoryID: 39, Title: "Two", Price: 600, Available: true},
		},
	}

	outPath := filepath.Join(t.TempDir(), "env.json")
	if err := (&ShowCmd{
		IDs:         []string{"1"},
		Envelope:    true,
		OutputFlags: OutputFlags{JSON: true, Out: outPath},
	}).Run(context.Background(), gw, &bytes.Buffer{}); err != nil {
		t.Fatalf("first envelope Run: %v", err)
	}
	if err := (&ShowCmd{
		IDs:         []string{"1", "2"},
		Envelope:    true,
		Resume:      true,
		OutputFlags: OutputFlags{JSON: true, Out: outPath},
	}).Run(context.Background(), gw, &bytes.Buffer{}); err != nil {
		t.Fatalf("resume envelope Run: %v", err)
	}

	raw, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatal(err)
	}
	var env map[string]any
	if err := json.Unmarshal(raw, &env); err != nil {
		t.Fatalf("unmarshal envelope: %v\n%s", err, raw)
	}
	items, ok := env["items"].([]any)
	if !ok || len(items) != 2 {
		t.Fatalf("expected 2 resumed envelope items, got %#v", env["items"])
	}
	first := items[0].(map[string]any)
	attrs := first["attributes"].(map[string]any)
	if attrs["bluetooth"] != true {
		t.Errorf("expected normalized bluetooth=true, got %#v", attrs["bluetooth"])
	}
	if attrs["broj-usb-portova"] != "1" {
		t.Errorf("expected enum broj-usb-portova=\"1\", got %#v", attrs["broj-usb-portova"])
	}
}

func TestPrintDetailHidesVehicleSummaryForNonVehicles(t *testing.T) {
	laptop := domain.ListingDetail{
		ID:          42,
		CategoryID:  39,
		Title:       "Dell Latitude 5410",
		Price:       350,
		Available:   true,
		Status:      "active",
		ListingType: "sell",
		Views:       10,
		CreatedAt:   1700000000,
		Category:    domain.Ref{ID: 39, Name: "Laptopi"},
		Attributes: []domain.Attribute{
			{Code: "ram", Name: "RAM", Type: "string", Value: "8 GB"},
		},
	}
	var laptopBuf bytes.Buffer
	printDetail(&laptopBuf, laptop, false, false, domain.CurrencyKM)
	gotLaptop := laptopBuf.String()
	for _, forbidden := range []string{"Vehicle", "Papers", "Equipment", "brand ", "model ", "updated ?"} {
		if strings.Contains(gotLaptop, forbidden) {
			t.Errorf("non-vehicle detail should not contain %q:\n%s", forbidden, gotLaptop)
		}
	}
	if !strings.Contains(gotLaptop, "Details      id 42 · status active · type sell · views 10 · category Laptopi") {
		t.Errorf("unexpected Details line:\n%s", gotLaptop)
	}

	car := domain.ListingDetail{
		ID:         99,
		CategoryID: 18,
		Title:      "VW Golf 7",
		Price:      15000,
		Available:  true,
		Status:     "active",
		Attributes: []domain.Attribute{
			{Code: "gorivo", Name: "Gorivo", Type: "string", Value: "Dizel"},
		},
	}
	var carBuf bytes.Buffer
	printDetail(&carBuf, car, false, false, domain.CurrencyKM)
	gotCar := carBuf.String()
	for _, want := range []string{"Vehicle", "Papers", "Equipment"} {
		if !strings.Contains(gotCar, want) {
			t.Errorf("vehicle detail missing %q:\n%s", want, gotCar)
		}
	}
}

func TestPrintDetailAndJSONContradictoryInactiveStatus(t *testing.T) {
	for _, status := range []string{"inactive", "finished", "expired"} {
		t.Run(status, func(t *testing.T) {
			d := domain.ListingDetail{
				ID:          78811920,
				CategoryID:  18,
				Title:       "Mercedes-Benz B 180",
				Price:       12500,
				Available:   true,
				Status:      status,
				ListingType: "sell",
				Views:       4549,
				Cities:      []domain.City{{ID: 1, Name: "Banja Luka", CantonID: 11}},
			}

			var buf bytes.Buffer
			printDetail(&buf, d, false, false, domain.CurrencyKM)
			got := buf.String()
			header := strings.Split(got, "\n")[1]
			if strings.Contains(header, "available") {
				t.Errorf("header must not say available when status=%s: %q", status, header)
			}
			if !strings.Contains(header, "· "+status) {
				t.Errorf("header = %q, want %q", header, "· "+status)
			}

			gw := &fakeGateway{listing: map[int]domain.ListingDetail{d.ID: d}}
			var jsonOut bytes.Buffer
			cmd := &ShowCmd{IDs: []string{"78811920"}, OutputFlags: OutputFlags{JSON: true}}
			if err := cmd.Run(context.Background(), gw, &jsonOut); err != nil {
				t.Fatalf("ShowCmd JSON: %v", err)
			}
			var doc domain.DetailDoc
			if err := json.Unmarshal(jsonOut.Bytes(), &doc); err != nil {
				t.Fatalf("unmarshal: %v", err)
			}
			if doc.Available {
				t.Errorf("DetailDoc.Available = true for status=%s, want false", status)
			}
			if doc.Status != status {
				t.Errorf("DetailDoc.Status = %q, want %q", doc.Status, status)
			}
		})
	}
}
