package cli

import (
	"context"
	"io"

	"github.com/mustafaGlobal/pik-mcp/internal/core/domain"
	"github.com/mustafaGlobal/pik-mcp/internal/core/port"
)

// SearchCmd searches listings on OLX.ba. Filters take OLX IDs — use the
// categories/locations/cities/brands/models commands to look them up.
type SearchCmd struct {
	Keyword   string `arg:"" optional:"" help:"Search keyword."`
	Category  *int   `name:"category" short:"c" help:"Category ID."`
	Brand     *int   `name:"brand" help:"Brand ID."`
	Model     *int   `name:"model" help:"Model ID."`
	PriceFrom *int   `name:"price-from" help:"Minimum price in KM."`
	PriceTo   *int   `name:"price-to" help:"Maximum price in KM."`
	Canton    *int   `name:"canton" help:"Canton ID."`
	City      *int   `name:"city" help:"City ID."`
	Attr      string `name:"attr" help:"Attribute filters, e.g. \"Boja:Crvena;Godiste:2010-2020\"."`
	Page      int    `name:"page" short:"p" default:"1" help:"Result page (40 ads per page)."`
}

func (c *SearchCmd) Run(ctx context.Context, gateway port.OlxGateway, out io.Writer) error {
	q := domain.SearchQuery{
		Keyword:    c.Keyword,
		CategoryID: c.Category,
		BrandID:    c.Brand,
		ModelID:    c.Model,
		PriceFrom:  c.PriceFrom,
		PriceTo:    c.PriceTo,
		CantonID:   c.Canton,
		CityID:     c.City,
		Attributes: c.Attr,
		Page:       c.Page,
	}

	res, err := gateway.SearchAds(ctx, q)
	if err != nil {
		return err
	}
	printAds(out, res)
	return nil
}
