package cli

import (
	"context"
	"encoding/csv"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"text/tabwriter"

	"github.com/mustafaGlobal/pik-mcp/internal/core/domain"
	"github.com/mustafaGlobal/pik-mcp/internal/core/port"
	"github.com/mustafaGlobal/pik-mcp/internal/core/service"
)

// DealItem is one below-market deal with its benchmark statistics.
type DealItem = domain.DealItem

// DealsDocument is the schema-v1 JSON output of `pik deals --json`.
type DealsDocument = domain.DealsDocument

// DealsCmd finds listings priced significantly below the OLX market median for
// comparable items across one or more categories.
type DealsCmd struct {
	OutputFlags `embed:""`
	HTTPFlags   `embed:""`

	Keyword           string   `arg:"" optional:"" help:"Optional search keyword."`
	Category          []string `name:"category" short:"c" help:"Category ID or name (repeatable/comma-separated)."`
	Attr              []string `name:"attr" sep:"none" help:"Validated attribute filter CODE:VALUE or CODE>=NUM (repeatable; single category only)."`
	PriceFrom         *int     `name:"price-from" help:"Minimum price in KM."`
	PriceTo           *int     `name:"price-to" help:"Maximum price in KM."`
	BudgetEUR         int      `name:"budget-eur" help:"Maximum budget in EUR (applied as KM)."`
	Canton            []string `name:"canton" help:"Canton ID, name, 'all' (repeatable/comma-separated)."`
	City              []string `name:"city" help:"City ID or name (repeatable/comma-separated)."`
	State             *string  `name:"state" help:"Item condition (new or used)."`
	SellerType        string   `name:"seller-type" help:"Shop or private seller."`
	IncludeSold       bool     `name:"include-sold" help:"Include sold/reserved listings."`
	HasPrice          bool     `name:"has-price" default:"true" negatable:"" help:"Require an explicit positive price (excludes 'Po dogovoru')."`
	StrictCity        bool     `name:"strict-city" help:"Exclude listings whose title or address names another city."`
	ExcludeNoise      bool     `name:"exclude-noise" default:"true" negatable:"" help:"Exclude likely replicas, broken, wanted, or reserved listings (use --no-exclude-noise to disable)."`
	ExcludeTitle      []string `name:"exclude-title" help:"Title must not match text or /regex/ (repeatable)."`
	DedupeCrossSeller bool     `name:"dedupe-cross-seller" help:"Also collapse cross-seller/agency real-estate duplicates matching area and price."`
	PerUnit           string   `name:"per-unit" default:"auto" enum:"auto,price,m2,kvadrata" help:"Benchmark metric: auto (KM/m2 for real estate), price, or m2."`
	MinDiscount       float64  `name:"min-discount" default:"15" help:"Minimum percentage below market median (0-99)."`
	MaxCandidates     int      `name:"max-candidates" default:"12" help:"Maximum candidate listings to inspect/benchmark."`
	MaxPages          int      `name:"max-pages" default:"0" help:"Result pages per category to scan (0 = auto: 3 for real-estate unit pricing, 1 otherwise)."`
	Limit             int      `name:"limit" default:"10" help:"Maximum deals to return."`
	Currency          string   `name:"currency" default:"KM" enum:"KM,EUR" help:"Display currency (fixed 1 EUR = 1.95583 KM)."`
	NoLink            bool     `name:"no-link" help:"Omit the link column."`
	URLOnly           bool     `name:"url" help:"Print only links."`
}

func (c *DealsCmd) Run(ctx context.Context, gateway port.OlxGateway, out io.Writer) error {
	if c.MinDiscount < 0 || c.MinDiscount >= 100 {
		return fmt.Errorf("--min-discount must be between 0 and 99")
	}
	if c.MaxCandidates <= 0 {
		return fmt.Errorf("--max-candidates must be positive")
	}
	if c.Limit < 0 {
		return fmt.Errorf("--limit must be zero or positive")
	}
	if c.BudgetEUR < 0 {
		return fmt.Errorf("--budget-eur must be positive")
	}

	port.Configure(gateway, c.HTTPFlags.options())
	res := newResolver(ctx, gateway)

	catIDs, err := res.ResolveCategories(c.Category)
	if err != nil {
		return err
	}
	cantons, err := res.ResolveCantons(c.Canton)
	if err != nil {
		return err
	}
	cities, err := res.ResolveCities(c.City)
	if err != nil {
		return err
	}

	priceTo := c.PriceTo
	if c.BudgetEUR > 0 {
		km := domain.RoundKM(domain.EURToKM(float64(c.BudgetEUR)))
		if priceTo == nil || *priceTo <= 0 || km < *priceTo {
			v := km
			priceTo = &v
		}
	}

	var state string
	if c.State != nil {
		s := strings.ToLower(strings.TrimSpace(*c.State))
		if s != domain.StateNew && s != domain.StateUsed {
			return fmt.Errorf("--state must be new or used, got %q", *c.State)
		}
		state = s
	}
	if c.SellerType != "" {
		s := strings.ToLower(strings.TrimSpace(c.SellerType))
		if s != domain.SellerShop && s != domain.SellerPrivate {
			return fmt.Errorf("--seller-type must be shop or private, got %q", c.SellerType)
		}
		c.SellerType = s
	}

	var onProgress func(string)
	if !c.Quiet {
		onProgress = func(msg string) {
			fmt.Fprintln(os.Stderr, msg)
		}
	}

	deals, err := service.FindDeals(ctx, gateway, service.DealsRequest{
		Keyword:           c.Keyword,
		CategoryIDs:       catIDs,
		PriceFrom:         c.PriceFrom,
		PriceTo:           priceTo,
		CantonIDs:         cantons,
		CityIDs:           cities,
		State:             state,
		SellerType:        c.SellerType,
		AttrSpecs:         c.Attr,
		MinDiscount:       c.MinDiscount,
		MaxCandidates:     c.MaxCandidates,
		MaxPages:          c.MaxPages,
		Limit:             c.Limit,
		IncludeSold:       c.IncludeSold,
		HasPrice:          c.HasPrice,
		StrictCity:        c.StrictCity,
		ExcludeNoise:      c.ExcludeNoise,
		ExcludeTitle:      c.ExcludeTitle,
		DedupeCrossSeller: c.DedupeCrossSeller,
		PerUnit:           c.PerUnit,
		Concurrency:       c.HTTPFlags.Concurrency,
		OnProgress:        onProgress,
	})
	if err != nil {
		return err
	}

	return c.render(out, deals)
}

