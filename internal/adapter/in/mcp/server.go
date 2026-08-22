// Package mcp is an inbound adapter exposing the OLX.ba gateway as MCP
// tools over stdio (newline-delimited JSON-RPC), so AI agents can search
// listings and discover filter IDs.
package mcp

import (
	"context"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/mustafaGlobal/pik-mcp/internal/core/domain"
	"github.com/mustafaGlobal/pik-mcp/internal/core/port"
)

// searchArgs are the inputs of the search_listings tool. Zero means unset.
type searchArgs struct {
	Keyword     string `json:"keyword,omitempty" jsonschema:"search keyword, e.g. 'audi a4'"`
	CategoryID  int    `json:"category_id,omitempty" jsonschema:"category ID from list_categories"`
	BrandID     int    `json:"brand_id,omitempty" jsonschema:"brand ID from list_brands"`
	ModelID     int    `json:"model_id,omitempty" jsonschema:"model ID from list_models"`
	PriceFrom   int    `json:"price_from,omitempty" jsonschema:"minimum price in KM"`
	PriceTo     int    `json:"price_to,omitempty" jsonschema:"maximum price in KM"`
	CantonID    int    `json:"canton_id,omitempty" jsonschema:"canton ID from list_locations"`
	CityID      int    `json:"city_id,omitempty" jsonschema:"city ID from list_cities"`
	Attributes  string `json:"attributes,omitempty" jsonschema:"attribute filters, e.g. 'Boja:Crvena;Godiste:2010-2020'"`
	State       string `json:"state,omitempty" jsonschema:"item condition: 'new' or 'used'"`
	ListingType string `json:"listing_type,omitempty" jsonschema:"listing type: 'sell', 'buy' or 'rent'"`
	SortBy      string `json:"sort_by,omitempty" jsonschema:"sort field: 'price', 'created_at' or 'renewed_at' (default: OLX relevance)"`
	SortOrder   string `json:"sort_order,omitempty" jsonschema:"sort direction: 'asc' or 'desc' (only with sort_by)"`
	PerPage     int    `json:"per_page,omitempty" jsonschema:"results per page (default 40, max 100)"`
	Page        int    `json:"page,omitempty" jsonschema:"result page, 1-based"`
}

func (a searchArgs) toQuery() domain.SearchQuery {
	q := domain.SearchQuery{
		Keyword:     a.Keyword,
		Attributes:  a.Attributes,
		State:       a.State,
		ListingType: a.ListingType,
		SortBy:      a.SortBy,
		SortOrder:   a.SortOrder,
		PerPage:     a.PerPage,
		Page:        a.Page,
	}
	if a.CategoryID != 0 {
		q.CategoryID = &a.CategoryID
	}
	if a.BrandID != 0 {
		q.BrandID = &a.BrandID
	}
	if a.ModelID != 0 {
		q.ModelID = &a.ModelID
	}
	if a.PriceFrom != 0 {
		q.PriceFrom = &a.PriceFrom
	}
	if a.PriceTo != 0 {
		q.PriceTo = &a.PriceTo
	}
	if a.CantonID != 0 {
		q.CantonID = &a.CantonID
	}
	if a.CityID != 0 {
		q.CityID = &a.CityID
	}
	return q
}

type noArgs struct{}

type cantonArgs struct {
	CantonID int `json:"canton_id" jsonschema:"canton ID from list_locations"`
}

type categoryArgs struct {
	CategoryID int `json:"category_id" jsonschema:"category ID from list_categories"`
}

type modelArgs struct {
	CategoryID int `json:"category_id" jsonschema:"category ID from list_categories"`
	BrandID    int `json:"brand_id" jsonschema:"brand ID from list_brands"`
}

type brandsOutput struct {
	Brands []domain.Brand   `json:"brands"`
	Meta   domain.BrandMeta `json:"meta"`
}

