package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/mustafaGlobal/pik-mcp/internal/core/domain"
)

func TestAttributesCmdJSON(t *testing.T) {
	gw := &fakeGateway{attrs: []domain.CategoryAttribute{
		{ID: 7, Type: "enum", Name: "gorivo", DisplayName: "Gorivo", Options: []string{"Dizel", "Benzin"}},
	}}
	var out bytes.Buffer
	cmd := &AttributesCmd{Category: 18, OutputFlags: OutputFlags{JSON: true}}
	if err := cmd.Run(context.Background(), gw, &out); err != nil {
		t.Fatalf("Run: %v", err)
	}
	var descs []domain.AttributeDescriptor
	if err := json.Unmarshal(out.Bytes(), &descs); err != nil {
		t.Fatalf("JSON: %v\n%s", err, out.String())
	}
	if len(descs) != 1 || descs[0].Code != "gorivo" || len(descs[0].Values) != 2 {
		t.Errorf("descriptors = %+v", descs)
	}
}

func TestAttributesCmdSingleAndWide(t *testing.T) {
	opts := []string{"manje od 10.1", "10.1", "10.6", "11.1", "11.6", "12", "12.1", "12.3", "12.5", "13.3", "14", "15.6"}
	gw := &fakeGateway{attrs: []domain.CategoryAttribute{
		{ID: 1, Type: "enum", Name: "display-incha", DisplayName: "Display (incha)", Options: opts},
		{ID: 2, Type: "enum", Name: "ram", DisplayName: "RAM", Options: []string{"8 GB", "16 GB"}},
	}}

	var single bytes.Buffer
	cmd := &AttributesCmd{Category: 39, Attribute: "display-incha", HTTPFlags: HTTPFlags{Offline: true}}
	if err := cmd.Run(context.Background(), gw, &single); err != nil {
		t.Fatalf("single attr Run: %v", err)
	}
	if !strings.Contains(single.String(), "13.3") || !strings.Contains(single.String(), "15.6") {
		t.Errorf("expected full values in single attr output:\n%s", single.String())
	}

	var wide bytes.Buffer
	cmdWide := &AttributesCmd{Category: 39, OutputFlags: OutputFlags{Wide: true}}
	if err := cmdWide.Run(context.Background(), gw, &wide); err != nil {
		t.Fatalf("wide Run: %v", err)
	}
	if strings.Contains(wide.String(), "…") || !strings.Contains(wide.String(), "15.6") {
		t.Errorf("expected untruncated --wide output:\n%s", wide.String())
	}

	var bad bytes.Buffer
	err := (&AttributesCmd{Category: 39, Attribute: "nonexistent"}).Run(context.Background(), gw, &bad)
	if err == nil {
		t.Fatal("expected error for unknown attribute")
	}
}