func (c *DealsCmd) render(out io.Writer, deals []DealItem) error {
	target, err := openOutput(c.OutputFlags, out)
	if err != nil {
		return err
	}
	defer target.close()

	if c.URLOnly {
		for _, d := range deals {
			fmt.Fprintln(target.w, d.URL)
		}
		return nil
	}

	fields := splitFields(c.Fields)
	switch target.format {
	case "json":
		if len(fields) == 0 {
			return target.writeJSON(DealsDocument{
				SchemaVersion: domain.SchemaVersion,
				Items:         deals,
			}, true)
		}
		arr := make([]any, 0, len(deals))
		for _, d := range deals {
			m, err := project(d, fields)
			if err != nil {
				return err
			}
			arr = append(arr, m)
		}
		return target.writeJSON(map[string]any{
			"schema_version": domain.SchemaVersion,
			"items":          arr,
		}, true)
	case "jsonl":
		for _, d := range deals {
			m, err := project(d, fields)
			if err != nil {
				return err
			}
			if err := target.writeJSON(m, false); err != nil {
				return err
			}
		}
		return nil
	case "csv", "tsv":
		w := csv.NewWriter(target.w)
		if target.format == "tsv" {
			w.Comma = '\t'
		}
		_ = w.Write([]string{"id", "price", "area_m2", "price_per_m2", "market_median", "benchmark_unit", "vs_market_pct", "samples", "category", "city", "title", "url"})
		for _, d := range deals {
			cat := dealCategoryLabel(d)
			city := ""
			if d.City != nil {
				city = d.City.Name
			}
			area := ""
			if d.AreaM2 != nil {
				area = trimFloat(*d.AreaM2)
			}
			pm2 := ""
			if d.PricePerM2 != nil {
				pm2 = fmt.Sprintf("%.2f", *d.PricePerM2)
			}
			_ = w.Write([]string{
				strconv.Itoa(d.ID),
				fmt.Sprintf("%.2f", d.Price.Amount),
				area,
				pm2,
				fmt.Sprintf("%.2f", d.MarketMedian),
				d.BenchmarkUnit,
				fmt.Sprintf("%.1f", d.VsMarketPct),
				strconv.Itoa(d.MarketSamples),
				cat,
				city,
				d.Title,
				d.URL,
			})
		}
		w.Flush()
		return w.Error()
	default:
		if len(deals) == 0 {
			fmt.Fprintln(target.w, "No deals found matching the market threshold.")
			return nil
		}
		tw := tabwriter.NewWriter(target.w, 0, 2, 2, ' ', 0)
		if c.NoLink {
			fmt.Fprintln(tw, "ID\tPRICE\tMEDIAN\tVS MKT\tSAMPLES\tCATEGORY\tCITY\tTITLE")
		} else {
			fmt.Fprintln(tw, "ID\tPRICE\tMEDIAN\tVS MKT\tSAMPLES\tCATEGORY\tCITY\tTITLE\tURL")
		}
		for _, d := range deals {
			cat := dealCategoryLabel(d)
			city := ""
			if d.City != nil {
				city = d.City.Name
			}
			title := d.Title
			if !c.Wide && !c.NoTrunc && len(title) > 45 {
				title = title[:42] + "..."
			}
			priceStr := domain.FormatMoney(d.Price.Amount, c.Currency)
			medianStr := domain.FormatMoney(d.MarketMedian, c.Currency)
			if d.BenchmarkUnit == "KM/m2" {
				if d.PricePerM2 != nil {
					pm2 := *d.PricePerM2
					if c.Currency == domain.CurrencyEUR {
						pm2 = domain.KMToEUR(pm2)
					}
					priceStr = fmt.Sprintf("%s (%s/m2)", priceStr, domain.FormatMoney(pm2, c.Currency))
				}
				med := d.MarketMedian
				if c.Currency == domain.CurrencyEUR {
					med = domain.KMToEUR(med)
				}
				medianStr = domain.FormatMoney(med, c.Currency) + "/m2"
			}
			row := fmt.Sprintf("%d\t%s\t%s\t-%.0f%%\t%d\t%s\t%s\t%s",
				d.ID,
				priceStr,
				medianStr,
				d.VsMarketPct,
				d.MarketSamples,
				cat,
				city,
				title,
			)
			if !c.NoLink {
				row += "\t" + d.URL
			}
			fmt.Fprintln(tw, row)
		}
		return tw.Flush()
	}
}

func dealCategoryLabel(d DealItem) string {
	if d.Category != nil {
		if d.Category.Name != "" {
			return d.Category.Name
		}
		if d.Category.ID != 0 {
			return strconv.Itoa(d.Category.ID)
		}
	}
	return ""
}
