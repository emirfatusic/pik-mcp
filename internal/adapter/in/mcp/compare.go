package mcp

import (
	"context"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/mustafaGlobal/pik-mcp/internal/core/domain"
	"github.com/mustafaGlobal/pik-mcp/internal/core/port"
	"github.com/mustafaGlobal/pik-mcp/internal/core/service"
)

type compareArgs struct {
	IDs          []string `json:"ids" jsonschema:"2 to 10 listing IDs or OLX.ba URLs to compare"`
	OnlyDiff     bool     `json:"only_diff,omitempty" jsonschema:"omit rows where all listings have identical values"`
	Near         string   `json:"near,omitempty" jsonschema:"optional city name or lat,lon for distance comparison"`
	Currency     string   `json:"currency,omitempty" jsonschema:"display currency: KM (default) or EUR"`
	IncludeEmpty bool     `json:"include_empty,omitempty" jsonschema:"include attributes where all compared listings are unspecified"`
	Fresh        *bool    `json:"fresh,omitempty" jsonschema:"bypass local cache and fetch live listing details (default true)"`
}

func runMCPCompare(ctx context.Context, gateway port.OlxGateway, in compareArgs) (domain.CompareDocument, error) {
	fresh := true
	if in.Fresh != nil {
		fresh = *in.Fresh
	}
	return service.CompareListings(ctx, gateway, service.CompareOptions{
		IDs:          in.IDs,
		OnlyDiff:     in.OnlyDiff,
		Near:         in.Near,
		Currency:     in.Currency,
		IncludeEmpty: in.IncludeEmpty,
		Fresh:        fresh,
	})
}

func registerCompareTools(server *mcpsdk.Server, gateway port.OlxGateway) {
	mcpsdk.AddTool(server, &mcpsdk.Tool{
		Name:  "compare_listings",
		Title: "Compare listings side by side",
		Description: "Compare 2 to 10 OLX.ba listing IDs or URLs in a transposed side-by-side matrix " +
			"(price, KM/m2 for real estate, condition, status, city, optional distance_km, seller trust signals, and normalized category attributes) " +
			"with diff flags (all_equal) and best-value winner indices (best_index).",
		Annotations: readOnlyAnnotations("Compare listings side by side"),
	}, func(ctx context.Context, _ *mcpsdk.CallToolRequest, in compareArgs) (*mcpsdk.CallToolResult, domain.CompareDocument, error) {
		doc, err := runMCPCompare(ctx, gateway, in)
		if err != nil {
			return nil, domain.CompareDocument{}, formatToolError(err)
		}
		return nil, doc, nil
	})
}
