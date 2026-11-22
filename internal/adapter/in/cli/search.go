package cli

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/charmbracelet/x/term"

	"github.com/mustafaGlobal/pik-mcp/internal/core/domain"
	"github.com/mustafaGlobal/pik-mcp/internal/core/port"
	"github.com/mustafaGlobal/pik-mcp/internal/core/service"
)

var isStderrTermFn = func() bool { return term.IsTerminal(os.Stderr.Fd()) }

// SearchCmd searches listings on OLX.ba. Filters accept IDs or human names
// (cantons/cities/brands/models); validated attribute filters are echoed.
type SearchCmd struct {
	OutputFlags `embed:""`
	HTTPFlags   `embed:""`

	Keyword     string   `arg:"" optional:"" help:"Search keyword (supports 'a | b' or 'a OR b')."`
	Or          []string `name:"or" sep:"none" help:"Additional OR search keyword (repeatable; merged and deduplicated)."`
	Category    []string `name:"category" short:"c" help:"Category ID or name (repeatable/comma-separated)."`
	Brand       []string `name:"brand" help:"Brand ID or name (repeatable/comma-separated; names need -c)."`
	Model       []string `name:"model" help:"Model ID or name (repeatable/comma-separated; names need -c and --brand)."`
	PriceFrom   *int     `name:"price-from" help:"Minimum price in KM."`
	PriceTo     *int     `name:"price-to" help:"Maximum price in KM."`
	Canton      []string `name:"canton" help:"Canton ID, name, 'all' (repeatable/comma-separated)."`
	Cantons     string   `name:"cantons" help:"Comma-separated canton IDs/names (alias of repeated --canton)."`
	City        []string `name:"city" help:"City ID or name (repeatable/comma-separated)."`
	Near        string   `name:"near" help:"Centre for distance filtering: city name or lat,lon."`
	Radius      *float64 `name:"radius" help:"Radius in km with --near (default 50; 0 or --sort-by distance sorts without filtering)."`
	Attr        []string `name:"attr" sep:"none" help:"Validated attribute filter CODE:VALUE or CODE>=NUM (repeatable; comma or | for OR), e.g. display-incha:14,14.1."`
	State       *string  `name:"state" help:"Item condition."`
	ListingType *string  `name:"listing-type" help:"Listing type."`
	SortBy      *string  `name:"sort-by" help:"Sort field: year,km,price,created,renewed,distance,discount,price_per_m2."`
	SortOrder   *string  `name:"sort-order" help:"Sort direction."`
	PerPage     int      `name:"per-page" help:"Results per page (default 40, max 100)."`
	Page        int      `name:"page" short:"p" default:"1" help:"Result page."`

	All      bool `name:"all" help:"Fetch every page until exhausted."`
	MaxPages int  `name:"max-pages" help:"Stop after N pages (implies paging)."`
	Limit    int  `name:"limit" help:"Keep at most N rows after filtering and sorting."`

	Details     bool `name:"details" help:"Hydrate every row with its listing detail."`
	HydrateTop  int  `name:"hydrate-top" help:"After card-level filtering and sorting, hydrate details only for the top N candidates."`
	Summary     bool `name:"summary" help:"Compact summary view with description snippet and delivery (implies --details)."`
	Delivery    bool `name:"delivery" help:"Only listings with delivery/shipping enabled (implies --details)."`
	Available   bool `name:"available" help:"Only available=true (the default)."`
	IncludeSold bool `name:"include-sold" aliases:"all-statuses" help:"Include sold/reserved/inactive listings, flagged."`
	OnlySold    bool `name:"only-sold" help:"Only sold/reserved listings (QC/debug)."`

	MinYear      *int   `name:"min-year" help:"Minimum year."`
	MaxYear      *int   `name:"max-year" help:"Maximum year."`
	MinKM        *int   `name:"min-km" help:"Minimum mileage."`
	MaxKM        *int   `name:"max-km" help:"Maximum mileage."`
	MinPower     *int   `name:"min-power" help:"Minimum power in kW."`
	MaxPower     *int   `name:"max-power" help:"Maximum power in kW."`
	MinHP        *int   `name:"min-hp" help:"Minimum power in HP/KS."`
	MaxHP        *int   `name:"max-hp" help:"Maximum power in HP/KS."`
	Fuel         string `name:"fuel" help:"Fuel: benzin, dizel, plin, hibrid, mild hibrid, plug in hibrid, elektro (comma-separated for OR)."`
	Transmission string `name:"transmission" help:"manual or automatic."`

	MinRAMGB  *int   `name:"min-ram" help:"Minimum RAM in GB (derived from title/detail for tech listings)."`
	MaxRAMGB  *int   `name:"max-ram" help:"Maximum RAM in GB (derived from title/detail for tech listings)."`
	MinSSDGB  *int   `name:"min-ssd" help:"Minimum SSD capacity in GB (derived from title/detail for tech listings)."`
	CPU       string `name:"cpu" help:"CPU vendor/tier/model filter, e.g. i5, i7, ryzen5, ryzen7, m1 (comma-separated for OR)."`
	MinCPUGen *int   `name:"min-cpu-gen" help:"Minimum CPU generation (e.g. 10 for Intel >= 10th gen or Ryzen >= 4000)."`
	RAMType   string `name:"ram-type" help:"RAM type filter, e.g. ddr4, ddr5, lpddr5 (comma-separated for OR)."`

	SellerType     string   `name:"seller-type" help:"Shop or private seller."`
	MinPhotos      int      `name:"min-photos" help:"Minimum number of photos."`
	HasDescription bool     `name:"has-description" help:"Only listings with a description (implies --details)."`
	DescContains   []string `name:"desc-contains" help:"Description must match text, word:<term>, or /regex/ (repeatable; implies --details)."`
	DescExcludes   []string `name:"desc-excludes" help:"Description must not match text, word:<term>, or /regex/ (repeatable; implies --details)."`
	TitleContains  []string `name:"title-contains" aliases:"title-regex" help:"Title must match text, word:<term>, or /regex/ (repeatable)."`
	ExcludeTitle   []string `name:"exclude-title" help:"Title must not match text, word:<term>, or /regex/ (repeatable)."`
	ExcludeBrand   []string `name:"exclude-brand" help:"Exclude brand ID or name (repeatable/comma-separated; names resolved when -c is set)."`
	ExcludeModel   []string `name:"exclude-model" help:"Exclude model ID or name (repeatable/comma-separated)."`
	Require        []string `name:"require" help:"Require explicitly true equipment, e.g. abs,esp,ac (implies --details)."`
	NewerThan      string   `name:"newer-than" help:"Only ads created within this age, e.g. 7d."`
	UpdatedSince   string   `name:"updated-since" help:"Only ads updated since YYYY-MM-DD (implies --details)."`

	Dedupe            bool `name:"dedupe" default:"true" negatable:"" help:"Group duplicate ads (use --no-dedupe to disable)."`
	ShowDuplicates    bool `name:"show-duplicates" help:"Show every duplicate, marked with duplicate_of."`
	DedupeCrossSeller bool `name:"dedupe-cross-seller" help:"Also collapse cross-seller/agency duplicates matching area and price."`
	HasPrice          bool `name:"has-price" help:"Only listings with an explicit positive price (excludes 'Po dogovoru')."`
	StrictCity        bool `name:"strict-city" help:"Exclude listings whose title or address names another city."`

	Facets        string `name:"facets" help:"Aggregate counts, e.g. brand,fuel,year."`
	Count         bool   `name:"count" help:"Print only the result count."`
	FastCount     bool   `name:"fast-count" help:"Return the raw server total from page 1 without fetching all pages (implies --count; skips client filters)."`
	Currency       string  `name:"currency" default:"KM" enum:"KM,EUR" help:"Display currency (fixed 1 EUR = 1.95583 KM)."`
	BudgetEUR      int     `name:"budget-eur" help:"Maximum budget in EUR (applied as KM)."`
	ShowDiscounts  bool    `name:"show-discounts" help:"Add the old → new price and discount."`
	OnlyDiscounted bool    `name:"only-discounted" help:"Only keep listings with an active discount."`
	MinDiscount    float64 `name:"min-discount" help:"Minimum discount percentage (0-100)."`
	ExcludeNoise   bool    `name:"exclude-noise" aliases:"clean,working-only" help:"Exclude likely replicas, broken, or parts-only listings."`
	ExcludeForeign bool    `name:"exclude-foreign" help:"Exclude foreign-plate / un-customs-cleared vehicles ('stranac')."`
	PriceStats     bool    `name:"price-stats" help:"Compute price statistics (min, median, mean, max) in meta and stderr."`

	Explain bool `name:"explain" help:"Print the resolved request and each filter's server/client source."`
	Stats   bool `name:"stats" help:"Print machine-readable pagination metadata on stderr."`

	NoLink   bool `name:"no-link" help:"Omit the link column."`
	URLOnly  bool `name:"url" help:"Print only links."`
	IDsOnly  bool `name:"ids-only" help:"Print only matching listing IDs, one per line."`
	Open     bool `name:"open" help:"Open the first result in the default browser."`
	CopyLink bool `name:"copy-link" help:"Copy the first result link to the clipboard."`

	skipConfigure bool
	collectedAds  *[]domain.Ad
	errWriter     io.Writer
}

