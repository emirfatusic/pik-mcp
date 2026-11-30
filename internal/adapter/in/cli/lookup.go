package cli

import (
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/mustafaGlobal/pik-mcp/internal/core/domain"
	"github.com/mustafaGlobal/pik-mcp/internal/core/port"
	"github.com/mustafaGlobal/pik-mcp/internal/core/service"
)

// CategoriesCmd lists, searches, or inspects categories.
type CategoriesCmd struct {
	OutputFlags `embed:""`

	Suggest  string `name:"suggest" help:"Suggest categories matching a keyword (GET /categories/suggest)."`
	Find     string `name:"find" help:"Find categories by name with full paths (GET /categories/find)."`
	Parent   int    `name:"parent" help:"Show children of a parent category ID."`
	Info     int    `name:"info" help:"Show metadata and posting rules for a category ID (GET /category/:id)."`
	MaxDepth *int   `name:"max-depth" help:"Maximum category tree depth to display (-1 or unset = full tree)."`
}

func (c *CategoriesCmd) Run(ctx context.Context, gateway port.PikGateway, out io.Writer) error {
	t, err := openOutput(c.OutputFlags, out)
	if err != nil {
		return err
	}
	defer t.close()
	if err := rejectTabular(t, "pik"); err != nil {
		return err
	}

	if strings.TrimSpace(c.Suggest) != "" {
		dg, ok := gateway.(port.PikDiscoveryGateway)
		if !ok {
			return fmt.Errorf("gateway does not support category suggestions")
		}
		suggestions, err := dg.SuggestCategories(ctx, c.Suggest)
		if err != nil {
			return err
		}
		if !t.human {
			if t.format == "jsonl" {
				return writeJSONLines(t.w, suggestions)
			}
			return t.writeJSON(map[string]any{"schema_version": domain.SchemaVersion, "suggestions": suggestions}, true)
		}
		for _, s := range suggestions {
			parents := ""
			if len(s.ParentCategories) > 0 {
				parents = " · " + strings.Join(s.ParentCategories, " > ")
			}
			fmt.Fprintf(t.w, "[%d] %s (%d ads)%s\n", s.ID, s.Name, s.Count, parents)
		}
		return nil
	}

	if strings.TrimSpace(c.Find) != "" {
		dg, ok := gateway.(port.PikDiscoveryGateway)
		if !ok {
			return fmt.Errorf("gateway does not support category search")
		}
		matches, err := dg.FindCategories(ctx, c.Find)
		if err != nil {
			return err
		}
		if !t.human {
			if t.format == "jsonl" {
				return writeJSONLines(t.w, matches)
			}
			return t.writeJSON(map[string]any{"schema_version": domain.SchemaVersion, "categories": matches}, true)
		}
		for _, m := range matches {
			if m.Path != "" {
				fmt.Fprintf(t.w, "[%d] %s\n", m.ID, m.Path)
			} else {
				fmt.Fprintf(t.w, "[%d] %s\n", m.ID, m.Name)
			}
		}
		return nil
	}

	if c.Info > 0 {
		dg, ok := gateway.(port.PikDiscoveryGateway)
		if !ok {
			return fmt.Errorf("gateway does not support category metadata lookup")
		}
		detail, err := dg.Category(ctx, c.Info)
		if err != nil {
			return err
		}
		if !t.human {
			if t.format == "jsonl" {
				return writeJSONDoc(t.w, detail, false)
			}
			return t.writeJSON(map[string]any{"schema_version": domain.SchemaVersion, "category": detail}, true)
		}
		fmt.Fprintf(t.w, "[%d] %s\n", detail.ID, detail.Name)
		fmt.Fprintf(t.w, "  price: %t  brand: %t (required: %t)  models: %t (required: %t)\n",
			detail.ShowPrice, detail.ShowBrand, detail.BrandRequired, detail.HasModels, detail.ModelRequired)
		fmt.Fprintf(t.w, "  condition: %t  shipping: %t  fee: %.0f  base_price: %.0f\n",
			detail.ShowCondition, detail.ShippingAvailable, detail.ListingFee, detail.BaseListingPrice)
		return nil
	}

	if c.Parent > 0 && (c.MaxDepth == nil || *c.MaxDepth <= 1) {
		if dg, ok := gateway.(port.PikDiscoveryGateway); ok {
			children, err := dg.CategoryChildren(ctx, c.Parent)
			if err == nil {
				if !t.human {
					if t.format == "jsonl" {
						return writeJSONLines(t.w, children)
					}
					return t.writeJSON(map[string]any{"schema_version": domain.SchemaVersion, "categories": children}, true)
				}
				for _, ch := range children {
					fmt.Fprintf(t.w, "[%d] %s\n", ch.ID, ch.Name)
				}
				return nil
			}
		}
	}

	cats, err := gateway.Categories(ctx)
	if err != nil {
		return err
	}
	if c.Parent > 0 || c.MaxDepth != nil {
		depth := -1
		if c.MaxDepth != nil {
			depth = *c.MaxDepth
		}
		pruned, ok := domain.PruneCategories(cats, c.Parent, depth)
		if !ok {
			return fmt.Errorf("category %d not found", c.Parent)
		}
		cats = pruned
	}
	if !t.human {
		if t.format == "jsonl" {
			return writeJSONLines(t.w, cats)
		}
		return t.writeJSON(map[string]any{"schema_version": domain.SchemaVersion, "categories": cats}, true)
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
	Countries   bool `name:"countries" help:"List all countries with ISO codes (GET /countries)."`
}

func (c *LocationsCmd) Run(ctx context.Context, gateway port.PikGateway, out io.Writer) error {
	t, err := openOutput(c.OutputFlags, out)
	if err != nil {
		return err
	}
	defer t.close()
	if err := rejectTabular(t, "pik"); err != nil {
		return err
	}
	if c.Countries {
		dg, ok := gateway.(port.PikDiscoveryGateway)
		if !ok {
			return fmt.Errorf("gateway does not support country listing")
		}
		countries, err := dg.Countries(ctx)
		if err != nil {
			return err
		}
		if !t.human {
			if t.format == "jsonl" {
				return writeJSONLines(t.w, countries)
			}
			return t.writeJSON(map[string]any{"schema_version": domain.SchemaVersion, "countries": countries}, true)
		}
		for _, co := range countries {
			if co.Code != "" {
				fmt.Fprintf(t.w, "[%d] %s (%s)\n", co.ID, co.Name, co.Code)
			} else {
				fmt.Fprintf(t.w, "[%d] %s\n", co.ID, co.Name)
			}
		}
		return nil
	}

	countries, err := gateway.Locations(ctx)
	if err != nil {
		return err
	}
	if !t.human {
		if t.format == "jsonl" {
			return writeJSONLines(t.w, countries)
		}
		return t.writeJSON(map[string]any{"schema_version": domain.SchemaVersion, "countries": countries}, true)
	}
	for _, country := range countries {
		fmt.Fprintf(t.w, "%s\n", country.Name)
		for _, canton := range country.Cantons {
			fmt.Fprintf(t.w, "  [%d] %s\n", canton.ID, canton.Name)
		}
	}
	return nil
}

// CitiesCmd lists cities of a canton, all cities, or looks up one city by ID.
type CitiesCmd struct {
	OutputFlags `embed:""`
	Canton      string `arg:"" optional:"" help:"Canton ID or name (omit or pass --all to list all cities)."`
	All         bool   `name:"all" help:"List all cities across all cantons."`
	ID          int    `name:"id" help:"Look up a single city by ID (GET /cities/:id)."`
}

func (c *CitiesCmd) Run(ctx context.Context, gateway port.PikGateway, out io.Writer) error {
	t, err := openOutput(c.OutputFlags, out)
	if err != nil {
		return err
	}
	defer t.close()
	if err := rejectTabular(t, "pik"); err != nil {
		return err
	}

	if c.ID > 0 {
		dg, ok := gateway.(port.PikDiscoveryGateway)
		if !ok {
			return fmt.Errorf("gateway does not support single-city lookup")
		}
		city, err := dg.City(ctx, c.ID)
		if err != nil {
			return err
		}
		if !t.human {
			if t.format == "jsonl" {
				return writeJSONDoc(t.w, city, false)
			}
			return t.writeJSON(map[string]any{"schema_version": domain.SchemaVersion, "city": city}, true)
		}
		zip := ""
		if city.ZipCode != nil {
			zip = fmt.Sprintf(" (%d)", *city.ZipCode)
		}
		fmt.Fprintf(t.w, "[%d] %s%s  canton=%d\n", city.ID, city.Name, zip, city.CantonID)
		return nil
	}

	if c.All || strings.TrimSpace(c.Canton) == "" {
		countries, _, err := service.LoadCityHierarchy(ctx, gateway)
		if err != nil {
			return err
		}
		var all []domain.City
		for _, co := range countries {
			for _, ca := range co.Cantons {
				all = append(all, ca.Cities...)
			}
		}
		if !t.human {
			if t.format == "jsonl" {
				return writeJSONLines(t.w, all)
			}
			return t.writeJSON(map[string]any{"schema_version": domain.SchemaVersion, "cities": all}, true)
		}
		for _, co := range countries {
			for _, ca := range co.Cantons {
				for _, city := range ca.Cities {
					fmt.Fprintf(t.w, "[%d] %s (%s)\n", city.ID, city.Name, ca.Name)
				}
			}
		}
		return nil
	}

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
	if !t.human {
		if t.format == "jsonl" {
			return writeJSONLines(t.w, cities)
		}
		return t.writeJSON(map[string]any{"schema_version": domain.SchemaVersion, "cities": cities}, true)
	}
	for _, city := range cities {
		fmt.Fprintf(t.w, "[%d] %s\n", city.ID, city.Name)
	}
	return nil
}

// BrandsCmd lists the brands of a category.
type BrandsCmd struct {
	OutputFlags `embed:""`
	Category    int `arg:"" help:"Category ID (see 'pik categories')."`
}

func (c *BrandsCmd) Run(ctx context.Context, gateway port.PikGateway, out io.Writer) error {
	brands, meta, err := gateway.Brands(ctx, c.Category)
	if err != nil {
		return err
	}
	if !meta.HasModels {
		meta.HasModels = service.DeriveHasModels(ctx, gateway, c.Category, brands)
	}
	t, err := openOutput(c.OutputFlags, out)
	if err != nil {
		return err
	}
	defer t.close()
	if err := rejectTabular(t, "pik"); err != nil {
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
		fmt.Fprintf(t.w, "\nThis category requires a model — see 'pik models %d <brand>'.\n", c.Category)
	case meta.HasModels:
		fmt.Fprintf(t.w, "\nBrands in this category have models — see 'pik models %d <brand>'.\n", c.Category)
	}
	return nil
}

// ModelsCmd lists the models of a brand within a category.
type ModelsCmd struct {
	OutputFlags `embed:""`
	Category    int `arg:"" help:"Category ID (see 'pik categories')."`
	Brand       int `arg:"" help:"Brand ID (see 'pik brands <category>')."`
}

func (c *ModelsCmd) Run(ctx context.Context, gateway port.PikGateway, out io.Writer) error {
	models, err := gateway.Models(ctx, c.Category, c.Brand)
	if err != nil {
		return err
	}
	t, err := openOutput(c.OutputFlags, out)
	if err != nil {
		return err
	}
	defer t.close()
	if err := rejectTabular(t, "pik"); err != nil {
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
