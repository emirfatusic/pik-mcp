package cli

import (
	"context"
	"encoding/csv"
	"fmt"
	"io"
	"math"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"text/tabwriter"

	"github.com/mustafaGlobal/pik-mcp/internal/core/domain"
	"github.com/mustafaGlobal/pik-mcp/internal/core/port"
)

// DealsCmd finds listings priced significantly below the OLX market median for
// comparable items across one or more categories.
type DealsCmd struct {
	OutputFlags `embed:""`
	HTTPFlags   `embed:""`

	Keyword       string   `arg:"" optional:"" help:"Optional search keyword."`
	Category      []string `name:"category" short:"c" help:"Category ID or name (repeatable/comma-separated)."`
	PriceFrom     *int     `name:"price-from" help:"Minimum price in KM."`
	PriceTo       *int     `name:"price-to" help:"Maximum price in KM."`
	BudgetEUR     int      `name:"budget-eur" help:"Maximum budget in EUR (applied as KM)."`
	Canton        []string `name:"canton" help:"Canton ID, name, 'all' (repeatable/comma-separated)."`
	City          []string `name:"city" help:"City ID or name (repeatable/comma-separated)."`
	State         *string  `name:"state" help:"Item condition (new or used)."`
	SellerType    string   `name:"seller-type" help:"Shop or private seller."`
	ExcludeNoise  bool     `name:"exclude-noise" default:"true" negatable:"" help:"Exclude likely replicas, broken, or parts-only listings (use --no-exclude-noise to disable)."`
	MinDiscount   float64  `name:"min-discount" default:"15" help:"Minimum percentage below market median (0-99)."`
	MaxCandidates int      `name:"max-candidates" default:"12" help:"Maximum candidate listings to benchmark against market prices."`
	Limit         int      `name:"limit" default:"10" help:"Maximum deals to return."`
	Currency      string   `name:"currency" default:"KM" enum:"KM,EUR" help:"Display currency (fixed 1 EUR = 1.95583 KM)."`
	NoLink        bool     `name:"no-link" help:"Omit the link column."`
	URLOnly       bool     `name:"url" help:"Print only links."`
}

// DealItem is one below-market deal with its benchmark statistics.
type DealItem struct {
	domain.SearchItem
	MarketMedian   float64 `json:"market_median"`
	MarketMin      float64 `json:"market_min"`
	MarketMax      float64 `json:"market_max"`
	MarketSamples  int     `json:"market_samples"`
	VsMarketPct    float64 `json:"vs_market_pct"`
	BenchmarkQuery string  `json:"benchmark_query"`
}