func (c *SearchCmd) errOut() io.Writer {
	if c.errWriter != nil {
		return c.errWriter
	}
	return os.Stderr
}

func (c *SearchCmd) Run(ctx context.Context, gateway port.OlxGateway, out io.Writer) error {
	if c.HydrateTop < 0 {
		return fmt.Errorf("--hydrate-top must be zero or positive")
	}
	if c.FastCount {
		c.Count = true
	}
	if !c.skipConfigure {
		port.Configure(gateway, c.HTTPFlags.options())
	}
	res := newResolver(ctx, gateway)
	res.setVerbose(c.HTTPFlags.Verbose, c.errOut())
	plan, err := c.buildPlan(ctx, gateway, res)
	if err != nil {
		return err
	}
	if err := validateSort(c); err != nil {
		return err
	}

	cantonValues := append([]string{}, c.Canton...)
	if c.Cantons != "" {
		cantonValues = append(cantonValues, c.Cantons)
	}
	cantons, err := res.ResolveCantons(cantonValues)
	if err != nil {
		return err
	}
	cities, err := res.ResolveCities(c.City)
	if err != nil {
		return err
	}
	brands, err := res.ResolveBrands(plan.q.CategoryID, c.Brand)
	if err != nil {
		return err
	}
	models, err := res.ResolveModels(plan.q.CategoryID, brandIDsOr(brands, c.Brand), c.Model)
	if err != nil {
		return err
	}
	plan.q.CantonIDs = cantons
	plan.q.CityIDs = cities
	plan.q.BrandIDs = brands
	plan.q.ModelIDs = models
	if c.StrictCity && len(cities) > 0 {
		plan.filters.TargetCities, plan.filters.OtherCities = service.ResolveStrictCityNames(ctx, gateway, cities, nil)
	}
	if len(cantons) > 0 {
		plan.reports = append(plan.reports, domain.FilterReport{Name: "canton", Value: joinInts(cantons), Kind: "id", Source: domain.FilterServer, Applied: true})
	}
	if len(cities) > 0 {
		plan.reports = append(plan.reports, domain.FilterReport{Name: "city", Value: joinInts(cities), Kind: "id", Source: domain.FilterServer, Applied: true})
	}
	if len(brands) > 0 {
		plan.reports = append(plan.reports, domain.FilterReport{Name: "brand", Value: joinInts(brands), Kind: "id", Source: domain.FilterServer, Applied: true})
	}
	if len(models) > 0 {
		plan.reports = append(plan.reports, domain.FilterReport{Name: "model", Value: joinInts(models), Kind: "id", Source: domain.FilterServer, Applied: true})
	}
	if rawBrands := domain.SplitCommaValues(c.ExcludeBrand); len(rawBrands) > 0 {
		exBrandIDs, exBrandNames, err := res.ResolveExcludeBrands(plan.categoryIDs, c.ExcludeBrand)
		if err != nil {
			return err
		}
		plan.filters.ExcludeBrandIDs = exBrandIDs
		plan.filters.ExcludeBrands = exBrandNames
		note := ""
		if len(exBrandIDs) > 0 {
			note = "ids: " + joinInts(exBrandIDs)
		}
		plan.reports = append(plan.reports, domain.FilterReport{
			Name: "exclude_brand", Value: strings.Join(rawBrands, ","), Kind: "brand", Source: domain.FilterClient, Applied: true, Note: note,
		})
	}
	if rawModels := domain.SplitCommaValues(c.ExcludeModel); len(rawModels) > 0 {
		exModelIDs, exModelNames, err := res.ResolveExcludeModels(plan.q.CategoryID, brandIDsOr(brands, c.Brand), c.ExcludeModel)
		if err != nil {
			return err
		}
		plan.filters.ExcludeModelIDs = exModelIDs
		plan.filters.ExcludeModels = exModelNames
		note := ""
		if len(exModelIDs) > 0 {
			note = "ids: " + joinInts(exModelIDs)
		}
		plan.reports = append(plan.reports, domain.FilterReport{
			Name: "exclude_model", Value: strings.Join(rawModels, ","), Kind: "model", Source: domain.FilterClient, Applied: true, Note: note,
		})
	}
	if c.Near != "" {
		near, err := res.ResolveNear(c.Near)
		if err != nil {
			return err
		}
		radiusKM := c.effectiveRadius()
		plan.filters.Near = near
		plan.filters.RadiusKM = radiusKM
		nearVal := c.Near
		if radiusKM == 0 {
			nearVal = fmt.Sprintf("%s (sort only)", c.Near)
		}
		plan.reports = append(plan.reports, domain.FilterReport{
			Name: "near", Value: nearVal, Kind: "distance", Source: domain.FilterClient, Applied: true,
		})
	}

	// Echo filters to stderr, as required: validated and never silent.
	if len(plan.reports) > 0 && !c.Quiet {
		fmt.Fprintf(c.errOut(), "filters: %s\n", formatReports(plan.reports))
	}
	earlyStop, fullFetchReasons := c.paginationPlan(plan)
	if c.Explain {
		c.printExplain(c.errOut(), gateway, plan, earlyStop, fullFetchReasons)
	}

	canStreamJSONL := inferFormat(c.OutputFlags) == "jsonl" && !plan.needDetails && c.SortBy == nil && !c.Dedupe && c.Facets == "" && !c.Count && !c.IDsOnly && !c.PriceStats && len(plan.keywords) <= 1 && len(plan.categoryIDs) <= 1 && (!c.All || c.Limit == 0)
	if canStreamJSONL {
		return c.streamJSONL(ctx, gateway, res, plan, out)
	}

	ads, stats, err := c.fetchAll(ctx, gateway, res, plan, earlyStop)
	if err != nil {
		return err
	}
	if c.FastCount {
		fmt.Fprintln(c.errOut(), "note: --fast-count returns raw server total from page 1 (client filters like availability=available were skipped)")
		if c.Stats {
			printStatsTo(c.errOut(), stats)
		}
		return c.renderCount(out, stats.Total, stats, plan.reports, nil)
	}
	rawFetched := len(ads)
	if len(ads) == 0 {
		if c.collectedAds != nil {
			*c.collectedAds = nil
			return nil
		}
		stats.Fetched = 0
		if c.Count {
			if c.Stats {
				printStatsTo(c.errOut(), stats)
			}
			return c.renderCount(out, 0, stats, plan.reports, nil)
		}
		return c.render(out, nil, stats, nil, plan)
	}

	enrichPageAds(res, plan.q.CategoryID, ads)

	preRemoved := 0
	var details map[int]*domain.ListingDetail
	if plan.needDetails {
		// Apply cheap card-level filters (including --has-price and --strict-city
		// on titles) before hydrating details so disqualified ads never trigger HTTP calls.
		pre := domain.ApplyPreDetailFilters(ads, plan.filters)
		ads = pre.Ads
		preRemoved = pre.Removed
		if c.HydrateTop > 0 {
			c.applySort(ads)
			if len(ads) > c.HydrateTop {
				preRemoved += len(ads) - c.HydrateTop
				ads = ads[:c.HydrateTop]
			}
		}
		details = hydrateTo(ctx, gateway, ads, c.HTTPFlags.Verbose, c.errOut())
	}

	fres := domain.ApplyFilters(ads, details, plan.filters)
	ads = fres.Ads
	totalRemoved := preRemoved + fres.Removed
	stats.Fetched = rawFetched

	// When sorting by price_per_m2 without --details, selectively hydrate only
	// real-estate listings whose area wasn't present in the title so they don't
	// sink to the bottom with null area_m2 / price_per_m2.
	if !plan.needDetails && c.SortBy != nil && *c.SortBy == domain.SortByPricePerM2 {
		const maxAutoAreaHydrate = 100
		var missing []domain.Ad
		for _, ad := range ads {
			if ad.Price > 0 && domain.IsRealEstateCategory(ad.CategoryID) {
				if area, _ := domain.ExtractAreaM2(ad, nil); area == nil {
					missing = append(missing, ad)
				}
			}
		}
		if len(missing) > 0 && len(missing) <= maxAutoAreaHydrate {
			extra := hydrateTo(ctx, gateway, missing, c.HTTPFlags.Verbose, c.errOut())
			if len(extra) > 0 {
				fres2 := domain.ApplyFilters(ads, extra, plan.filters)
				ads = fres2.Ads
				totalRemoved += fres2.Removed
			}
		} else if len(missing) > maxAutoAreaHydrate && !c.Quiet {
			fmt.Fprintf(c.errOut(), "note: %d listings missing area in title; pass --details or narrow search to hydrate kvadrata for price_per_m2 sorting\n", len(missing))
		}
	}

	if rawFetched > 0 && totalRemoved > 0 && !c.Quiet {
		fmt.Fprintf(c.errOut(), "kept %d/%d ads (%d filtered out)\n", len(ads), rawFetched, totalRemoved)
	}

	c.applySort(ads)

	var dedupe domain.DedupeResult
	if c.Dedupe || c.DedupeCrossSeller {
		beforeDedupe := len(ads)
		dedupe = domain.DedupeWithOptions(ads, c.ShowDuplicates, domain.DedupeOptions{
			CrossSeller: c.DedupeCrossSeller,
		})
		ads = dedupe.Ads
		if dedupe.Groups > 0 {
			plan.reports = append(plan.reports, domain.FilterReport{
				Name: "dedupe", Value: fmt.Sprintf("%d groups", dedupe.Groups), Source: domain.FilterClient, Applied: true,
			})
		}
		if removed := beforeDedupe - len(ads); removed > 0 && !c.Quiet {
			fmt.Fprintf(c.errOut(), "deduped %d -> %d ads (%d duplicates removed)\n", beforeDedupe, len(ads), removed)
		}
	}

	var facetResults []domain.Facet
	if c.Facets != "" {
		var fields []string
		for _, f := range strings.Split(c.Facets, ",") {
			if f = strings.TrimSpace(f); f != "" {
				fields = append(fields, f)
			}
		}
		facetResults = domain.Facets(ads, fields)
	}

	// Count is computed after filtering/dedupe and before --limit, so
	// `--count` always reports the size of the filtered result set.
	count := len(ads)
	if c.PriceStats {
		stats.PriceStats = domain.ComputePriceStats(ads)
		if !c.Quiet && stats.PriceStats != nil {
			printPriceStatsSummary(c.errOut(), stats.PriceStats, c.Currency)
		}
	}
	if c.Count {
		if c.Stats {
			printStatsTo(c.errOut(), stats)
		}
		return c.renderCount(out, count, stats, plan.reports, facetResults)
	}
	stats.Matched = count
	if c.Limit > 0 {
		stats.Limit = c.Limit
		if len(ads) > c.Limit {
			ads = ads[:c.Limit]
			stats.Limited = true
			if !c.Quiet {
				fmt.Fprintln(c.errOut(), formatLimitTruncation(len(ads), count, c.Limit))
			}
		}
	}
	stats.Returned = len(ads)
	if c.collectedAds != nil {
		*c.collectedAds = ads
		return nil
	}
	if c.IDsOnly {
		if c.Stats {
			printStatsTo(c.errOut(), stats)
		}
		target, err := openOutput(c.OutputFlags, out)
		if err != nil {
			return err
		}
		defer target.close()
		for _, ad := range ads {
			fmt.Fprintln(target.w, ad.ID)
		}
		return nil
	}

	items := make([]domain.SearchItem, 0, len(ads))
	embedDetail := c.Details || c.Summary || fieldsNeedDetails(splitFields(c.Fields))
	for _, ad := range ads {
		var detail *domain.ListingDetail
		if embedDetail {
			detail = details[ad.ID]
		}
		items = append(items, domain.NewSearchItem(ad, detail))
	}
	if c.Summary && strings.TrimSpace(c.Fields) == "" {
		if c.Near != "" {
			c.Fields = "id,title,price,city,distance_km,delivery,description,url"
		} else {
			c.Fields = "id,title,price,city,delivery,description,url"
		}
	}
	if c.Stats {
		printStatsTo(c.errOut(), stats)
	}
	return c.render(out, items, stats, facetResults, plan)
}

