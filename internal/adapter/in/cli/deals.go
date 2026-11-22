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
	Brand             []string `name:"brand" help:"Brand ID or name (repeatable/comma-separated; names need single -c)."`
	Model             []string `name:"model" help:"Model ID or name (repeatable/comma-separated; names need single -c and --brand)."`
	Attr              []string `name:"attr" sep:"none" help:"Validated attribute filter CODE:VALUE or CODE>=NUM (repeatable; single category only)."`
	PriceFrom         *int     `name:"price-from" help:"Minimum price in KM."`
	PriceTo           *int     `name:"price-to" help:"Maximum price in KM."`
	BudgetEUR         int      `name:"budget-eur" help:"Maximum budget in EUR (applied as KM)."`
	Canton            []string `name:"canton" help:"Canton ID, name, 'all' (repeatable/comma-separated)."`
	City              []string `name:"city" help:"City ID or name (repeatable/comma-separated)."`
	State             *string  `name:"state" help:"Item condition (new or used)."`
	SellerType        string   `name:"seller-type" help:"Shop or private seller."`
	MinYear           *int     `name:"min-year" help:"Minimum year."`
	MaxYear           *int     `name:"max-year" help:"Maximum year."`
	MinKM             *int     `name:"min-km" help:"Minimum mileage."`
	MaxKM             *int     `name:"max-km" help:"Maximum mileage."`
	MinPower          *int     `name:"min-power" help:"Minimum power in kW."`
	MaxPower          *int     `name:"max-power" help:"Maximum power in kW."`
	MinHP             *int     `name:"min-hp" help:"Minimum power in HP/KS."`
	MaxHP             *int     `name:"max-hp" help:"Maximum power in HP/KS."`
	Fuel              string   `name:"fuel" help:"Fuel: benzin, dizel, plin, hibrid, mild hibrid, plug in hibrid, elektro (comma-separated for OR)."`
	Transmission      string   `name:"transmission" help:"manual or automatic."`
	MinRAMGB          *int     `name:"min-ram" help:"Minimum RAM in GB (derived from title/detail for tech listings)."`
	MaxRAMGB          *int     `name:"max-ram" help:"Maximum RAM in GB (derived from title/detail for tech listings)."`
	MinSSDGB          *int     `name:"min-ssd" help:"Minimum SSD capacity in GB (derived from title/detail for tech listings)."`
	CPU               string   `name:"cpu" help:"CPU vendor/tier/model filter, e.g. i5, i7, ryzen5, ryzen7, m1 (comma-separated for OR)."`
	MinCPUGen         *int     `name:"min-cpu-gen" help:"Minimum CPU generation (e.g. 10 for Intel >= 10th gen or Ryzen >= 4000)."`
	RAMType           string   `name:"ram-type" help:"RAM type filter, e.g. ddr4, ddr5, lpddr5 (comma-separated for OR)."`
	MinPhotos         int      `name:"min-photos" help:"Minimum number of photos."`
	HasDescription    bool     `name:"has-description" help:"Only listings with a description."`
	DescContains      []string `name:"desc-contains" help:"Description must match text, word:<term>, or /regex/ (repeatable)."`
	DescExcludes      []string `name:"desc-excludes" help:"Description must not match text, word:<term>, or /regex/ (repeatable)."`
	TitleContains     []string `name:"title-contains" help:"Title must match text, word:<term>, or /regex/ (repeatable)."`
	Require           []string `name:"require" help:"Require explicitly true equipment, e.g. abs,esp,ac."`
	IncludeSold       bool     `name:"include-sold" help:"Include sold/reserved listings."`
	HasPrice          bool     `name:"has-price" default:"true" negatable:"" help:"Require an explicit positive price (excludes 'Po dogovoru')."`
	StrictCity        bool     `name:"strict-city" help:"Exclude listings whose title or address names another city."`
	ExcludeNoise      bool     `name:"exclude-noise" default:"true" negatable:"" help:"Exclude likely replicas, broken, wanted, or reserved listings (use --no-exclude-noise to disable)."`
	ExcludeForeign    bool     `name:"exclude-foreign" help:"Exclude foreign-plate / un-customs-cleared vehicles ('stranac')."`
	ExcludeTitle      []string `name:"exclude-title" help:"Title must not match text, word:<term>, or /regex/ (repeatable)."`
	ExcludeBrand      []string `name:"exclude-brand" help:"Exclude brand ID or name (repeatable/comma-separated; names resolved when -c is set)."`
	ExcludeModel      []string `name:"exclude-model" help:"Exclude model ID or name (repeatable/comma-separated)."`
	DedupeCrossSeller bool     `name:"dedupe-cross-seller" help:"Also collapse cross-seller/agency real-estate duplicates matching area and price."`
	PerUnit           string   `name:"per-unit" default:"auto" enum:"auto,price,m2,kvadrata" help:"Benchmark metric: auto (KM/m2 for real estate), price, or m2."`
	MinDiscount       float64  `name:"min-discount" default:"15" help:"Minimum percentage below market median (-99 to 99; negative includes near-market listings)."`
	MaxCandidates     int      `name:"max-candidates" default:"0" help:"Maximum candidate listings to inspect/benchmark (0 = all fetched candidates)."`
	MaxPages          int      `name:"max-pages" default:"0" help:"Result pages per category to scan (0 = auto: 5 scoped, 3 real-estate, 2 unscoped)."`
	All               bool     `name:"all" help:"Scan all available result pages (up to 50 pages / 5,000 ads per category)."`
	Limit             int      `name:"limit" default:"10" help:"Maximum deals to return (ignored when --buckets is set)."`
	Buckets           string   `name:"buckets" help:"Split results across budget ranges: count (e.g. 4) or ranges (e.g. 0-4500,4501-8000,8001-11500,11501-15000)."`
	PerBucket         int      `name:"per-bucket" default:"3" help:"Maximum deals to keep per budget bucket when --buckets is set."`
	Details           bool     `name:"details" help:"Include hydrated detail objects on returned deals."`
	Verify            bool     `name:"verify" default:"true" negatable:"" help:"Verify top deal details (city, customs, description traps) after benchmarking."`
	ExactModel        bool     `name:"exact-model" help:"Hydrate candidates upfront to benchmark by exact OLX model ID instead of title keywords (when available)."`
	Currency          string   `name:"currency" default:"KM" enum:"KM,EUR" help:"Display currency (fixed 1 EUR = 1.95583 KM)."`
	NoLink            bool     `name:"no-link" help:"Omit the link column."`
	URLOnly           bool     `name:"url" help:"Print only links."`
}

