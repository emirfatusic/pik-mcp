package cli

import (
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/mustafaGlobal/pik-mcp/internal/core/domain"
	"github.com/mustafaGlobal/pik-mcp/internal/core/port"
)

// CategoriesCmd lists the full category tree.
type CategoriesCmd struct{}

func (c *CategoriesCmd) Run(ctx context.Context, gateway port.OlxGateway, out io.Writer) error {
	cats, err := gateway.Categories(ctx)
	if err != nil {
		return err
	}
	for _, cat := range cats {
		printCategory(out, cat, 0)
	}
	return nil
}

func printCategory(w io.Writer, cat domain.Category, depth int) {
	fmt.Fprintf(w, "%s[%d] %s\n", strings.Repeat("  ", depth), cat.ID, cat.Name)
	for _, sub := range cat.SubCategories {
		printCategory(w, sub, depth+1)
	}
}

// LocationsCmd lists countries and their cantons.
type LocationsCmd struct{}

func (c *LocationsCmd) Run(ctx context.Context, gateway port.OlxGateway, out io.Writer) error {
	countries, err := gateway.Locations(ctx)
	if err != nil {
		return err
	}
	for _, country := range countries {
		fmt.Fprintf(out, "%s\n", country.Name)
		for _, canton := range country.Cantons {
			fmt.Fprintf(out, "  [%d] %s\n", canton.ID, canton.Name)
		}
	}
	return nil
}

// CitiesCmd lists the cities of a canton.
type CitiesCmd struct {
	Canton int `arg:"" help:"Canton ID (see 'olx locations')."`
}

func (c *CitiesCmd) Run(ctx context.Context, gateway port.OlxGateway, out io.Writer) error {
	cities, err := gateway.Cities(ctx, c.Canton)
	if err != nil {
		return err
	}
	for _, city := range cities {
		fmt.Fprintf(out, "[%d] %s\n", city.ID, city.Name)
	}
	return nil
}

// BrandsCmd lists the brands of a category.
type BrandsCmd struct {
	Category int `arg:"" help:"Category ID (see 'olx categories')."`
}

func (c *BrandsCmd) Run(ctx context.Context, gateway port.OlxGateway, out io.Writer) error {
	brands, meta, err := gateway.Brands(ctx, c.Category)
	if err != nil {
		return err
	}
	for _, brand := range brands {
		fmt.Fprintf(out, "[%d] %s\n", brand.ID, brand.Name)
	}
	switch {
	case meta.ModelRequired:
		fmt.Fprintf(out, "\nThis category requires a model — see 'olx models %d <brand>'.\n", c.Category)
	case meta.HasModels:
		fmt.Fprintf(out, "\nBrands in this category have models — see 'olx models %d <brand>'.\n", c.Category)
	}
	return nil
}

// ModelsCmd lists the models of a brand within a category.
type ModelsCmd struct {
	Category int `arg:"" help:"Category ID (see 'olx categories')."`
	Brand    int `arg:"" help:"Brand ID (see 'olx brands <category>')."`
}

func (c *ModelsCmd) Run(ctx context.Context, gateway port.OlxGateway, out io.Writer) error {
	models, err := gateway.Models(ctx, c.Category, c.Brand)
	if err != nil {
		return err
	}
	for _, model := range models {
		printModel(out, model, 0)
	}
	return nil
}

func printModel(w io.Writer, model domain.Model, depth int) {
	fmt.Fprintf(w, "%s[%d] %s\n", strings.Repeat("  ", depth), model.ID, model.Name)
	for _, sub := range model.Models {
		printModel(w, sub, depth+1)
	}
}