// searchPlan is everything resolved before the first request.
type searchPlan struct {
	q                domain.SearchQuery
	keywords         []string
	categoryIDs      []*int
	filters          domain.ListingFilters
	reports          []domain.FilterReport
	needDetails      bool
	hasDetailFilters bool
}

func (c *SearchCmd) effectiveRadius() float64 {
	if c.Radius != nil {
		return *c.Radius
	}
	if c.SortBy != nil && strings.EqualFold(strings.TrimSpace(*c.SortBy), domain.SortByDistance) {
		return 0
	}
	return 50
}

func (c *SearchCmd) buildPlan(ctx context.Context, gateway port.OlxGateway, res *resolver) (searchPlan, error) {
	keywords := splitOrKeywords(c.Keyword, c.Or)
	firstKeyword := ""
	if len(keywords) > 0 {
		firstKeyword = keywords[0]
	}
	catIDs, err := res.ResolveCategories(c.Category)
	if err != nil {
		return searchPlan{}, err
	}
	var categoryID *int
	var categoryIDs []*int
	if len(catIDs) == 1 {
		id := catIDs[0]
		categoryID = &id
		categoryIDs = []*int{&id}
	} else if len(catIDs) > 1 {
		if len(c.Attr) > 0 || len(c.Model) > 0 {
			return searchPlan{}, fmt.Errorf("--attr and --model require a single -c category")
		}
		for _, id := range catIDs {
			v := id
			categoryIDs = append(categoryIDs, &v)
		}
	}
	plan := searchPlan{
		keywords:    keywords,
		categoryIDs: categoryIDs,
		q: domain.SearchQuery{
			Keyword:    firstKeyword,
			CategoryID: categoryID,
			PriceFrom:  c.PriceFrom,
			PriceTo:    c.PriceTo,
			PerPage:    c.PerPage,
			Page:       c.Page,
		},
	}
	if c.Page <= 0 {
		plan.q.Page = 1
	}
	if c.Limit < 0 {
		return plan, fmt.Errorf("--limit must be zero or positive")
	}
	if c.MaxPages < 0 {
		return plan, fmt.Errorf("--max-pages must be zero or positive")
	}
	if c.PerPage < 0 || c.PerPage > 100 {
		return plan, fmt.Errorf("--per-page must be zero (server default) or 1-100")
	}
	if c.MinDiscount < 0 || c.MinDiscount > 100 {
		return plan, fmt.Errorf("--min-discount must be between 0 and 100")
	}
	if c.BudgetEUR < 0 {
		return plan, fmt.Errorf("--budget-eur must be positive")
	}
	if c.Radius != nil && *c.Radius < 0 {
		return plan, fmt.Errorf("--radius must be zero or positive")
	}
	if c.State != nil {
		normalised := strings.ToLower(strings.TrimSpace(*c.State))
		if normalised != "new" && normalised != "used" {
			return plan, fmt.Errorf("--state must be new or used, got %q", *c.State)
		}
		c.State = &normalised
		plan.q.State = normalised
	}
	if c.ListingType != nil {
		normalised := strings.ToLower(strings.TrimSpace(*c.ListingType))
		switch normalised {
		case "sell", "buy", "rent":
		default:
			return plan, fmt.Errorf("--listing-type must be sell, buy or rent, got %q", *c.ListingType)
		}
		c.ListingType = &normalised
		plan.q.ListingType = normalised
	}
	if c.SortBy != nil {
		normalised := strings.ToLower(strings.TrimSpace(*c.SortBy))
		switch normalised {
		case "created":
			normalised = domain.SortByCreatedAt
		case "renewed":
			normalised = domain.SortByRenewedAt
		case "pm2", "price-per-m2":
			normalised = domain.SortByPricePerM2
		}
		c.SortBy = &normalised
	}
	if c.SortBy != nil {
		switch *c.SortBy {
		case domain.SortByPrice, domain.SortByCreatedAt, domain.SortByRenewedAt, domain.SortByYear, domain.SortByKM, domain.SortByDistance, domain.SortByDiscount, domain.SortByPricePerM2:
		default:
			return plan, fmt.Errorf("--sort-by must be price, created_at, renewed_at, year, km, distance, discount or price_per_m2, got %q", *c.SortBy)
		}
	}
	if c.SortOrder != nil {
		normalised := strings.ToLower(strings.TrimSpace(*c.SortOrder))
		if normalised != domain.SortOrderAsc && normalised != domain.SortOrderDesc {
			return plan, fmt.Errorf("--sort-order must be asc or desc, got %q", *c.SortOrder)
		}
		c.SortOrder = &normalised
	}
	if c.SellerType != "" {
		normalised := strings.ToLower(strings.TrimSpace(c.SellerType))
		if normalised != "shop" && normalised != "private" {
			return plan, fmt.Errorf("--seller-type must be shop or private, got %q", c.SellerType)
		}
		c.SellerType = normalised
	}
	if c.State != nil {
		plan.reports = append(plan.reports, domain.FilterReport{Name: "state", Value: *c.State, Kind: "enum", Source: domain.FilterServer, Applied: true})
	}
	if c.ListingType != nil {
		plan.reports = append(plan.reports, domain.FilterReport{Name: "listing_type", Value: *c.ListingType, Kind: "enum", Source: domain.FilterServer, Applied: true})
	}
	if len(keywords) == 1 {
		plan.reports = append(plan.reports, domain.FilterReport{Name: "q", Value: keywords[0], Kind: "text", Source: domain.FilterServer, Applied: true})
	} else if len(keywords) > 1 {
		plan.reports = append(plan.reports, domain.FilterReport{Name: "q", Value: strings.Join(keywords, " | "), Kind: "text-or", Source: domain.FilterServer, Applied: true})
	}
	if len(catIDs) == 1 {
		plan.reports = append(plan.reports, domain.FilterReport{Name: "category_id", Value: fmt.Sprint(catIDs[0]), Kind: "id", Source: domain.FilterServer, Applied: true})
	} else if len(catIDs) > 1 {
		plan.reports = append(plan.reports, domain.FilterReport{Name: "category_id", Value: joinInts(catIDs), Kind: "id", Source: domain.FilterServer, Applied: true})
	}
	if c.PriceFrom != nil {
		plan.reports = append(plan.reports, domain.FilterReport{Name: "price_from", Value: fmt.Sprint(*c.PriceFrom), Kind: "number", Source: domain.FilterServer, Applied: true})
	}
	if c.PriceTo != nil {
		plan.reports = append(plan.reports, domain.FilterReport{Name: "price_to", Value: fmt.Sprint(*c.PriceTo), Kind: "number", Source: domain.FilterServer, Applied: true})
	}
	if c.SortBy != nil {
		clientSort := *c.SortBy == domain.SortByDiscount || *c.SortBy == domain.SortByPricePerM2
		if !clientSort {
			plan.q.SortBy = *c.SortBy
		}
		order := ""
		if c.SortOrder != nil {
			order = *c.SortOrder
		} else {
			switch *c.SortBy {
			case domain.SortByCreatedAt, domain.SortByRenewedAt, domain.SortByDiscount:
				order = domain.SortOrderDesc
			default:
				order = domain.SortOrderAsc
			}
		}
		src := domain.FilterSort
		if clientSort {
			src = domain.FilterClient
		}
		plan.reports = append(plan.reports, domain.FilterReport{
			Name: "sort", Value: *c.SortBy + " " + order, Kind: "sort", Source: src, Applied: true,
		})
	}
	if c.SortOrder != nil && (c.SortBy == nil || (*c.SortBy != domain.SortByDiscount && *c.SortBy != domain.SortByPricePerM2)) {
		plan.q.SortOrder = *c.SortOrder
	}

	if c.IncludeSold && c.OnlySold {
		return plan, fmt.Errorf("--include-sold and --only-sold are mutually exclusive")
	}
	if c.Available && (c.IncludeSold || c.OnlySold) {
		return plan, fmt.Errorf("--available cannot be combined with --include-sold or --only-sold")
	}
	switch {
	case c.OnlySold:
		plan.filters.Availability = domain.AvailabilitySold
		plan.reports = append(plan.reports, domain.FilterReport{Name: "availability", Value: "sold/reserved", Kind: "bool", Source: domain.FilterClient, Applied: true})
	case c.IncludeSold:
		plan.filters.Availability = domain.AvailabilityAll
		plan.reports = append(plan.reports, domain.FilterReport{Name: "availability", Value: "all", Kind: "bool", Source: domain.FilterClient, Applied: true})
	default:
		plan.filters.Availability = domain.AvailabilityAvailable
		plan.reports = append(plan.reports, domain.FilterReport{Name: "availability", Value: "available", Kind: "bool", Source: domain.FilterClient, Applied: true})
	}

	// Facets are validated so an unknown field is not silently rendered as
	// an "unknown" bucket.
	if c.Facets != "" {
		allowed := map[string]bool{
			"brand": true, "fuel": true, "gorivo": true, "year": true, "godiste": true,
			"city": true, "grad": true, "seller": true, "user_type": true,
			"state": true, "stanje": true, "km": true, "kilometraza": true, "price": true,
		}
		for _, raw := range strings.Split(c.Facets, ",") {
			field := strings.ToLower(strings.TrimSpace(raw))
			if field != "" && !allowed[field] {
				return plan, fmt.Errorf("--facets: unknown field %q (use brand, fuel, year, city, seller, state, km or price)", raw)
			}
		}
	}

	// Budget sugar: convert EUR to KM at the fixed rate.
	if c.BudgetEUR > 0 {
		km := domain.RoundKM(domain.EURToKM(float64(c.BudgetEUR)))
		if c.PriceTo == nil || *c.PriceTo <= 0 || km < *c.PriceTo {
			v := km
			plan.q.PriceTo = &v
		}
		plan.reports = append(plan.reports, domain.FilterReport{
			Name: "budget_eur", Value: fmt.Sprintf("%d EUR = %d KM", c.BudgetEUR, km), Kind: "price", Source: domain.FilterServer, Applied: true,
		})
	}

	minPower, maxPower := domain.ResolvePowerBounds(c.MinPower, c.MaxPower, c.MinHP, c.MaxHP)
	plan.filters.Fuel = c.Fuel
	plan.filters.Transmission = c.Transmission
	plan.filters.MinYear, plan.filters.MaxYear = c.MinYear, c.MaxYear
	plan.filters.MinKM, plan.filters.MaxKM = c.MinKM, c.MaxKM
	plan.filters.MinPower, plan.filters.MaxPower = minPower, maxPower
	plan.filters.MinRAMGB, plan.filters.MaxRAMGB = c.MinRAMGB, c.MaxRAMGB
	plan.filters.MinSSDGB = c.MinSSDGB
	plan.filters.CPU = c.CPU
	plan.filters.MinCPUGen = c.MinCPUGen
	plan.filters.RAMType = c.RAMType
	plan.filters.SellerType = c.SellerType
	plan.filters.MinPhotos = c.MinPhotos
	plan.filters.HasDescription = c.HasDescription
	plan.filters.OnlyDiscounted = c.OnlyDiscounted
	plan.filters.MinDiscount = c.MinDiscount
	plan.filters.ExcludeNoise = c.ExcludeNoise
	plan.filters.ExcludeForeign = c.ExcludeForeign
	plan.filters.HasPrice = c.HasPrice
	plan.filters.StrictCity = c.StrictCity
	if c.OnlyDiscounted {
		plan.reports = append(plan.reports, domain.FilterReport{Name: "only_discounted", Value: "true", Kind: "bool", Source: domain.FilterClient, Applied: true})
	}
	if c.MinDiscount > 0 {
		plan.reports = append(plan.reports, domain.FilterReport{Name: "min_discount", Value: fmt.Sprintf("%.0f%%", c.MinDiscount), Kind: "number", Source: domain.FilterClient, Applied: true})
	}
	if c.ExcludeNoise {
		plan.reports = append(plan.reports, domain.FilterReport{Name: "exclude_noise", Value: "true", Kind: "bool", Source: domain.FilterClient, Applied: true})
	}
	if c.ExcludeForeign {
		plan.reports = append(plan.reports, domain.FilterReport{Name: "exclude_foreign", Value: "true", Kind: "bool", Source: domain.FilterClient, Applied: true})
	}
	if c.HasPrice {
		plan.reports = append(plan.reports, domain.FilterReport{Name: "has_price", Value: "true", Kind: "bool", Source: domain.FilterClient, Applied: true})
	}
	if c.StrictCity {
		plan.reports = append(plan.reports, domain.FilterReport{Name: "strict_city", Value: "true", Kind: "bool", Source: domain.FilterClient, Applied: true})
	}
	for _, s := range c.DescContains {
		if err := domain.ValidateTextPattern(s); err != nil {
			return plan, fmt.Errorf("--desc-contains: %w", err)
		}
	}
	for _, s := range c.DescExcludes {
		if err := domain.ValidateTextPattern(s); err != nil {
			return plan, fmt.Errorf("--desc-excludes: %w", err)
		}
	}
	for _, s := range c.TitleContains {
		if err := domain.ValidateTextPattern(s); err != nil {
			return plan, fmt.Errorf("--title-contains: %w", err)
		}
	}
	for _, s := range c.ExcludeTitle {
		if err := domain.ValidateTextPattern(s); err != nil {
			return plan, fmt.Errorf("--exclude-title: %w", err)
		}
	}
	plan.filters.DescContains = c.DescContains
	plan.filters.DescExcludes = c.DescExcludes
	plan.filters.TitleContains = c.TitleContains
	plan.filters.ExcludeTitle = c.ExcludeTitle
	plan.filters.Require = splitList(c.Require)
	plan.filters.Delivery = c.Delivery

	if c.HasDescription || len(c.DescContains) > 0 || len(c.DescExcludes) > 0 || len(plan.filters.Require) > 0 || c.UpdatedSince != "" || c.Delivery {
		plan.needDetails = true
		plan.hasDetailFilters = true
	}
	if c.Details || c.HydrateTop > 0 || c.Summary || fieldsNeedDetails(splitFields(c.Fields)) {
		plan.needDetails = true
	}
	if c.NewerThan != "" {
		age, err := domain.ParseAgeDuration(c.NewerThan)
		if err != nil {
			return plan, fmt.Errorf("--newer-than: %w", err)
		}
		t := time.Now().Add(-age)
		plan.filters.CreatedSince = &t
		plan.reports = append(plan.reports, domain.FilterReport{Name: "newer_than", Value: c.NewerThan, Kind: "date", Source: domain.FilterClient, Applied: true})
	}
	if c.UpdatedSince != "" {
		t, err := time.Parse("2006-01-02", c.UpdatedSince)
		if err != nil {
			return plan, fmt.Errorf("--updated-since: expected YYYY-MM-DD: %w", err)
		}
		plan.filters.UpdatedSince = &t
		plan.reports = append(plan.reports, domain.FilterReport{Name: "updated_since", Value: c.UpdatedSince, Kind: "date", Source: domain.FilterClient, Applied: true})
	}

	catFilters, err := service.ResolveCategoryFilters(ctx, gateway, categoryID, c.Attr, service.DerivedFilterInput{
		Fuel:         c.Fuel,
		Transmission: c.Transmission,
		MinYear:      c.MinYear,
		MaxYear:      c.MaxYear,
		MinKM:        c.MinKM,
		MaxKM:        c.MaxKM,
		MinPower:     minPower,
		MaxPower:     maxPower,
		MinRAMGB:     c.MinRAMGB,
		MaxRAMGB:     c.MaxRAMGB,
		MinSSDGB:     c.MinSSDGB,
		CPU:          c.CPU,
		MinCPUGen:    c.MinCPUGen,
		RAMType:      c.RAMType,
	}, func(warn string) {
		fmt.Fprintln(c.errOut(), warn)
	})
	if err != nil {
		return plan, err
	}
	plan.q.ServerAttributes = catFilters.ServerAttrs
	plan.filters.AttrChecks = append(plan.filters.AttrChecks, catFilters.ClientAttrChecks...)
	if catFilters.NeedDetails {
		plan.needDetails = true
		plan.hasDetailFilters = true
	}
	if len(plan.filters.AttrChecks) > 0 {
		plan.hasDetailFilters = true
	}
	plan.reports = append(plan.reports, catFilters.Reports...)

	clientOnly := func(name, value, kind, note string) {
		plan.reports = append(plan.reports, domain.FilterReport{
			Name: name, Value: value, Kind: kind, Source: domain.FilterClient, Applied: true, Note: note,
		})
	}

	// Client filter reports for things the API cannot do.
	if c.Near != "" {
		// added by Run once the point resolves
	}
	if c.SellerType != "" {
		clientOnly("seller_type", c.SellerType, "enum", "")
	}
	if c.MinPhotos > 0 {
		clientOnly("min_photos", fmt.Sprint(c.MinPhotos), "number", "")
	}
	if c.HasDescription {
		clientOnly("has_description", "true", "bool", "")
	}
	for _, s := range c.DescContains {
		clientOnly("desc_contains", s, "text", "")
	}
	for _, s := range c.DescExcludes {
		clientOnly("desc_excludes", s, "text", "")
	}
	for _, s := range c.TitleContains {
		clientOnly("title_contains", s, "text", "")
	}
	for _, s := range c.ExcludeTitle {
		clientOnly("exclude_title", s, "text", "")
	}
	if c.Delivery {
		clientOnly("delivery", "true", "bool", "")
	}
	for _, s := range plan.filters.Require {
		clientOnly("require", s, "equipment", "")
	}

	return plan, nil
}