func (c *DealsCmd) Run(ctx context.Context, gateway port.OlxGateway, out io.Writer) error {
	if c.MinDiscount < -99 || c.MinDiscount >= 100 {
		return fmt.Errorf("--min-discount must be between -99 and 99")
	}
	if c.MaxCandidates < 0 {
		return fmt.Errorf("--max-candidates must be zero or positive")
	}
	if c.Limit < 0 {
		return fmt.Errorf("--limit must be zero or positive")
	}
	if c.PerBucket < 0 {
		return fmt.Errorf("--per-bucket must be zero or positive")
	}
	if c.BudgetEUR < 0 {
		return fmt.Errorf("--budget-eur must be positive")
	}

	port.Configure(gateway, c.HTTPFlags.options())
	res := newResolver(ctx, gateway)
	res.setVerbose(c.HTTPFlags.Verbose, os.Stderr)

	catIDs, err := res.ResolveCategories(c.Category)
	if err != nil {
		return err
	}
	var singleCat *int
	if len(catIDs) == 1 {
		v := catIDs[0]
		singleCat = &v
	}
	brands, err := res.ResolveBrands(singleCat, c.Brand)
	if err != nil {
		return err
	}
	models, err := res.ResolveModels(singleCat, brandIDsOr(brands, c.Brand), c.Model)
	if err != nil {
		return err
	}
	var catPtrs []*int
	for _, id := range catIDs {
		v := id
		catPtrs = append(catPtrs, &v)
	}
	exBrandIDs, exBrandNames, err := res.ResolveExcludeBrands(catPtrs, c.ExcludeBrand)
	if err != nil {
		return err
	}
	exModelIDs, exModelNames, err := res.ResolveExcludeModels(singleCat, brandIDsOr(brands, c.Brand), c.ExcludeModel)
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

	minPower, maxPower := domain.ResolvePowerBounds(c.MinPower, c.MaxPower, c.MinHP, c.MaxHP)
	fields := splitFields(c.Fields)
	deals, err := service.FindDeals(ctx, gateway, service.DealsRequest{
		Keyword:           c.Keyword,
		CategoryIDs:       catIDs,
		BrandIDs:          brands,
		ModelIDs:          models,
		PriceFrom:         c.PriceFrom,
		PriceTo:           priceTo,
		CantonIDs:         cantons,
		CityIDs:           cities,
		State:             state,
		SellerType:        c.SellerType,
		AttrSpecs:         c.Attr,
		Fuel:              c.Fuel,
		Transmission:      c.Transmission,
		MinYear:           c.MinYear,
		MaxYear:           c.MaxYear,
		MinKM:             c.MinKM,
		MaxKM:             c.MaxKM,
		MinPower:          minPower,
		MaxPower:          maxPower,
		MinRAMGB:          c.MinRAMGB,
		MaxRAMGB:          c.MaxRAMGB,
		MinSSDGB:          c.MinSSDGB,
		CPU:               c.CPU,
		MinCPUGen:         c.MinCPUGen,
		RAMType:           c.RAMType,
		MinPhotos:         c.MinPhotos,
		HasDescription:    c.HasDescription,
		DescContains:      c.DescContains,
		DescExcludes:      c.DescExcludes,
		TitleContains:     c.TitleContains,
		Require:           splitList(c.Require),
		MinDiscount:       c.MinDiscount,
		MaxCandidates:     c.MaxCandidates,
		MaxPages:          c.MaxPages,
		All:               c.All,
		Limit:             c.Limit,
		Buckets:           c.Buckets,
		PerBucket:         c.PerBucket,
		IncludeSold:       c.IncludeSold,
		HasPrice:          c.HasPrice,
		StrictCity:        c.StrictCity,
		ExcludeNoise:      c.ExcludeNoise,
		ExcludeForeign:    c.ExcludeForeign,
		ExcludeTitle:      c.ExcludeTitle,
		ExcludeBrandIDs:   exBrandIDs,
		ExcludeBrands:     exBrandNames,
		ExcludeModelIDs:   exModelIDs,
		ExcludeModels:     exModelNames,
		DedupeCrossSeller: c.DedupeCrossSeller,
		Details:           c.Details || fieldsNeedDetails(fields),
		VerifyDetails:     c.Verify,
		ExactModel:        c.ExactModel,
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
	if deals == nil {
		deals = []DealItem{}
	}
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
		_ = w.Write([]string{"id", "price", "area_m2", "price_per_m2", "market_median", "benchmark_unit", "vs_market_pct", "samples", "category", "city", "year", "km", "budget_range", "title", "url"})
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
			yr := ""
			if d.Year != nil {
				yr = strconv.Itoa(*d.Year)
			}
			kmStr := ""
			if d.KM != nil {
				kmStr = strconv.Itoa(*d.KM)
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
				yr,
				kmStr,
				d.BudgetRange,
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
		hasBuckets := false
		hasVehicles := false
		for _, d := range deals {
			if d.BudgetRange != "" {
				hasBuckets = true
			}
			if d.Year != nil || d.KM != nil {
				hasVehicles = true
			}
		}
		tw := tabwriter.NewWriter(target.w, 0, 2, 2, ' ', 0)
		var hdr []string
		if hasBuckets {
			hdr = append(hdr, "BUDGET")
		}
		hdr = append(hdr, "ID", "PRICE", "MEDIAN", "VS MKT", "SAMPLES")
		if hasVehicles {
			hdr = append(hdr, "YEAR", "KM")
		} else {
			hdr = append(hdr, "CATEGORY")
		}
		hdr = append(hdr, "CITY", "TITLE")
		if !c.NoLink {
			hdr = append(hdr, "URL")
		}
		fmt.Fprintln(tw, strings.Join(hdr, "\t"))
		for _, d := range deals {
			cat := dealCategoryLabel(d)
			city := ""
			if d.City != nil {
				city = d.City.Name
			}
			title := d.Title
			if !c.Wide && !c.NoTrunc {
				title = truncate(title, 45)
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
			var cols []string
			if hasBuckets {
				cols = append(cols, d.BudgetRange)
			}
			vsMkt := fmt.Sprintf("-%.0f%%", d.VsMarketPct)
			if d.VsMarketPct < 0 {
				vsMkt = fmt.Sprintf("+%.0f%%", -d.VsMarketPct)
			}
			cols = append(cols,
				strconv.Itoa(d.ID),
				priceStr,
				medianStr,
				vsMkt,
				strconv.Itoa(d.MarketSamples),
			)
			if hasVehicles {
				yr := "-"
				if d.Year != nil {
					yr = strconv.Itoa(*d.Year)
				}
				kmStr := "-"
				if d.KM != nil {
					kmStr = fmt.Sprintf("%dk", *d.KM/1000)
				}
				cols = append(cols, yr, kmStr)
			} else {
				cols = append(cols, cat)
			}
			cols = append(cols, city, title)
			if !c.NoLink {
				cols = append(cols, d.URL)
			}
			fmt.Fprintln(tw, strings.Join(cols, "\t"))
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
