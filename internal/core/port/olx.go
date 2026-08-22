package port

import (
	"context"

	"github.com/mustafaGlobal/pik-mcp/internal/core/domain"
)

// OlxGateway is an outbound (driven) port: how the core queries OLX.ba.
type OlxGateway interface {
	// SearchAds runs an article search and returns one page plus pagination metadata.
	SearchAds(ctx context.Context, q domain.SearchQuery) (domain.SearchResult, error)
	// Categories returns the full category tree.
	Categories(ctx context.Context) ([]domain.Category, error)
	// CategoryAttributes returns the filterable attributes of a category.
	CategoryAttributes(ctx context.Context, categoryID int) ([]domain.CategoryAttribute, error)
	// Locations returns countries with their cantons.
	Locations(ctx context.Context) ([]domain.Country, error)
	// Cities returns the cities of a canton.
	Cities(ctx context.Context, cantonID int) ([]domain.City, error)
	// Brands returns the brands of a category plus selection metadata.
	Brands(ctx context.Context, categoryID int) ([]domain.Brand, domain.BrandMeta, error)
	// Models returns the models of a brand within a category.
	Models(ctx context.Context, categoryID, brandID int) ([]domain.Model, error)
}