func enrichPageAds(res *resolver, categoryID *int, ads []domain.Ad) {
	res.Enrich(ads)
	res.EnrichBrands(categoryID, ads)
	for i := range ads {
		if categoryID != nil && ads[i].CategoryID == 0 {
			ads[i].CategoryID = *categoryID
		}
		ads[i].Enrich()
	}
}

func (c *SearchCmd) paginationPlan(plan searchPlan) (earlyStop bool, fullFetchReasons []string) {
	if c.FastCount {
		return false, nil
	}
	if c.All {
		fullFetchReasons = append(fullFetchReasons, "--all")
	}
	if c.Count {
		fullFetchReasons = append(fullFetchReasons, "--count")
	}
	if c.PriceStats {
		fullFetchReasons = append(fullFetchReasons, "--price-stats")
	}
	if c.Facets != "" {
		fullFetchReasons = append(fullFetchReasons, "--facets")
	}
	if c.SortBy != nil {
		fullFetchReasons = append(fullFetchReasons, "--sort-by "+*c.SortBy)
	}
	if plan.hasDetailFilters {
		fullFetchReasons = append(fullFetchReasons, "detail-level filters")
	}
	if c.HydrateTop > 0 {
		fullFetchReasons = append(fullFetchReasons, "--hydrate-top")
	}
	if c.Limit > 0 && len(fullFetchReasons) == 0 {
		earlyStop = true
	}
	return earlyStop, fullFetchReasons
}

