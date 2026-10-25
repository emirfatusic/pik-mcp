package cli

import (
	"bytes"
	"context"
	"encoding/json"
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
