package cli

import (
	"context"
	"fmt"
	"io"
	"math"
	"os"
	"sort"

	"github.com/mustafaGlobal/pik-mcp/internal/core/domain"
	"github.com/mustafaGlobal/pik-mcp/internal/core/port"
)

// SimilarCmd finds and ranks listings most similar to a reference listing ID or URL.
type SimilarCmd struct {
	OutputFlags `embed:""`
	HTTPFlags   `embed:""`

	Ref           string   `arg:"" help:"Reference listing ID or OLX.ba article URL."`
	Limit         int      `name:"limit" default:"20" help:"Maximum number of similar listings to return."`
	PriceMargin   float64  `name:"price-margin" default:"0.5" help:"Price window ratio around the source listing (0.5 = ±50%; 0 disables)."`
	PriceFrom     *int     `name:"price-from" help:"Minimum price in KM (overrides --price-margin)."`
	PriceTo       *int     `name:"price-to" help:"Maximum price in KM (overrides --price-margin)."`
	BudgetEUR     int      `name:"budget-eur" help:"Maximum budget in EUR (applied as KM)."`
	Brand         []string `name:"brand" help:"Restrict to brand ID or name (repeatable/comma-separated)."`
	Canton        []string `name:"canton" help:"Canton ID, name, 'all' (repeatable/comma-separated)."`
	City          []string `name:"city" help:"City ID or name (repeatable/comma-separated)."`
	Near          string   `name:"near" help:"Centre for distance filtering: city name or lat,lon."`
	Radius        float64  `name:"radius" default:"50" help:"Radius in km with --near (default 50)."`
	SameBrand     bool     `name:"same-brand" help:"Only keep listings of the same brand."`
	SameState     bool     `name:"same-state" help:"Only keep listings in the same condition (new/used)."`
	MaxCandidates int      `name:"max-candidates" default:"40" help:"Maximum candidates to hydrate for attribute-level scoring (0 skips hydration)."`
	MaxPages      int      `name:"max-pages" default:"1" help:"Pages to fetch per candidate query."`
	Details       bool     `name:"details" help:"Embed full listing detail in machine output."`
	IncludeSold   bool     `name:"include-sold" help:"Include sold/reserved listings."`
	Dedupe        bool     `name:"dedupe" default:"true" negatable:"" help:"Group duplicate ads (use --no-dedupe to disable)."`
	Currency      string   `name:"currency" default:"KM" enum:"KM,EUR" help:"Display currency (fixed 1 EUR = 1.95583 KM)."`
	ShowDiscounts bool     `name:"show-discounts" help:"Add the old → new price and discount."`
	Stats         bool     `name:"stats" help:"Print machine-readable summary metadata on stderr."`
	NoLink        bool     `name:"no-link" help:"Omit the link column."`
	URLOnly       bool     `name:"url" help:"Print only links."`
	Open          bool     `name:"open" help:"Open the first result in the default browser."`
	CopyLink      bool     `name:"copy-link" help:"Copy the first result link to the clipboard."`
}