func (c *SearchCmd) fetchAll(ctx context.Context, gateway port.OlxGateway, res *resolver, plan searchPlan, earlyStop bool) ([]domain.Ad, domain.PageStats, error) {
	kws := plan.keywords
	if len(kws) == 0 {
		kws = []string{plan.q.Keyword}
	}
	cats := plan.categoryIDs
	if len(cats) == 0 {
		cats = []*int{plan.q.CategoryID}
	}
	if len(kws) <= 1 && len(cats) <= 1 {
		return c.fetch(ctx, gateway, res, plan, plan.q, "search", earlyStop)
	}
	seen := make(map[int]bool)
	var merged []domain.Ad
	curPage := plan.q.Page
	if curPage <= 0 {
		curPage = 1
	}
	stats := domain.PageStats{CurrentPage: curPage, Pages: 1, PerPage: plan.q.PerPage}
	allExhausted := true
	maxPages := 1
	maxCurPage := curPage
	maxPagesFetched := 0
	for _, cat := range cats {
		for _, kw := range kws {
			sub := plan.q
			sub.CategoryID = cat
			sub.Keyword = kw
			label := searchProgressLabel(cat, len(cats) > 1, kw, len(kws) > 1)
			ads, subStats, err := c.fetch(ctx, gateway, res, plan, sub, label, earlyStop)
			if err != nil {
				return nil, stats, err
			}
			stats.Total += subStats.Total
			if subStats.Pages > maxPages {
				maxPages = subStats.Pages
			}
			if subStats.CurrentPage > maxCurPage {
				maxCurPage = subStats.CurrentPage
			}
			if subStats.PagesFetched > maxPagesFetched {
				maxPagesFetched = subStats.PagesFetched
			}
			if subStats.Pages > subStats.CurrentPage {
				allExhausted = false
			}
			for _, ad := range ads {
				if seen[ad.ID] {
					continue
				}
				seen[ad.ID] = true
				merged = append(merged, ad)
			}
		}
	}
	stats.CurrentPage = maxCurPage
	stats.PagesFetched = maxPagesFetched
	if allExhausted {
		stats.Pages = maxCurPage
		stats.Total = len(merged)
	} else {
		stats.Pages = maxPages
		if len(merged) > stats.Total {
			stats.Total = len(merged)
		}
	}
	stats.Fetched = len(merged)
	return merged, stats, nil
}

