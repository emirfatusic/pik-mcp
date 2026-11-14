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