// NewServer builds an MCP server exposing the gateway as tools.
func NewServer(gateway port.OlxGateway) *mcpsdk.Server {
	server := mcpsdk.NewServer(&mcpsdk.Implementation{
		Name:    "pik-mcp",
		Version: "0.1.0",
	}, nil)

	readOnly := &mcpsdk.ToolAnnotations{ReadOnlyHint: true}

	mcpsdk.AddTool(server, &mcpsdk.Tool{
		Name: "search_listings",
		Description: `Search OLX.ba listings. Returns one page of ads (title, price, condition, ` +
			`date, images, link) plus pagination metadata. Filter IDs come from the ` +
			`list_categories, list_locations, list_cities, list_brands and list_models tools. ` +
			`Supports state (new/used), listing_type (sell/buy/rent), price range, sorting ` +
			`(sort_by: price/created_at/renewed_at with sort_order asc/desc) and per_page.`,
		Annotations: readOnly,
	}, func(ctx context.Context, _ *mcpsdk.CallToolRequest, in searchArgs) (*mcpsdk.CallToolResult, domain.SearchResult, error) {
		res, err := gateway.SearchAds(ctx, in.toQuery())
		if err != nil {
			return nil, domain.SearchResult{}, err
		}
		return nil, res, nil
	})

	mcpsdk.AddTool(server, &mcpsdk.Tool{
		Name:        "list_categories",
		Description: "List the OLX.ba category tree with IDs, for use as category_id in search_listings.",
		Annotations: readOnly,
		// Out is `any` for the recursive types (Category, Model): schema
		// inference panics on cycles, so the output schema is omitted instead.
	}, func(ctx context.Context, _ *mcpsdk.CallToolRequest, _ noArgs) (*mcpsdk.CallToolResult, any, error) {
		cats, err := gateway.Categories(ctx)
		if err != nil {
			return nil, nil, err
		}
		return nil, cats, nil
	})

	mcpsdk.AddTool(server, &mcpsdk.Tool{
		Name:        "list_locations",
		Description: "List countries and their cantons with IDs, for use as canton_id in search_listings.",
		Annotations: readOnly,
	}, func(ctx context.Context, _ *mcpsdk.CallToolRequest, _ noArgs) (*mcpsdk.CallToolResult, []domain.Country, error) {
		countries, err := gateway.Locations(ctx)
		if err != nil {
			return nil, nil, err
		}
		return nil, countries, nil
	})

	mcpsdk.AddTool(server, &mcpsdk.Tool{
		Name:        "list_cities",
		Description: "List the cities of a canton with IDs, for use as city_id in search_listings.",
		Annotations: readOnly,
	}, func(ctx context.Context, _ *mcpsdk.CallToolRequest, in cantonArgs) (*mcpsdk.CallToolResult, []domain.City, error) {
		cities, err := gateway.Cities(ctx, in.CantonID)
		if err != nil {
			return nil, nil, err
		}
		return nil, cities, nil
	})

	mcpsdk.AddTool(server, &mcpsdk.Tool{
		Name: "list_brands",
		Description: "List the brands of a category with IDs, for use as brand_id in search_listings. " +
			"Meta tells whether brand/model selection is required for the category.",
		Annotations: readOnly,
	}, func(ctx context.Context, _ *mcpsdk.CallToolRequest, in categoryArgs) (*mcpsdk.CallToolResult, brandsOutput, error) {
		brands, meta, err := gateway.Brands(ctx, in.CategoryID)
		if err != nil {
			return nil, brandsOutput{}, err
		}
		return nil, brandsOutput{Brands: brands, Meta: meta}, nil
	})

	mcpsdk.AddTool(server, &mcpsdk.Tool{
		Name:        "list_models",
		Description: "List the models of a brand within a category with IDs, for use as model_id in search_listings.",
		Annotations: readOnly,
	}, func(ctx context.Context, _ *mcpsdk.CallToolRequest, in modelArgs) (*mcpsdk.CallToolResult, any, error) {
		models, err := gateway.Models(ctx, in.CategoryID, in.BrandID)
		if err != nil {
			return nil, nil, err
		}
		return nil, models, nil
	})

	return server
}
