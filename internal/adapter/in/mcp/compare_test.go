package mcp

import (
	"context"
	"encoding/json"
	"testing"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/mustafaGlobal/pik-mcp/internal/core/domain"
	"github.com/mustafaGlobal/pik-mcp/internal/core/port"
)

type compareStubGateway struct {
	stubGateway
	listings map[int]domain.ListingDetail
}

func (c *compareStubGateway) Listing(_ context.Context, id int) (domain.ListingDetail, error) {
	if d, ok := c.listings[id]; ok {
		return d, nil
	}
	return domain.ListingDetail{}, port.ErrNotFound
}

func TestMCPCompareListingsTool(t *testing.T) {
	gw := &compareStubGateway{
		stubGateway: stubGateway{
			attrs: []domain.CategoryAttribute{
				{ID: 1, Type: "number", Name: "godiste", DisplayName: "Godište"},
				{ID: 2, Type: "enum", Name: "gorivo", DisplayName: "Gorivo"},
			},
		},
		listings: map[int]domain.ListingDetail{
			501: {
				ID: 501, Title: "ThinkPad X1", Price: 1200, CategoryID: 39,
				Available: true, Status: "active", State: "used",
				Cities: []domain.City{{ID: 1, Name: "Sarajevo", Location: domain.Coordinates{Lat: "43.8563", Lon: "18.4131"}}},
				User:   domain.User{Username: "techshop", Type: "shop", PhoneVerified: true},
				Attributes: []domain.Attribute{
					{Code: "ram", Name: "RAM", Value: "16 GB"},
					{Code: "ssd-kapacitet-gb", Name: "SSD", Value: "512 GB"},
				},
			},
			502: {
				ID: 502, Title: "ThinkPad T14", Price: 950, CategoryID: 39,
				Available: true, Status: "active", State: "used",
				Cities: []domain.City{{ID: 2, Name: "Tuzla", Location: domain.Coordinates{Lat: "44.5384", Lon: "18.6671"}}},
				User:   domain.User{Username: "alice", Type: "private", PhoneVerified: true},
				Attributes: []domain.Attribute{
					{Code: "ram", Name: "RAM", Value: "32 GB"},
					{Code: "ssd-kapacitet-gb", Name: "SSD", Value: "512 GB"},
				},
			},
		},
	}

	srv := NewServer(gw)
	ctx := context.Background()
	st, ct := mcpsdk.NewInMemoryTransports()
	ss, err := srv.Connect(ctx, st, nil)
	if err != nil {
		t.Fatalf("server connect: %v", err)
	}
	defer ss.Close()

	client := mcpsdk.NewClient(&mcpsdk.Implementation{Name: "compare-test", Version: "1.0.0"}, nil)
	cs, err := client.Connect(ctx, ct, nil)
	if err != nil {
		t.Fatalf("client connect: %v", err)
	}
	defer cs.Close()

	// Verify tool is registered and marked read-only + idempotent.
	tools, err := cs.ListTools(ctx, &mcpsdk.ListToolsParams{})
	if err != nil {
		t.Fatalf("ListTools: %v", err)
	}
	var found *mcpsdk.Tool
	for _, tool := range tools.Tools {
		if tool.Name == "compare_listings" {
			found = tool
			break
		}
	}
	if found == nil {
		t.Fatalf("compare_listings tool not registered")
	}
	if found.Annotations == nil || !found.Annotations.ReadOnlyHint || !found.Annotations.IdempotentHint {
		t.Errorf("compare_listings annotations = %+v, want read-only + idempotent", found.Annotations)
	}

	// Invoke compare_listings with only_diff=true and near coordinates.
	res, err := cs.CallTool(ctx, &mcpsdk.CallToolParams{
		Name: "compare_listings",
		Arguments: map[string]any{
			"ids":       []string{"501", "https://olx.ba/artikal/502"},
			"only_diff": true,
			"near":      "43.8563,18.4131",
			"currency":  "KM",
		},
	})
	if err != nil {
		t.Fatalf("CallTool(compare_listings): %v", err)
	}
	if res.IsError {
		t.Fatalf("CallTool returned error result: %+v", res.Content)
	}

	raw, err := json.Marshal(res.StructuredContent)
	if err != nil {
		t.Fatalf("marshal structured content: %v", err)
	}
	var doc domain.CompareDocument
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("unmarshal CompareDocument: %v\n%s", err, raw)
	}
	if doc.SchemaVersion != domain.SchemaVersion {
		t.Errorf("schema_version = %d, want %d", doc.SchemaVersion, domain.SchemaVersion)
	}
	if len(doc.Listings) != 2 {
		t.Fatalf("len(listings) = %d, want 2", len(doc.Listings))
	}

	var sawPrice, sawRAM, sawDist bool
	for _, r := range doc.Rows {
		if r.AllEqual {
			t.Errorf("only_diff=true returned equal row %q", r.Key)
		}
		switch r.Key {
		case "price":
			sawPrice = true
			if r.BestIndex == nil || *r.BestIndex != 1 {
				t.Errorf("price BestIndex = %v, want 1", r.BestIndex)
			}
		case "attr:ram":
			sawRAM = true
			if r.BestIndex == nil || *r.BestIndex != 1 {
				t.Errorf("ram BestIndex = %v, want 1", r.BestIndex)
			}
		case "distance_km":
			sawDist = true
			if r.BestIndex == nil || *r.BestIndex != 0 {
				t.Errorf("distance_km BestIndex = %v, want 0", r.BestIndex)
			}
		}
	}
	if !sawPrice || !sawRAM || !sawDist {
		t.Errorf("missing expected rows: price=%v ram=%v dist=%v", sawPrice, sawRAM, sawDist)
	}
}