func (c *SimilarCmd) Run(ctx context.Context, gateway port.OlxGateway, out io.Writer) error {
	if c.Limit < 0 {
		return fmt.Errorf("--limit must be zero or positive")
	}
	if c.PriceMargin < 0 {
		return fmt.Errorf("--price-margin must be zero or positive")
	}
	if c.MaxCandidates < 0 {
		return fmt.Errorf("--max-candidates must be zero or positive")
	}
	if c.MaxPages <= 0 {
		c.MaxPages = 1
	}

	port.Configure(gateway, c.HTTPFlags.options())

	srcID, err := domain.ParseListingID(c.Ref)
	if err != nil {
		return err
	}
	src, err := gateway.Listing(ctx, srcID)
	if err != nil {
		return fmt.Errorf("loading reference listing %d: %w", srcID, err)
	}
	if !c.Quiet {
		fmt.Fprintf(os.Stderr, "similar to #%d: %s (%s)\n", src.ID, src.Title, domain.FormatMoney(src.Price, c.Currency))
	}

	var catPtr *int
	if src.CategoryID != 0 {
		cat := src.CategoryID
		catPtr = &cat
	}

	res := newResolver(ctx, gateway)
	cantons, err := res.ResolveCantons(c.Canton)
	if err != nil {
		return err
	}
	cities, err := res.ResolveCities(c.City)
	if err != nil {
		return err
	}
	brands, err := res.ResolveBrands(catPtr, c.Brand)
	if err != nil {
		return err
	}

	var near *domain.GeoPoint
	if c.Near != "" {
		near, err = res.ResolveNear(c.Near)
		if err != nil {
			return err
		}
	}

	priceTo := c.PriceTo
	if c.BudgetEUR > 0 {
		km := domain.RoundKM(domain.EURToKM(float64(c.BudgetEUR)))
		if priceTo == nil || *priceTo <= 0 || km < *priceTo {
			v := km
			priceTo = &v
		}
	}

	opts := domain.SimilarOptions{
		PriceMargin: c.PriceMargin,
		PriceFrom:   c.PriceFrom,
		PriceTo:     priceTo,
		BrandIDs:    brands,
		CantonIDs:   cantons,
		CityIDs:     cities,
		SameBrand:   c.SameBrand,
		SameState:   c.SameState,
		PerPage:     domain.MaxPerPage,
	}
	queries := domain.BuildSimilarQueries(src, opts)

	seen := map[int]bool{src.ID: true}
	var candidates []domain.Ad
	for _, q := range queries {
		for page := 1; page <= c.MaxPages; page++ {
			q.Page = page
			sr, err := gateway.SearchAds(ctx, q)
			if err != nil {
				return err
			}
			for _, ad := range sr.Ads {
				if seen[ad.ID] {
					continue
				}
				seen[ad.ID] = true
				candidates = append(candidates, ad)
			}
			if sr.Meta.LastPage <= 0 || page >= sr.Meta.LastPage || len(sr.Ads) == 0 {
				break
			}
		}
	}

	res.Enrich(candidates)
	res.EnrichBrands(catPtr, candidates)

	filters := domain.ListingFilters{
		Availability: domain.AvailabilityAvailable,
		Near:         near,
		RadiusKM:     c.Radius,
	}
	if c.IncludeSold {
		filters.Availability = domain.AvailabilityAll
	}
	candidates = domain.ApplyFilters(candidates, nil, filters).Ads
	if c.Dedupe {
		candidates = domain.Dedupe(candidates, false).Ads
	}

	// Pre-score from search cards, then hydrate the top pool for exact attribute comparison.
	type scoredAd struct {
		ad    domain.Ad
		score float64
	}
	pre := make([]scoredAd, 0, len(candidates))
	for _, ad := range candidates {
		pre = append(pre, scoredAd{ad: ad, score: domain.ScoreSimilarity(src, ad, nil)})
	}
	sort.SliceStable(pre, func(i, j int) bool {
		if pre[i].score != pre[j].score {
			return pre[i].score > pre[j].score
		}
		return math.Abs(pre[i].ad.Price-src.Price) < math.Abs(pre[j].ad.Price-src.Price)
	})

	var details map[int]*domain.ListingDetail
	if c.MaxCandidates > 0 && len(pre) > 0 {
		n := min(c.MaxCandidates, len(pre))
		toHydrate := make([]domain.Ad, n)
		for i := 0; i < n; i++ {
			toHydrate[i] = pre[i].ad
		}
		details = hydrate(ctx, gateway, toHydrate, c.HTTPFlags.Verbose)
	}

	final := make([]scoredAd, 0, len(pre))
	for _, p := range pre {
		d := details[p.ad.ID]
		// If hydrated, drop unavailable items unless --include-sold.
		if d != nil && !c.IncludeSold && !d.Available {
			continue
		}
		sc := domain.ScoreSimilarity(src, p.ad, d)
		final = append(final, scoredAd{ad: p.ad, score: sc})
	}
	sort.SliceStable(final, func(i, j int) bool {
		if final[i].score != final[j].score {
			return final[i].score > final[j].score
		}
		if src.Price > 0 {
			di := math.Abs(final[i].ad.Price - src.Price)
			dj := math.Abs(final[j].ad.Price - src.Price)
			if di != dj {
				return di < dj
			}
		}
		return final[i].ad.ID < final[j].ad.ID
	})

	if c.Limit > 0 && len(final) > c.Limit {
		final = final[:c.Limit]
	}

	embedDetail := c.Details || fieldsNeedDetails(splitFields(c.Fields))
	items := make([]domain.SearchItem, 0, len(final))
	for _, s := range final {
		var d *domain.ListingDetail
		if embedDetail {
			d = details[s.ad.ID]
		}
		item := domain.NewSearchItem(s.ad, d)
		sc := s.score
		item.SimilarityScore = &sc
		items = append(items, item)
	}

	stats := domain.PageStats{
		Total:       len(candidates),
		Pages:       1,
		CurrentPage: 1,
		Fetched:     len(candidates),
		PerPage:     len(items),
	}
	if c.Stats {
		printStats(stats)
	}

	target, err := openOutput(c.OutputFlags, out)
	if err != nil {
		return err
	}
	defer target.close()

	optsRender := renderOptions{
		Currency:     c.Currency,
		IncludeSold:  c.IncludeSold,
		ShowDiscount: c.ShowDiscounts,
		Wide:         c.Wide || c.NoTrunc,
		NoLink:       c.NoLink,
		URLOnly:      c.URLOnly,
	}
	switch {
	case target.human:
		fields := target.fields
		if len(fields) == 0 {
			fields = similarDefaultFields(src, optsRender.IncludeSold, optsRender.ShowDiscount, c.NoLink)
		}
		printAds(target.w, items, domain.PageStats{}, "", optsRender, fields, c.NoLink)
	case target.format == "csv" || target.format == "tsv":
		if err := writeSearchCSV(target, items, optsRender); err != nil {
			return err
		}
	default:
		reports := []domain.FilterReport{{
			Name:    "similar_to",
			Value:   fmt.Sprint(src.ID),
			Kind:    "id",
			Source:  domain.FilterClient,
			Applied: true,
		}}
		if err := writeSearchDocument(target, items, stats, reports, nil); err != nil {
			return err
		}
	}

	if len(items) > 0 && (c.Open || c.CopyLink) {
		link := items[0].URL
		if c.CopyLink {
			if err := copyText(link); err != nil {
				fmt.Fprintf(os.Stderr, "warning: could not copy link: %v\n", err)
			} else {
				fmt.Fprintf(os.Stderr, "copied %s\n", link)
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

func similarDefaultFields(src domain.ListingDetail, includeSold, showDiscount, noLink bool) []string {
	attrs := src.TriStateAttributes()
	var fields []string
	if _, hasFuel := attrs["gorivo"]; hasFuel || src.CategoryID == 18 {
		fields = []string{"id", "title", "similarity_score", "year", "km", "fuel", "price", "city", "available"}
	} else {
		fields = []string{"id", "title", "similarity_score", "brand", "state", "price", "city", "available"}
	}
	if includeSold {
		fields = append(fields, "status")
	}
	if showDiscount {
		fields = append(fields, "discount")
	}
	if !noLink {
		fields = append(fields, "url")
	}
	return fields
}
