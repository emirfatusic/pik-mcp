// Package mcp is an inbound adapter exposing the OLX.ba gateway as MCP
// tools over stdio (newline-delimited JSON-RPC), so AI agents can search
// listings and discover filter IDs.
package mcp

import (
	"context"
	"fmt"
	"strings"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/mustafaGlobal/pik-mcp/internal/core/domain"
	"github.com/mustafaGlobal/pik-mcp/internal/core/port"
)

// searchArgs are the inputs of the search_listings tool. Zero means unset.
type searchArgs struct {
	Keyword     string   `json:"keyword,omitempty" jsonschema:"search keyword, e.g. 'audi a4'"`
	CategoryID  int      `json:"category_id,omitempty" jsonschema:"category ID from list_categories"`
	BrandID     int      `json:"brand_id,omitempty" jsonschema:"brand ID from list_brands"`
	ModelID     int      `json:"model_id,omitempty" jsonschema:"model ID from list_models"`
	PriceFrom   int      `json:"price_from,omitempty" jsonschema:"minimum price in KM"`
	PriceTo     int      `json:"price_to,omitempty" jsonschema:"maximum price in KM"`
	CantonID    int      `json:"canton_id,omitempty" jsonschema:"canton ID from list_locations"`
	CityID      int      `json:"city_id,omitempty" jsonschema:"city ID from list_cities"`
	Attributes  string   `json:"attributes,omitempty" jsonschema:"validated attribute filters, semicolon-separated CODE:VALUE, e.g. 'gorivo:benzin;godiste:2008-2013' (requires category_id)"`
	Attrs       []string `json:"attrs,omitempty" jsonschema:"validated attribute filters as separate CODE:VALUE strings"`
	State       string   `json:"state,omitempty" jsonschema:"item condition: 'new' or 'used'"`
	ListingType string   `json:"listing_type,omitempty" jsonschema:"listing type: 'sell', 'buy' or 'rent'"`
	SortBy      string   `json:"sort_by,omitempty" jsonschema:"sort field: 'price', 'created_at', 'renewed_at', 'year' or 'km' (default: OLX relevance)"`
	SortOrder   string   `json:"sort_order,omitempty" jsonschema:"sort direction: 'asc' or 'desc' (only with sort_by)"`
	PerPage     int      `json:"per_page,omitempty" jsonschema:"results per page (default 40, max 100)"`
	Page        int      `json:"page,omitempty" jsonschema:"result page, 1-based"`

	AvailableOnly     *bool `json:"available_only,omitempty" jsonschema:"only available listings (default true; set false to include sold/reserved)"`
	IncludeAttributes bool  `json:"include_attributes,omitempty" jsonschema:"include year/fuel/km/power fields in each ad card (they are part of the stable schema)"`
	AllPages          bool  `json:"all_pages,omitempty" jsonschema:"fetch multiple pages (bounded by max_pages)"`
	MaxPages          int   `json:"max_pages,omitempty" jsonschema:"page bound for all_pages (default 10, max 50)"`
	Dedupe            *bool `json:"dedupe,omitempty" jsonschema:"group duplicate ads around the best row (default true)"`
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

type listingArgs struct {
	ID int `json:"id" jsonschema:"listing ID (from search_listings or an olx.ba URL)"`
}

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

// runMCPSearch mirrors the CLI search pipeline (validated attrs, availability,
// sorting, dedupe, paging) and returns the same schema-v1 document.
func runMCPSearch(ctx context.Context, gateway port.OlxGateway, in searchArgs) (domain.SearchDocument, error) {
	q := in.toQuery()
	switch q.SortBy {
	case "created":
		q.SortBy = domain.SortByCreatedAt
	case "renewed":
		q.SortBy = domain.SortByRenewedAt
	}
	reports := []domain.FilterReport{}
	if q.Keyword != "" {
		reports = append(reports, domain.FilterReport{Name: "q", Value: q.Keyword, Kind: "text", Source: domain.FilterServer, Applied: true})
	}
	if q.CategoryID != nil {
		reports = append(reports, domain.FilterReport{Name: "category_id", Value: fmt.Sprint(*q.CategoryID), Kind: "id", Source: domain.FilterServer, Applied: true})
	}
	if q.BrandID != nil {
		reports = append(reports, domain.FilterReport{Name: "brand", Value: fmt.Sprint(*q.BrandID), Kind: "id", Source: domain.FilterServer, Applied: true})
	}
	if q.ModelID != nil {
		reports = append(reports, domain.FilterReport{Name: "model", Value: fmt.Sprint(*q.ModelID), Kind: "id", Source: domain.FilterServer, Applied: true})
	}
	if q.CantonID != nil {
		reports = append(reports, domain.FilterReport{Name: "canton", Value: fmt.Sprint(*q.CantonID), Kind: "id", Source: domain.FilterServer, Applied: true})
	}
	if q.CityID != nil {
		reports = append(reports, domain.FilterReport{Name: "city", Value: fmt.Sprint(*q.CityID), Kind: "id", Source: domain.FilterServer, Applied: true})
	}
	if q.PriceFrom != nil {
		reports = append(reports, domain.FilterReport{Name: "price_from", Value: fmt.Sprint(*q.PriceFrom), Kind: "number", Source: domain.FilterServer, Applied: true})
	}
	if q.PriceTo != nil {
		reports = append(reports, domain.FilterReport{Name: "price_to", Value: fmt.Sprint(*q.PriceTo), Kind: "number", Source: domain.FilterServer, Applied: true})
	}
	if q.State != "" {
		reports = append(reports, domain.FilterReport{Name: "state", Value: q.State, Kind: "enum", Source: domain.FilterServer, Applied: true})
	}
	if q.ListingType != "" {
		reports = append(reports, domain.FilterReport{Name: "listing_type", Value: q.ListingType, Kind: "enum", Source: domain.FilterServer, Applied: true})
	}

	specs := append([]string{}, in.Attrs...)
	if strings.TrimSpace(in.Attributes) != "" {
		specs = append(specs, in.Attributes)
	}
	if len(domain.SplitAttributeSpecs(specs)) > 0 {
		if in.CategoryID == 0 {
			return domain.SearchDocument{}, fmt.Errorf("attribute filters require category_id so the codes can be validated")
		}
		attrs, err := gateway.CategoryAttributes(ctx, in.CategoryID)
		if err != nil {
			return domain.SearchDocument{}, fmt.Errorf("loading attributes of category %d: %w", in.CategoryID, err)
		}
		set := domain.AttributeSetFor(in.CategoryID, attrs)
		filters, err := domain.ResolveAttributeSpecs(set, specs)
		if err != nil {
			return domain.SearchDocument{}, err
		}
		q.ServerAttributes = filters
		q.Attributes = "" // validated specs replace the legacy raw string
		for _, f := range filters {
			reports = append(reports, domain.FilterReport{
				Name: f.Descriptor.Code, Value: strings.Join(f.Values, ","), Kind: f.Descriptor.Type,
				Source: domain.FilterServer, Applied: true,
			})
		}
	}

	if q.SortBy != "" {
		switch q.SortBy {
		case domain.SortByPrice, domain.SortByCreatedAt, domain.SortByRenewedAt, domain.SortByYear, domain.SortByKM:
		default:
			return domain.SearchDocument{}, fmt.Errorf("unsupported sort_by %q (use price, created_at, renewed_at, year or km)", q.SortBy)
		}
	}
	if q.SortOrder != "" && q.SortOrder != domain.SortOrderAsc && q.SortOrder != domain.SortOrderDesc {
		return domain.SearchDocument{}, fmt.Errorf("sort_order must be asc or desc")
	}

	availableOnly := true
	if in.AvailableOnly != nil {
		availableOnly = *in.AvailableOnly
	}
	availability := domain.AvailabilityAvailable
	if !availableOnly {
		availability = domain.AvailabilityAll
	}
	reports = append(reports, domain.FilterReport{
		Name: "availability", Value: map[bool]string{true: "available", false: "all"}[availableOnly],
		Kind: "bool", Source: domain.FilterClient, Applied: true,
	})

	page := q.Page
	if page <= 0 {
		page = 1
	}
	maxPages := in.MaxPages
	if maxPages <= 0 {
		maxPages = 10
	}
	if maxPages > 50 {
		maxPages = 50
	}

	var ads []domain.Ad
	stats := domain.PageStats{CurrentPage: page, PerPage: q.PerPage}
	pages := 0
	for {
		q.Page = page
		res, err := gateway.SearchAds(ctx, q)
		if err != nil {
			return domain.SearchDocument{}, err
		}
		ads = append(ads, res.Ads...)
		pages++
		if pages == 1 {
			stats.Total = res.Meta.Total
			stats.Pages = res.Meta.LastPage
			stats.PerPage = res.Meta.PerPage
			if stats.PerPage == 0 {
				stats.PerPage = q.PerPage
			}
		}
		if !in.AllPages || pages >= maxPages {
			break
		}
		if res.Meta.LastPage <= 0 || page >= res.Meta.LastPage || len(res.Ads) == 0 {
			break
		}
		page++
	}
	stats.Fetched = len(ads)

	categoryID := 0
	if q.CategoryID != nil {
		categoryID = *q.CategoryID
	}
	enrichSearchResults(ctx, gateway, ads, categoryID)

	ads = domain.ApplyFilters(ads, nil, domain.ListingFilters{Availability: availability}).Ads

	if q.SortBy != "" {
		order := q.SortOrder
		if order == "" {
			order = domain.SortOrderAsc
			if q.SortBy == domain.SortByCreatedAt || q.SortBy == domain.SortByRenewedAt {
				order = domain.SortOrderDesc
			}
		}
		domain.SortAds(ads, q.SortBy, order)
		reports = append(reports, domain.FilterReport{
			Name: "sort", Value: q.SortBy + " " + order, Kind: "sort", Source: domain.FilterSort, Applied: true,
		})
	}

	dedupe := true
	if in.Dedupe != nil {
		dedupe = *in.Dedupe
	}
	if dedupe {
		res := domain.Dedupe(ads, false)
		ads = res.Ads
		reports = append(reports, domain.FilterReport{
			Name: "dedupe", Value: fmt.Sprintf("%d groups", res.Groups), Kind: "dedupe",
			Source: domain.FilterClient, Applied: true,
		})
	}

	items := make([]domain.SearchItem, 0, len(ads))
	for _, ad := range ads {
		items = append(items, domain.NewSearchItem(ad, nil))
	}
	return domain.SearchDocument{
		SchemaVersion: domain.SchemaVersion,
		Items:         items,
		Meta:          stats,
		Filters:       reports,
	}, nil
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
		Description: `Search OLX.ba listings and return the same schema-v1 SearchDocument as 'olx search --json'. ` +
			`Filter IDs come from list_categories, list_locations, list_cities, list_brands and list_models. ` +
			`Attribute filters use validated CODE:VALUE specs from list_attributes (e.g. gorivo:benzin;godiste:2008-2013). ` +
			`Available listings are returned by default (available_only=false includes sold/reserved, flagged in the row). ` +
			`Set all_pages=true to fetch up to max_pages (default 10, hard cap 50); dedupe defaults on. ` +
			`Every row carries year, fuel, km, power, price, city and available.`,
		Annotations: readOnly,
	}, func(ctx context.Context, _ *mcpsdk.CallToolRequest, in searchArgs) (*mcpsdk.CallToolResult, domain.SearchDocument, error) {
		doc, err := runMCPSearch(ctx, gateway, in)
		if err != nil {
			return nil, domain.SearchDocument{}, err
		}
		return nil, doc, nil
	})

	mcpsdk.AddTool(server, &mcpsdk.Tool{
		Name:        "get_listing",
		Description: "Return the full detail of one listing: all attributes with tri-state equipment values, description, price history, seller, images and city. Same schema as 'olx show --json'.",
		Annotations: readOnly,
	}, func(ctx context.Context, _ *mcpsdk.CallToolRequest, in listingArgs) (*mcpsdk.CallToolResult, domain.DetailDoc, error) {
		if in.ID <= 0 {
			return nil, domain.DetailDoc{}, fmt.Errorf("id must be a positive listing ID")
		}
		d, err := gateway.Listing(ctx, in.ID)
		if err != nil {
			return nil, domain.DetailDoc{}, err
		}
		return nil, *domain.NewDetailDoc(d), nil
	})

	mcpsdk.AddTool(server, &mcpsdk.Tool{
		Name:        "list_attributes",
		Description: "List the validated filter attributes of a category: code, human name, type, allowed values or range. Use code:value with search_listings.attributes.",
		Annotations: readOnly,
	}, func(ctx context.Context, _ *mcpsdk.CallToolRequest, in categoryArgs) (*mcpsdk.CallToolResult, []domain.AttributeDescriptor, error) {
		if in.CategoryID <= 0 {
			return nil, nil, fmt.Errorf("category_id must be a positive category ID from list_categories")
		}
		attrs, err := gateway.CategoryAttributes(ctx, in.CategoryID)
		if err != nil {
			return nil, nil, err
		}
		return nil, domain.AttributeSetFor(in.CategoryID, attrs).Descriptors, nil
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