func searchProgressLabel(cat *int, multiCat bool, kw string, multiKw bool) string {
	var parts []string
	if multiCat && cat != nil {
		parts = append(parts, fmt.Sprintf("cat=%d", *cat))
	}
	if multiKw && kw != "" {
		parts = append(parts, kw)
	}
	if len(parts) == 0 {
		return "search"
	}
	return fmt.Sprintf("search [%s]", strings.Join(parts, " "))
}

func (c *SearchCmd) fetch(ctx context.Context, gateway port.OlxGateway, res *resolver, plan searchPlan, q domain.SearchQuery, label string, earlyStop bool) ([]domain.Ad, domain.PageStats, error) {
	all := (c.All || c.MaxPages > 0 || c.Limit > 0 || c.Facets != "" || c.Count) && !c.FastCount
	tty := isStderrTermFn()
	page := q.Page
	if page <= 0 {
		page = 1
	}
	start := page
	var ads []domain.Ad
	var filteredKept []domain.Ad
	stats := domain.PageStats{CurrentPage: start, PerPage: q.PerPage}
	pages := 0
	lastPage := page
	for {
		q.Page = page
		sr, err := gateway.SearchAds(ctx, q)
		if err != nil {
			return nil, stats, err
		}
		ads = append(ads, sr.Ads...)
		pages++
		lastPage = max(sr.Meta.LastPage, page)
		if pages == 1 {
			stats.Total = sr.Meta.Total
			stats.Pages = sr.Meta.LastPage
			stats.PerPage = sr.Meta.PerPage
			if stats.PerPage == 0 {
				stats.PerPage = q.PerPage
			}
		}
		if all && !c.Quiet && tty {
			fmt.Fprintf(c.errOut(), "\r%s: page %d/%d (%d ads)%s", label, page, lastPage, len(ads), strings.Repeat(" ", 8))
		}
		if !all {
			break
		}
		if earlyStop && len(sr.Ads) > 0 {
			pageAds := append([]domain.Ad(nil), sr.Ads...)
			enrichPageAds(res, q.CategoryID, pageAds)
			fres := domain.ApplyPreDetailFilters(pageAds, plan.filters)
			filteredKept = append(filteredKept, fres.Ads...)
			validCount := len(filteredKept)
			if validCount >= c.Limit && (c.Dedupe || c.DedupeCrossSeller) && !c.ShowDuplicates {
				deduped := domain.DedupeWithOptions(append([]domain.Ad(nil), filteredKept...), false, domain.DedupeOptions{
					CrossSeller: c.DedupeCrossSeller,
				})
				validCount = len(deduped.Ads)
			}
			if validCount >= c.Limit {
				break
			}
		}
		if c.MaxPages > 0 && pages >= c.MaxPages {
			break
		}
		if sr.Meta.LastPage <= 0 || page >= sr.Meta.LastPage {
			break
		}
		if len(sr.Ads) == 0 {
			break
		}
		page++
	}
	if all && !c.Quiet {
		if tty {
			fmt.Fprintln(c.errOut())
		} else {
			fmt.Fprintf(c.errOut(), "%s: page %d/%d (%d ads)\n", label, page, lastPage, len(ads))
		}
	}
	stats.CurrentPage = page
	if pages > 1 {
		stats.PagesFetched = pages
	}
	stats.Fetched = len(ads)
	return ads, stats, nil
}

func (c *SearchCmd) streamJSONL(ctx context.Context, gateway port.OlxGateway, res *resolver, plan searchPlan, out io.Writer) error {
	target, err := openOutput(c.OutputFlags, out)
	if err != nil {
		return err
	}
	defer target.close()

	q := plan.q
	all := c.All || c.MaxPages > 0 || c.Limit > 0
	tty := isStderrTermFn()
	page := q.Page
	if page <= 0 {
		page = 1
	}
	stats := domain.PageStats{CurrentPage: page, PerPage: q.PerPage}
	pages := 0
	rawTotal := 0
	matchedTotal := 0
	keptTotal := 0
	removedTotal := 0
	lastPage := page

	for {
		q.Page = page
		sr, err := gateway.SearchAds(ctx, q)
		if err != nil {
			return err
		}
		pages++
		lastPage = max(sr.Meta.LastPage, page)
		if pages == 1 {
			stats.Total = sr.Meta.Total
			stats.Pages = sr.Meta.LastPage
			stats.PerPage = sr.Meta.PerPage
			if stats.PerPage == 0 {
				stats.PerPage = q.PerPage
			}
		}
		rawTotal += len(sr.Ads)
		if all && !c.Quiet && tty {
			fmt.Fprintf(c.errOut(), "\rsearch: page %d/%d (%d ads)%s", page, lastPage, rawTotal, strings.Repeat(" ", 8))
		}

		if len(sr.Ads) > 0 {
			enrichPageAds(res, plan.q.CategoryID, sr.Ads)
			fres := domain.ApplyFilters(sr.Ads, nil, plan.filters)
			removedTotal += fres.Removed
			matchedTotal += len(fres.Ads)
			for _, ad := range fres.Ads {
				if c.Limit > 0 && keptTotal >= c.Limit {
					break
				}
				item := domain.NewSearchItem(ad, nil)
				var row any = item
				if len(target.fields) > 0 {
					m, err := project(item, target.fields)
					if err != nil {
						return err
					}
					row = m
				}
				if err := target.writeJSON(row, false); err != nil {
					return err
				}
				keptTotal++
			}
		}

		if !all || (c.Limit > 0 && keptTotal >= c.Limit) || (c.MaxPages > 0 && pages >= c.MaxPages) || sr.Meta.LastPage <= 0 || page >= sr.Meta.LastPage || len(sr.Ads) == 0 {
			break
		}
		page++
	}
	if all && !c.Quiet {
		if tty {
			fmt.Fprintln(c.errOut())
		} else {
			fmt.Fprintf(c.errOut(), "search: page %d/%d (%d ads)\n", page, lastPage, rawTotal)
		}
	}
	stats.CurrentPage = page
	if pages > 1 {
		stats.PagesFetched = pages
	}
	stats.Fetched = rawTotal
	if rawTotal > 0 && removedTotal > 0 && !c.Quiet {
		fmt.Fprintf(c.errOut(), "kept %d/%d ads (%d filtered out)\n", matchedTotal, rawTotal, removedTotal)
	}
	stats.Matched = matchedTotal
	stats.Returned = keptTotal
	if c.Limit > 0 {
		stats.Limit = c.Limit
		if matchedTotal > keptTotal {
			stats.Limited = true
			if !c.Quiet {
				fmt.Fprintln(c.errOut(), formatLimitTruncation(keptTotal, matchedTotal, c.Limit))
			}
		}
	}
	if c.Stats {
		printStatsTo(c.errOut(), stats)
	}
	return nil
}