// DealsDocument is the schema-v1 JSON output of `pik deals --json`.
type DealsDocument struct {
	SchemaVersion int        `json:"schema_version"`
	Items         []DealItem `json:"items"`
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

	var catPtrs []*int
	if len(catIDs) == 0 {
		catPtrs = []*int{nil}
	} else {
		for _, id := range catIDs {
			v := id
			catPtrs = append(catPtrs, &v)
		}
	}

	seen := map[int]bool{}
	var perCat [][]domain.Ad
	for _, catPtr := range catPtrs {
		q := domain.SearchQuery{
			Keyword:    c.Keyword,
			CategoryID: catPtr,
			PriceFrom:  c.PriceFrom,
			PriceTo:    priceTo,
			CantonIDs:  cantons,
			CityIDs:    cities,
			State:      state,
			PerPage:    domain.DefaultPerPage,
			Page:       1,
		}
		sr, err := gateway.SearchAds(ctx, q)
		if err != nil {
			return err
		}
		var group []domain.Ad
		for _, ad := range sr.Ads {
			if seen[ad.ID] || ad.Price <= 0 {
				continue
			}
			seen[ad.ID] = true
			group = append(group, ad)
		}
		res.Enrich(group)
		fres := domain.ApplyFilters(group, nil, domain.ListingFilters{
			Availability: domain.AvailabilityAvailable,
			SellerType:   c.SellerType,
			ExcludeNoise: c.ExcludeNoise,
		})
		deduped := domain.Dedupe(fres.Ads, false).Ads
		if len(deduped) > 0 {
			perCat = append(perCat, deduped)
		}
	}

	var candidates []domain.Ad
	for idx := 0; len(candidates) < c.MaxCandidates; idx++ {
		added := false
		for _, group := range perCat {
			if idx < len(group) {
				candidates = append(candidates, group[idx])
				added = true
				if len(candidates) >= c.MaxCandidates {
					break
				}
			}
		}
		if !added {
			break
		}
	}

	if !c.Quiet {
		fmt.Fprintf(os.Stderr, "benchmarking %d candidates against market prices...\n", len(candidates))
	}

	type benchResult struct {
		deal *DealItem
	}
	results := make([]benchResult, len(candidates))
	var wg sync.WaitGroup
	for i, ad := range candidates {
		i, ad := i, ad
		wg.Add(1)
		go func() {
			defer wg.Done()
			query := domain.ExtractDealBenchmarkQuery(ad.Title, ad.BrandName)
			if query == "" {
				return
			}
			var catPtr *int
			if ad.CategoryID != 0 {
				v := ad.CategoryID
				catPtr = &v
			}
			sr, err := gateway.SearchAds(ctx, domain.SearchQuery{
				Keyword:    query,
				CategoryID: catPtr,
				PerPage:    domain.DefaultPerPage,
				Page:       1,
			})
			if err != nil {
				return
			}
			marketFiltered := domain.ApplyFilters(sr.Ads, nil, domain.ListingFilters{
				Availability: domain.AvailabilityAvailable,
				ExcludeNoise: true,
			}).Ads
			var comparable []domain.Ad
			for _, m := range marketFiltered {
				if m.Price > 0 && m.Price >= ad.Price*0.35 {
					comparable = append(comparable, m)
				}
			}
			ps := domain.ComputePriceStats(comparable)
			if ps == nil || ps.Count < 3 || ps.Median <= 0 {
				return
			}
			pct := (ps.Median - ad.Price) / ps.Median * 100
			if pct < c.MinDiscount {
				return
			}
			results[i] = benchResult{
				deal: &DealItem{
					SearchItem:     domain.NewSearchItem(ad, nil),
					MarketMedian:   ps.Median,
					MarketMin:      ps.Min,
					MarketMax:      ps.Max,
					MarketSamples:  ps.Count,
					VsMarketPct:    math.Round(pct*100) / 100,
					BenchmarkQuery: query,
				},
			}
		}()
	}
	wg.Wait()

	var deals []DealItem
	for _, r := range results {
		if r.deal != nil {
			deals = append(deals, *r.deal)
		}
	}
	sort.SliceStable(deals, func(i, j int) bool {
		return deals[i].VsMarketPct > deals[j].VsMarketPct
	})
	if c.Limit > 0 && len(deals) > c.Limit {
		deals = deals[:c.Limit]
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
			return writeJSONDoc(target.w, DealsDocument{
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
		return writeJSONDoc(target.w, map[string]any{
			"schema_version": domain.SchemaVersion,
			"items":          arr,
		}, true)
	case "jsonl":
		for _, d := range deals {
			m, err := project(d, fields)
			if err != nil {
				return err
			}
			if err := writeJSONDoc(target.w, m, false); err != nil {
				return err
			}
		}
		return nil
	case "csv", "tsv":
		w := csv.NewWriter(target.w)
		if target.format == "tsv" {
			w.Comma = '\t'
		}
		_ = w.Write([]string{"id", "price", "market_median", "vs_market_pct", "samples", "category", "city", "title", "url"})
		for _, d := range deals {
			cat := ""
			if d.Category != nil {
				cat = d.Category.Name
				if cat == "" && d.Category.ID != 0 {
					cat = strconv.Itoa(d.Category.ID)
				}
			}
			city := ""
			if d.City != nil {
				city = d.City.Name
			}
			_ = w.Write([]string{
				strconv.Itoa(d.ID),
				fmt.Sprintf("%.2f", d.Price.Amount),
				fmt.Sprintf("%.2f", d.MarketMedian),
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
			cat := ""
			if d.Category != nil {
				cat = d.Category.Name
				if cat == "" && d.Category.ID != 0 {
					cat = strconv.Itoa(d.Category.ID)
				}
			}
			city := ""
			if d.City != nil {
				city = d.City.Name
			}
			title := d.Title
			if !c.Wide && !c.NoTrunc && len(title) > 45 {
				title = title[:42] + "..."
			}
			row := fmt.Sprintf("%d\t%s\t%s\t-%.0f%%\t%d\t%s\t%s\t%s",
				d.ID,
				domain.FormatMoney(d.Price.Amount, c.Currency),
				domain.FormatMoney(d.MarketMedian, c.Currency),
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
