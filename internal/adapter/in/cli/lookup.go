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
type CategoriesCmd struct {
	OutputFlags `embed:""`
}

func (c *CategoriesCmd) Run(ctx context.Context, gateway port.OlxGateway, out io.Writer) error {
	cats, err := gateway.Categories(ctx)
	if err != nil {
		return err
	}
	t, err := openOutput(c.OutputFlags, out)
	if err != nil {
		return err
	}
	defer t.close()
	if err := rejectTabular(t, "olx"); err != nil {
		return err
	}
	if !t.human {
		if t.format == "jsonl" {
			return writeJSONLines(t.w, cats)
		}
		return writeJSONDoc(t.w, map[string]any{"schema_version": domain.SchemaVersion, "categories": cats}, true)
	}
	for _, cat := range cats {
		printCategory(t.w, cat, 0)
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
type LocationsCmd struct {
	OutputFlags `embed:""`
}

func (c *LocationsCmd) Run(ctx context.Context, gateway port.OlxGateway, out io.Writer) error {
	countries, err := gateway.Locations(ctx)
	if err != nil {
		return err
	}
	t, err := openOutput(c.OutputFlags, out)
	if err != nil {
		return err
	}
	defer t.close()
	if err := rejectTabular(t, "olx"); err != nil {
		return err
	}
	if !t.human {
		if t.format == "jsonl" {
			return writeJSONLines(t.w, countries)
		}
		return writeJSONDoc(t.w, map[string]any{"schema_version": domain.SchemaVersion, "countries": countries}, true)
	}
	for _, country := range countries {
		fmt.Fprintf(t.w, "%s\n", country.Name)
		for _, canton := range country.Cantons {
			fmt.Fprintf(t.w, "  [%d] %s\n", canton.ID, canton.Name)
		}
	}
	return nil
}

// CitiesCmd lists the cities of a canton.
type CitiesCmd struct {
	OutputFlags `embed:""`
	Canton      string `arg:"" help:"Canton ID or name (see 'olx locations')."`
}

func (c *CitiesCmd) Run(ctx context.Context, gateway port.OlxGateway, out io.Writer) error {
	res := newResolver(ctx, gateway)
	ids, err := res.ResolveCantons([]string{c.Canton})
	if err != nil {
		return err
	}
	if len(ids) == 0 {
		return fmt.Errorf("canton %q did not resolve", c.Canton)
	}
	cities, err := gateway.Cities(ctx, ids[0])
	if err != nil {
		return err
	}
	t, err := openOutput(c.OutputFlags, out)
	if err != nil {
		return err
	}
	defer t.close()
	if err := rejectTabular(t, "olx"); err != nil {
		return err
	}
	if !t.human {
		if t.format == "jsonl" {
			return writeJSONLines(t.w, cities)
		}
		return writeJSONDoc(t.w, map[string]any{"schema_version": domain.SchemaVersion, "cities": cities}, true)
	}
	for _, city := range cities {
		fmt.Fprintf(t.w, "[%d] %s\n", city.ID, city.Name)
	}
	return nil
}

// BrandsCmd lists the brands of a category.
type BrandsCmd struct {
	OutputFlags `embed:""`
	Category    int `arg:"" help:"Category ID (see 'olx categories')."`
}

func (c *BrandsCmd) Run(ctx context.Context, gateway port.OlxGateway, out io.Writer) error {
	brands, meta, err := gateway.Brands(ctx, c.Category)
	if err != nil {
		return err
	}
	t, err := openOutput(c.OutputFlags, out)
	if err != nil {
		return err
	}
	defer t.close()
	if err := rejectTabular(t, "olx"); err != nil {
		return err
	}
	if !t.human {
		if t.format == "jsonl" {
			return writeJSONLines(t.w, brands)
		}
		return writeJSONDoc(t.w, map[string]any{
			"schema_version": domain.SchemaVersion,
			"brands":         brands,
			"meta":           meta,
		}, true)
	}
	for _, brand := range brands {
		fmt.Fprintf(t.w, "[%d] %s\n", brand.ID, brand.Name)
	}
	switch {
	case meta.ModelRequired:
		fmt.Fprintf(t.w, "\nThis category requires a model — see 'olx models %d <brand>'.\n", c.Category)
	case meta.HasModels:
		fmt.Fprintf(t.w, "\nBrands in this category have models — see 'olx models %d <brand>'.\n", c.Category)
	}
	return nil
}

// ModelsCmd lists the models of a brand within a category.
type ModelsCmd struct {
	OutputFlags `embed:""`
	Category    int `arg:"" help:"Category ID (see 'olx categories')."`
	Brand       int `arg:"" help:"Brand ID (see 'olx brands <category>')."`
}

func (c *ModelsCmd) Run(ctx context.Context, gateway port.OlxGateway, out io.Writer) error {
	models, err := gateway.Models(ctx, c.Category, c.Brand)
	if err != nil {
		return err
	}
	t, err := openOutput(c.OutputFlags, out)
	if err != nil {
		return err
	}
	defer t.close()
	if err := rejectTabular(t, "olx"); err != nil {
		return err
	}
	if !t.human {
		if t.format == "jsonl" {
			return writeJSONLines(t.w, models)
		}
		return writeJSONDoc(t.w, map[string]any{"schema_version": domain.SchemaVersion, "models": models}, true)
	}
	for _, model := range models {
		printModel(t.w, model, 0)
	}
	return nil
}

func printModel(w io.Writer, model domain.Model, depth int) {
	fmt.Fprintf(w, "%s[%d] %s\n", strings.Repeat("  ", depth), model.ID, model.Name)
	for _, sub := range model.Models {
		printModel(w, sub, depth+1)
	}
}