func (c *SearchCmd) render(out io.Writer, items []domain.SearchItem, stats domain.PageStats, facets []domain.Facet, plan searchPlan) error {
	target, err := openOutput(c.OutputFlags, out)
	if err != nil {
		return err
	}
	defer target.close()

	opts := renderOptions{
		Currency:     c.Currency,
		IncludeSold:  c.IncludeSold || c.OnlySold,
		ShowDiscount: c.ShowDiscounts,
		Wide:         c.Wide || c.NoTrunc,
		NoLink:       c.NoLink,
		URLOnly:      c.URLOnly,
	}

	switch {
	case target.human:
		printAds(target.w, items, stats, c.commandLine(), opts, target.fields, c.NoLink)
		if len(facets) > 0 {
			printFacets(target.w, facets)
		}
	case target.format == "csv" || target.format == "tsv":
		if err := writeSearchCSV(target, items, opts); err != nil {
			return err
		}
		if len(facets) > 0 {
			// Keep machine exports valid: facets go to stderr, not into CSV rows.
			printFacets(c.errOut(), facets)
		}
	default:
		if err := writeSearchDocument(target, items, stats, plan.reports, facets); err != nil {
			return err
		}
	}
	if len(items) > 0 && (c.Open || c.CopyLink) {
		link := items[0].URL
		if c.CopyLink {
			if err := copyText(link); err != nil {
				fmt.Fprintf(c.errOut(), "warning: could not copy link: %v\n", err)
			} else {
				fmt.Fprintf(c.errOut(), "copied %s\n", link)
			}
		}
		if c.Open {
			if err := openURL(link); err != nil {
				return fmt.Errorf("opening %s: %w", link, err)
			}
		}
	}
	return nil
}

func (c *SearchCmd) renderCount(out io.Writer, count int, stats domain.PageStats, reports []domain.FilterReport, facets []domain.Facet) error {
	target, err := openOutput(c.OutputFlags, out)
	if err != nil {
		return err
	}
	defer target.close()
	switch target.format {
	case "json", "jsonl":
		return writeJSONDoc(target.w, map[string]any{
			"schema_version": domain.SchemaVersion,
			"count":          count,
			"meta":           stats,
			"filters":        reports,
			"facets":         facets,
		}, target.format == "json")
	case "csv", "tsv":
		return fmt.Errorf("--count does not support %s; use --json or plain output", target.format)
	}
	fmt.Fprintln(target.w, count)
	return nil
}

func validateSort(c *SearchCmd) error {
	if c.SortBy != nil && *c.SortBy == domain.SortByDistance && c.Near == "" {
		return fmt.Errorf("--sort-by distance requires --near")
	}
	return nil
}

func (c *SearchCmd) printExplain(errOut io.Writer, gateway port.OlxGateway, plan searchPlan, earlyStop bool, fullFetchReasons []string) {
	if url, ok := port.ExplainSearch(gateway, plan.q); ok {
		fmt.Fprintf(errOut, "GET %s\n", url)
	}
	cache := "ttl " + c.HTTPFlags.CacheTTL
	switch {
	case c.HTTPFlags.NoCache:
		cache = "disabled (--no-cache)"
	case c.HTTPFlags.Offline:
		cache = "offline (cache only)"
	}
	concurrency := c.HTTPFlags.Concurrency
	if concurrency > maxConcurrency {
		concurrency = maxConcurrency
	}
	fmt.Fprintf(errOut, "rate: %g rps, concurrency %d, timeout %s, cache: %s\n",
		c.HTTPFlags.RPS, concurrency, c.HTTPFlags.Timeout, cache)
	for _, r := range plan.reports {
		note := ""
		if r.Note != "" {
			note = " — " + r.Note
		}
		fmt.Fprintf(errOut, "  %-16s %-24s %s%s\n", r.Name+"="+r.Value, "("+r.Kind+")", r.Source, note)
	}
	if len(plan.q.ServerAttributes) > 0 {
		fmt.Fprintln(errOut, "note: server-side --attr filters exclude listings where the seller left that attribute blank")
	}
	switch {
	case earlyStop:
		fmt.Fprintf(errOut, "pagination: early-stop after collecting %d post-filter items (--limit %d)\n", c.Limit, c.Limit)
	case c.Limit > 0 && len(fullFetchReasons) > 0:
		fmt.Fprintf(errOut, "pagination: full fetch before applying --limit %d (required by %s)\n", c.Limit, strings.Join(fullFetchReasons, ", "))
	case c.All || c.Facets != "" || (c.Count && !c.FastCount):
		if len(fullFetchReasons) > 0 {
			fmt.Fprintf(errOut, "pagination: full fetch (required by %s)\n", strings.Join(fullFetchReasons, ", "))
		}
	}
}

func printStats(stats domain.PageStats) {
	printStatsTo(os.Stderr, stats)
}

func printStatsTo(w io.Writer, stats domain.PageStats) {
	if stats.Limited || stats.Matched > 0 || stats.Returned > 0 {
		fmt.Fprintf(w, "stats: {\"total\":%d,\"pages\":%d,\"fetched\":%d,\"per_page\":%d,\"matched\":%d,\"returned\":%d,\"limited\":%t}\n",
			stats.Total, stats.Pages, stats.Fetched, stats.PerPage, stats.Matched, stats.Returned, stats.Limited)
		return
	}
	fmt.Fprintf(w, "stats: {\"total\":%d,\"pages\":%d,\"fetched\":%d,\"per_page\":%d}\n",
		stats.Total, stats.Pages, stats.Fetched, stats.PerPage)
}

func printFacets(w io.Writer, facets []domain.Facet) {
	fmt.Fprintln(w)
	for _, f := range facets {
		fmt.Fprintf(w, "%s:\n", f.Name)
		for _, v := range f.Values {
			fmt.Fprintf(w, "  %-24s %d\n", v.Value, v.Count)
		}
	}
}

func formatReports(reports []domain.FilterReport) string {
	var parts []string
	for _, r := range reports {
		if r.Source == domain.FilterSort {
			continue
		}
		parts = append(parts, fmt.Sprintf("%s=%s (%s, %s)", r.Name, r.Value, r.Kind, r.Source))
	}
	return strings.Join(parts, " ")
}

// hydrate fetches details for every ad. Failures are per-item: the run
// continues and the item simply has no detail section.
func hydrate(ctx context.Context, gateway port.OlxGateway, ads []domain.Ad, verbose bool) map[int]*domain.ListingDetail {
	return hydrateTo(ctx, gateway, ads, verbose, os.Stderr)
}

func hydrateTo(ctx context.Context, gateway port.OlxGateway, ads []domain.Ad, verbose bool, errOut io.Writer) map[int]*domain.ListingDetail {
	showProgress := len(ads) > 20
	tty := isStderrTermFn()
	out := service.HydrateDetails(
		ctx,
		gateway,
		ads,
		0,
		func(n, total int) {
			if showProgress && (n%20 == 0 || n == total) {
				if tty {
					fmt.Fprintf(errOut, "\rdetails: %d/%d", n, total)
				} else if n == total {
					fmt.Fprintf(errOut, "details: %d/%d\n", n, total)
				}
			}
		},
		func(id int, err error) {
			fmt.Fprintf(errOut, "\nwarning: listing %d: %v\n", id, err)
		},
	)
	if showProgress && tty {
		fmt.Fprintln(errOut)
	}
	_ = verbose
	return out
}

func (c *SearchCmd) applySort(ads []domain.Ad) {
	if c.SortBy == nil || len(ads) == 0 {
		return
	}
	order := ""
	if c.SortOrder != nil {
		order = *c.SortOrder
	} else {
		switch *c.SortBy {
		case domain.SortByCreatedAt, domain.SortByRenewedAt, domain.SortByDiscount:
			order = domain.SortOrderDesc
		default:
			order = domain.SortOrderAsc
		}
	}
	domain.SortAds(ads, *c.SortBy, order)
}

func joinInts(ids []int) string {
	parts := make([]string, len(ids))
	for i, id := range ids {
		parts[i] = fmt.Sprint(id)
	}
	return strings.Join(parts, ",")
}

func splitOrKeywords(keyword string, extra []string) []string {
	var raw []string
	if strings.TrimSpace(keyword) != "" {
		raw = append(raw, keyword)
	}
	raw = append(raw, extra...)

	var out []string
	seen := make(map[string]bool)
	add := func(s string) {
		s = strings.TrimSpace(s)
		if s == "" {
			return
		}
		key := strings.ToLower(s)
		if seen[key] {
			return
		}
		seen[key] = true
		out = append(out, s)
	}
	for _, item := range raw {
		for _, pipePart := range strings.Split(item, "|") {
			for _, orPart := range splitWordOR(pipePart) {
				add(orPart)
			}
		}
	}
	return out
}

// splitWordOR splits on uppercase " OR " surrounded by whitespace so normal
// lowercase words (e.g. "or") are never treated as boolean operators.
func splitWordOR(s string) []string {
	var parts []string
	for {
		idx := strings.Index(s, " OR ")
		if idx < 0 {
			parts = append(parts, s)
			break
		}
		parts = append(parts, s[:idx])
		s = s[idx+4:]
	}
	return parts
}

func splitList(values []string) []string {
	var out []string
	for _, v := range values {
		for _, p := range strings.FieldsFunc(v, func(r rune) bool { return r == ',' || r == ' ' || r == ';' }) {
			if p = strings.TrimSpace(p); p != "" {
				out = append(out, p)
			}
		}
	}
	return out
}

func brandIDsOr(ids []int, values []string) []int {
	if len(ids) > 0 {
		return ids
	}
	var out []int
	for _, v := range values {
		for _, p := range strings.Split(v, ",") {
			if p = strings.TrimSpace(p); p != "" {
				var id int
				if _, err := fmt.Sscanf(p, "%d", &id); err == nil {
					out = append(out, id)
				}
			}
		}
	}
	return out
}

// commandLine reconstructs the invocation for pagination hints.
func (c *SearchCmd) commandLine() string {
	var b strings.Builder
	b.WriteString("olx search")
	if c.Keyword != "" {
		b.WriteByte(' ')
		if strings.ContainsAny(c.Keyword, " \t") {
			fmt.Fprintf(&b, "%q", c.Keyword)
		} else {
			b.WriteString(c.Keyword)
		}
	}
	for _, v := range c.Or {
		fmt.Fprintf(&b, " --or %q", v)
	}
	for _, cat := range c.Category {
		if strings.ContainsAny(cat, " \t") {
			fmt.Fprintf(&b, " -c %q", cat)
		} else {
			fmt.Fprintf(&b, " -c %s", cat)
		}
	}
	if c.PriceFrom != nil {
		fmt.Fprintf(&b, " --price-from %d", *c.PriceFrom)
	}
	if c.PriceTo != nil {
		fmt.Fprintf(&b, " --price-to %d", *c.PriceTo)
	}
	if c.BudgetEUR > 0 {
		fmt.Fprintf(&b, " --budget-eur %d", c.BudgetEUR)
	}
	for _, v := range c.Canton {
		fmt.Fprintf(&b, " --canton %s", v)
	}
	if c.Cantons != "" {
		fmt.Fprintf(&b, " --cantons %s", c.Cantons)
	}
	for _, v := range c.City {
		fmt.Fprintf(&b, " --city %s", v)
	}
	if c.Near != "" {
		fmt.Fprintf(&b, " --near %q --radius %g", c.Near, c.effectiveRadius())
	}
	for _, v := range c.Brand {
		fmt.Fprintf(&b, " --brand %s", v)
	}
	for _, v := range c.Model {
		fmt.Fprintf(&b, " --model %s", v)
	}
	for _, v := range c.Attr {
		fmt.Fprintf(&b, " --attr %q", v)
	}
	if c.State != nil {
		fmt.Fprintf(&b, " --state %s", *c.State)
	}
	if c.ListingType != nil {
		fmt.Fprintf(&b, " --listing-type %s", *c.ListingType)
	}
	if c.MinYear != nil {
		fmt.Fprintf(&b, " --min-year %d", *c.MinYear)
	}
	if c.MaxYear != nil {
		fmt.Fprintf(&b, " --max-year %d", *c.MaxYear)
	}
	if c.MinKM != nil {
		fmt.Fprintf(&b, " --min-km %d", *c.MinKM)
	}
	if c.MaxKM != nil {
		fmt.Fprintf(&b, " --max-km %d", *c.MaxKM)
	}
	if c.MinPower != nil {
		fmt.Fprintf(&b, " --min-power %d", *c.MinPower)
	}
	if c.MaxPower != nil {
		fmt.Fprintf(&b, " --max-power %d", *c.MaxPower)
	}
	if c.MinHP != nil {
		fmt.Fprintf(&b, " --min-hp %d", *c.MinHP)
	}
	if c.MaxHP != nil {
		fmt.Fprintf(&b, " --max-hp %d", *c.MaxHP)
	}
	if c.Fuel != "" {
		fmt.Fprintf(&b, " --fuel %s", c.Fuel)
	}
	if c.MinRAMGB != nil {
		fmt.Fprintf(&b, " --min-ram %d", *c.MinRAMGB)
	}
	if c.MaxRAMGB != nil {
		fmt.Fprintf(&b, " --max-ram %d", *c.MaxRAMGB)
	}
	if c.MinSSDGB != nil {
		fmt.Fprintf(&b, " --min-ssd %d", *c.MinSSDGB)
	}
	if c.CPU != "" {
		fmt.Fprintf(&b, " --cpu %s", c.CPU)
	}
	if c.MinCPUGen != nil {
		fmt.Fprintf(&b, " --min-cpu-gen %d", *c.MinCPUGen)
	}
	if c.RAMType != "" {
		fmt.Fprintf(&b, " --ram-type %s", c.RAMType)
	}
	if c.Transmission != "" {
		fmt.Fprintf(&b, " --transmission %s", c.Transmission)
	}
	if c.SellerType != "" {
		fmt.Fprintf(&b, " --seller-type %s", c.SellerType)
	}
	if c.MinPhotos > 0 {
		fmt.Fprintf(&b, " --min-photos %d", c.MinPhotos)
	}
	if c.HasDescription {
		b.WriteString(" --has-description")
	}
	for _, v := range c.DescContains {
		fmt.Fprintf(&b, " --desc-contains %q", v)
	}
	for _, v := range c.DescExcludes {
		fmt.Fprintf(&b, " --desc-excludes %q", v)
	}
	for _, v := range c.TitleContains {
		fmt.Fprintf(&b, " --title-contains %q", v)
	}
	for _, v := range c.ExcludeTitle {
		fmt.Fprintf(&b, " --exclude-title %q", v)
	}
	for _, v := range c.ExcludeBrand {
		fmt.Fprintf(&b, " --exclude-brand %q", v)
	}
	for _, v := range c.ExcludeModel {
		fmt.Fprintf(&b, " --exclude-model %q", v)
	}
	for _, v := range c.Require {
		fmt.Fprintf(&b, " --require %s", v)
	}
	if c.NewerThan != "" {
		fmt.Fprintf(&b, " --newer-than %s", c.NewerThan)
	}
	if c.UpdatedSince != "" {
		fmt.Fprintf(&b, " --updated-since %s", c.UpdatedSince)
	}
	if c.SortBy != nil {
		sb := *c.SortBy
		switch sb {
		case domain.SortByCreatedAt:
			sb = "created"
		case domain.SortByRenewedAt:
			sb = "renewed"
		}
		fmt.Fprintf(&b, " --sort-by %s", sb)
	}
	if c.SortOrder != nil {
		fmt.Fprintf(&b, " --sort-order %s", *c.SortOrder)
	}
	if c.PerPage != 0 {
		fmt.Fprintf(&b, " --per-page %d", c.PerPage)
	}
	if c.Details {
		b.WriteString(" --details")
	}
	if c.OnlySold {
		b.WriteString(" --only-sold")
	} else if c.IncludeSold {
		b.WriteString(" --include-sold")
	}
	if !c.Dedupe {
		b.WriteString(" --no-dedupe")
	}
	if c.ShowDuplicates {
		b.WriteString(" --show-duplicates")
	}
	if c.Currency != "" && c.Currency != domain.CurrencyKM {
		fmt.Fprintf(&b, " --currency %s", c.Currency)
	}
	if c.ShowDiscounts {
		b.WriteString(" --show-discounts")
	}
	return b.String()
}
