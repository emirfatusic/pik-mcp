// Package service provides reusable application-level workflows shared between
// the CLI and MCP inbound adapters.
package service

import (
	"context"
	"fmt"
	"math"
	"sort"
	"strings"
	"sync"

	"github.com/mustafaGlobal/pik-mcp/internal/core/domain"
	"github.com/mustafaGlobal/pik-mcp/internal/core/port"
)

const defaultHydrateConcurrency = 8

// CityInfo bundles a City with its parent canton name for card enrichment.
type CityInfo struct {
	City       domain.City
	CantonName string
}

// LoadAllCities fetches the OLX location hierarchy and indexes cities by ID.
// Gateway errors are treated as non-fatal so callers with limited mock gateways
// degrade gracefully.
func LoadAllCities(ctx context.Context, gateway port.OlxGateway) map[int]CityInfo {
	out := map[int]CityInfo{}
	countries, err := gateway.Locations(ctx)
	if err != nil {
		return out
	}
	for _, co := range countries {
		for _, ca := range co.Cantons {
			cities, err := gateway.Cities(ctx, ca.ID)
			if err != nil {
				continue
			}
			for _, city := range cities {
				if city.CantonID == 0 {
					city.CantonID = ca.ID
				}
				out[city.ID] = CityInfo{City: city, CantonName: ca.Name}
			}
		}
	}
	return out
}

// EnrichAds populates derived card fields and fills missing city metadata.
func EnrichAds(ads []domain.Ad, citiesByID map[int]CityInfo) {
	for i := range ads {
		if ads[i].CityName == "" && ads[i].CityID != 0 {
			if info, ok := citiesByID[ads[i].CityID]; ok {
				ads[i].CityName = info.City.Name
				ads[i].CantonID = info.City.CantonID
				ads[i].CantonName = info.CantonName
			}
		}
		ads[i].Enrich()
	}
}

// LoadCategoryNames indexes category IDs -> names using gateway.Categories.
func LoadCategoryNames(ctx context.Context, gateway port.OlxGateway) map[int]string {
	out := map[int]string{}
	cats, err := gateway.Categories(ctx)
	if err != nil {
		return out
	}
	var walk func([]domain.Category)
	walk = func(list []domain.Category) {
		for _, c := range list {
			out[c.ID] = c.Name
			if len(c.SubCategories) > 0 {
				walk(c.SubCategories)
			}
		}
	}
	walk(cats)
	return out
}

func fillCategoryNames(ads []domain.Ad, names map[int]string) {
	if len(names) == 0 {
		return
	}
	for i := range ads {
		if ads[i].CategoryID != 0 && ads[i].CategoryName == "" {
			ads[i].CategoryName = names[ads[i].CategoryID]
		}
	}
}

// ResolveStrictCityNames splits known OLX city names into target names
// (matching targetCityIDs) and all other known city names for --strict-city.
func ResolveStrictCityNames(ctx context.Context, gateway port.OlxGateway, targetCityIDs []int, citiesByID map[int]CityInfo) (targets, others []string) {
	if len(targetCityIDs) == 0 {
		return nil, nil
	}
	if len(citiesByID) == 0 {
		citiesByID = LoadAllCities(ctx, gateway)
	}
	if len(citiesByID) == 0 {
		return nil, nil
	}
	want := make(map[int]bool, len(targetCityIDs))
	for _, id := range targetCityIDs {
		want[id] = true
	}
	for id, info := range citiesByID {
		if info.City.Name == "" {
			continue
		}
		if want[id] {
			targets = append(targets, info.City.Name)
		} else {
			others = append(others, info.City.Name)
		}
	}
	return targets, others
}

// HydrateDetails fetches listing details concurrently with bounded parallelism.
// Per-listing errors are reported via warn and skipped rather than aborting.
func HydrateDetails(
	ctx context.Context,
	gateway port.OlxGateway,
	ads []domain.Ad,
	concurrency int,
	progress func(done, total int),
	warn func(id int, err error),
) map[int]*domain.ListingDetail {
	out := make(map[int]*domain.ListingDetail, len(ads))
	if len(ads) == 0 {
		return out
	}
	if concurrency <= 0 {
		concurrency = defaultHydrateConcurrency
	}
	if concurrency > len(ads) {
		concurrency = len(ads)
	}

	var mu sync.Mutex
	var wg sync.WaitGroup
	jobs := make(chan domain.Ad, len(ads))
	for _, ad := range ads {
		jobs <- ad
	}
	close(jobs)

	doneCount := 0
	total := len(ads)
	for w := 0; w < concurrency; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for ad := range jobs {
				d, err := gateway.Listing(ctx, ad.ID)
				mu.Lock()
				if err != nil {
					if warn != nil {
						warn(ad.ID, err)
					}
				} else {
					out[ad.ID] = &d
				}
				doneCount++
				n := doneCount
				mu.Unlock()
				if progress != nil {
					progress(n, total)
				}
			}
		}()
	}
	wg.Wait()
	return out
}

// DealsRequest configures below-market deal discovery across CLI and MCP.
type DealsRequest struct {
	Keyword           string
	CategoryIDs       []int
	PriceFrom         *int
	PriceTo           *int
	CantonIDs         []int
	CityIDs           []int
	State             string
	SellerType        string
	AttrSpecs         []string
	MinDiscount       float64
	MaxCandidates     int
	MaxPages          int
	Limit             int
	IncludeSold       bool
	HasPrice          bool
	StrictCity        bool
	ExcludeNoise      bool
	ExcludeTitle      []string
	DedupeCrossSeller bool
	PerUnit           string // "", "auto", "price", "m2", "kvadrata"
	Concurrency       int
	OnProgress        func(msg string)
}

// FindDeals searches candidates and benchmarks them either against keyword peer
// prices or, for real-estate unit pricing, against KM/m² peers in the same
// category (and condition when >=3 peers match).
func FindDeals(ctx context.Context, gateway port.OlxGateway, req DealsRequest) ([]domain.DealItem, error) {
	if req.MinDiscount < 0 || req.MinDiscount >= 100 {
		return nil, fmt.Errorf("min_discount must be between 0 and 99")
	}
	if req.MaxCandidates <= 0 {
		req.MaxCandidates = 20
	}
	if req.Limit < 0 {
		return nil, fmt.Errorf("limit must be zero or positive")
	}
	perUnit := strings.ToLower(strings.TrimSpace(req.PerUnit))
	switch perUnit {
	case "", "auto", "price", "m2", "kvadrata":
	default:
		return nil, fmt.Errorf("per_unit must be auto, price, or m2, got %q", req.PerUnit)
	}

	var serverAttrs []domain.AttributeFilter
	var clientAttrChecks []domain.AttributeFilter
	if len(req.AttrSpecs) > 0 {
		if len(req.CategoryIDs) != 1 {
			return nil, fmt.Errorf("--attr requires exactly one category")
		}
		catAttrs, err := gateway.CategoryAttributes(ctx, req.CategoryIDs[0])
		if err != nil {
			return nil, fmt.Errorf("loading attributes of category %d: %w", req.CategoryIDs[0], err)
		}
		fs, err := domain.ResolveAttributeSpecs(domain.AttributeSetFor(req.CategoryIDs[0], catAttrs), req.AttrSpecs)
		if err != nil {
			return nil, err
		}
		for _, f := range fs {
			isFreeString := f.Descriptor.Type == "string" && len(f.Descriptor.Values) == 0
			if f.Descriptor.Filterable && !isFreeString {
				serverAttrs = append(serverAttrs, f)
			}
			if f.NeedsClientCheck() {
				clientAttrChecks = append(clientAttrChecks, f)
			}
		}
		serverAttrs = domain.MergeAttributeFilters(serverAttrs)
	}

	for _, pat := range req.ExcludeTitle {
		if err := domain.ValidateTextPattern(pat); err != nil {
			return nil, fmt.Errorf("exclude_title: %w", err)
		}
	}

	useM2 := perUnit == "m2" || perUnit == "kvadrata"
	if (perUnit == "" || perUnit == "auto") && len(req.CategoryIDs) > 0 {
		allRE := true
		for _, cid := range req.CategoryIDs {
			if !domain.IsRealEstateCategory(cid) {
				allRE = false
				break
			}
		}
		useM2 = allRE
	}

	maxPages := req.MaxPages
	if maxPages <= 0 {
		if useM2 {
			maxPages = 3
		} else {
			maxPages = 1
		}
	}

	citiesByID := LoadAllCities(ctx, gateway)
	catNames := LoadCategoryNames(ctx, gateway)
	var targetCities, otherCities []string
	if req.StrictCity && len(req.CityIDs) > 0 {
		targetCities, otherCities = ResolveStrictCityNames(ctx, gateway, req.CityIDs, citiesByID)
	}

	availMode := domain.AvailabilityAvailable
	if req.IncludeSold {
		availMode = domain.AvailabilityAll
	}
	baseFilters := domain.ListingFilters{
		Availability: availMode,
		HasPrice:     req.HasPrice,
		SellerType:   req.SellerType,
		ExcludeNoise: req.ExcludeNoise,
		ExcludeTitle: req.ExcludeTitle,
		AttrChecks:   clientAttrChecks,
		StrictCity:   req.StrictCity,
		TargetCities: targetCities,
		OtherCities:  otherCities,
	}

	var catPtrs []*int
	if len(req.CategoryIDs) == 0 {
		catPtrs = []*int{nil}
	} else {
		for _, id := range req.CategoryIDs {
			v := id
			catPtrs = append(catPtrs, &v)
		}
	}

	seen := map[int]bool{}
	var perCat [][]domain.Ad
	for _, catPtr := range catPtrs {
		var group []domain.Ad
		for page := 1; page <= maxPages; page++ {
			q := domain.SearchQuery{
				Keyword:          req.Keyword,
				CategoryID:       catPtr,
				PriceFrom:        req.PriceFrom,
				PriceTo:          req.PriceTo,
				CantonIDs:        req.CantonIDs,
				CityIDs:          req.CityIDs,
				State:            req.State,
				ServerAttributes: serverAttrs,
				PerPage:          domain.DefaultPerPage,
				Page:             page,
			}
			sr, err := gateway.SearchAds(ctx, q)
			if err != nil {
				return nil, err
			}
			for _, ad := range sr.Ads {
				if seen[ad.ID] {
					continue
				}
				seen[ad.ID] = true
				if catPtr != nil && ad.CategoryID == 0 {
					ad.CategoryID = *catPtr
				}
				group = append(group, ad)
			}
			if sr.Meta.LastPage <= 0 || page >= sr.Meta.LastPage || len(sr.Ads) == 0 {
				break
			}
		}
		EnrichAds(group, citiesByID)
		fillCategoryNames(group, catNames)
		// Apply cheap card-level filters before candidate selection / hydration.
		cardFilters := baseFilters
		cardFilters.AttrChecks = nil
		fres := domain.ApplyPreDetailFilters(group, cardFilters)
		deduped := domain.DedupeWithOptions(fres.Ads, false, domain.DedupeOptions{
			CrossSeller: req.DedupeCrossSeller,
		}).Ads
		if len(deduped) > 0 {
			perCat = append(perCat, deduped)
		}
	}

	candidates := interleaveCandidates(perCat, req.MaxCandidates)
	if len(candidates) == 0 {
		return nil, nil
	}

	needHydrate := useM2 || len(clientAttrChecks) > 0 || req.StrictCity
	var details map[int]*domain.ListingDetail
	if needHydrate {
		if req.OnProgress != nil {
			req.OnProgress(fmt.Sprintf("hydrating %d candidates for detailed filtering/unit pricing...", len(candidates)))
		}
		details = HydrateDetails(ctx, gateway, candidates, req.Concurrency, nil, nil)
		fres := domain.ApplyFilters(candidates, details, baseFilters)
		candidates = domain.DedupeWithOptions(fres.Ads, false, domain.DedupeOptions{
			CrossSeller: req.DedupeCrossSeller,
		}).Ads
	}

	if useM2 {
		return domain.EvaluateUnitDeals(candidates, details, req.MinDiscount, req.Limit), nil
	}

	if req.OnProgress != nil {
		req.OnProgress(fmt.Sprintf("benchmarking %d candidates against market prices...", len(candidates)))
	}

	type benchResult struct {
		deal *domain.DealItem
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
			for j := range sr.Ads {
				if catPtr != nil && sr.Ads[j].CategoryID == 0 {
					sr.Ads[j].CategoryID = *catPtr
				}
			}
			marketFiltered := domain.ApplyFilters(sr.Ads, nil, domain.ListingFilters{
				Availability: availMode,
				HasPrice:     true,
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
			if pct < req.MinDiscount {
				return
			}
			item := domain.NewSearchItem(ad, details[ad.ID])
			results[i] = benchResult{
				deal: &domain.DealItem{
					SearchItem:     item,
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

	var deals []domain.DealItem
	for _, r := range results {
		if r.deal != nil {
			deals = append(deals, *r.deal)
		}
	}
	sort.SliceStable(deals, func(i, j int) bool {
		return deals[i].VsMarketPct > deals[j].VsMarketPct
	})
	if req.Limit > 0 && len(deals) > req.Limit {
		deals = deals[:req.Limit]
	}
	return deals, nil
}

func interleaveCandidates(groups [][]domain.Ad, maxCandidates int) []domain.Ad {
	var out []domain.Ad
	for idx := 0; maxCandidates <= 0 || len(out) < maxCandidates; idx++ {
		added := false
		for _, group := range groups {
			if idx < len(group) {
				out = append(out, group[idx])
				added = true
				if maxCandidates > 0 && len(out) >= maxCandidates {
					break
				}
			}
		}
		if !added {
			break
		}
	}
	return out
}

// KeepCandidateAfterHydrate reports whether a hydrated candidate should remain
// when includeSold is false, respecting real-estate ads where available=false
// often accompanies status="active".
func KeepCandidateAfterHydrate(ad domain.Ad, detail *domain.ListingDetail, includeSold bool) bool {
	if includeSold || detail == nil {
		return true
	}
	if detail.Available {
		return true
	}
	catID := detail.CategoryID
	if catID == 0 {
		catID = ad.CategoryID
	}
	return domain.IsRealEstateCategory(catID) && !domain.IsInactiveStatus(detail.Status)
}

// SimilarRequest configures similarity search for MCP (and CLI reuse).
type SimilarRequest struct {
	IDOrURL       string
	Query         string
	CategoryID    int
	BrandID       int
	CantonIDs     []int
	CityIDs       []int
	PriceMargin   float64
	PriceFrom     *int
	PriceTo       *int
	SameBrand     bool
	SameState     bool
	ExcludeNoise  bool
	Dedupe        bool
	IncludeSold   bool
	MaxCandidates int
	MaxPages      int
	Limit         int
	Concurrency   int
}

// SimilarDocument is returned by FindSimilar / MCP find_similar.
type SimilarDocument struct {
	SchemaVersion int                 `json:"schema_version"`
	Source        *domain.DetailDoc   `json:"source,omitempty"`
	Items         []domain.SearchItem `json:"items"`
	PriceStats    *domain.PriceStats  `json:"price_stats,omitempty"`
}

// FindSimilar locates comparable listings by reference listing ID/URL or free-text query.
func FindSimilar(ctx context.Context, gateway port.OlxGateway, req SimilarRequest) (SimilarDocument, error) {
	if req.IDOrURL == "" && req.Query == "" {
		return SimilarDocument{}, fmt.Errorf("provide either id_or_url or query")
	}
	if req.PriceMargin <= 0 {
		req.PriceMargin = 0.25
	}
	if req.MaxPages <= 0 {
		req.MaxPages = 2
	}
	if req.MaxCandidates <= 0 {
		req.MaxCandidates = 20
	}
	if req.Limit < 0 {
		req.Limit = 0
	}

	var src domain.ListingDetail
	if req.IDOrURL != "" {
		id, err := domain.ParseListingID(req.IDOrURL)
		if err != nil {
			return SimilarDocument{}, err
		}
		d, err := gateway.Listing(ctx, id)
		if err != nil {
			return SimilarDocument{}, err
		}
		src = d
	} else {
		src = domain.ListingDetail{
			Title:      req.Query,
			CategoryID: req.CategoryID,
			Brand:      domain.Ref{ID: req.BrandID},
		}
		if req.PriceFrom != nil && req.PriceTo != nil {
			src.Price = float64(*req.PriceFrom+*req.PriceTo) / 2
		}
	}

	opts := domain.SimilarOptions{
		PriceMargin: req.PriceMargin,
		PriceFrom:   req.PriceFrom,
		PriceTo:     req.PriceTo,
		CantonIDs:   req.CantonIDs,
		CityIDs:     req.CityIDs,
		SameBrand:   req.SameBrand,
		SameState:   req.SameState,
		PerPage:     domain.MaxPerPage,
	}
	if req.BrandID != 0 {
		opts.BrandIDs = []int{req.BrandID}
	}
	queries := domain.BuildSimilarQueries(src, opts)
	seen := map[int]bool{}
	if src.ID != 0 {
		seen[src.ID] = true
	}
	var candidates []domain.Ad
	for _, q := range queries {
		for page := 1; page <= req.MaxPages; page++ {
			q.Page = page
			sr, err := gateway.SearchAds(ctx, q)
			if err != nil {
				return SimilarDocument{}, err
			}
			for _, ad := range sr.Ads {
				if seen[ad.ID] {
					continue
				}
				seen[ad.ID] = true
				if q.CategoryID != nil && ad.CategoryID == 0 {
					ad.CategoryID = *q.CategoryID
				}
				candidates = append(candidates, ad)
			}
			if sr.Meta.LastPage <= 0 || page >= sr.Meta.LastPage || len(sr.Ads) == 0 {
				break
			}
		}
	}

	citiesByID := LoadAllCities(ctx, gateway)
	EnrichAds(candidates, citiesByID)
	availMode := domain.AvailabilityAvailable
	if req.IncludeSold {
		availMode = domain.AvailabilityAll
	}
	candidates = domain.ApplyFilters(candidates, nil, domain.ListingFilters{
		Availability: availMode,
		ExcludeNoise: req.ExcludeNoise,
	}).Ads
	if req.Dedupe {
		candidates = domain.Dedupe(candidates, false).Ads
	}

	type scored struct {
		ad    domain.Ad
		score float64
	}
	pre := make([]scored, 0, len(candidates))
	for _, ad := range candidates {
		pre = append(pre, scored{ad: ad, score: domain.ScoreSimilarity(src, ad, nil)})
	}
	sort.SliceStable(pre, func(i, j int) bool {
		if pre[i].score != pre[j].score {
			return pre[i].score > pre[j].score
		}
		return math.Abs(pre[i].ad.Price-src.Price) < math.Abs(pre[j].ad.Price-src.Price)
	})

	var details map[int]*domain.ListingDetail
	if req.MaxCandidates > 0 && len(pre) > 0 {
		n := req.MaxCandidates
		if n > len(pre) {
			n = len(pre)
		}
		toHydrate := make([]domain.Ad, n)
		for i := 0; i < n; i++ {
			toHydrate[i] = pre[i].ad
		}
		details = HydrateDetails(ctx, gateway, toHydrate, req.Concurrency, nil, nil)
	}

	final := make([]scored, 0, len(pre))
	for _, p := range pre {
		d := details[p.ad.ID]
		if !KeepCandidateAfterHydrate(p.ad, d, req.IncludeSold) {
			continue
		}
		final = append(final, scored{ad: p.ad, score: domain.ScoreSimilarity(src, p.ad, d)})
	}
	sort.SliceStable(final, func(i, j int) bool {
		if final[i].score != final[j].score {
			return final[i].score > final[j].score
		}
		if src.Price > 0 {
			return math.Abs(final[i].ad.Price-src.Price) < math.Abs(final[j].ad.Price-src.Price)
		}
		return false
	})
	if req.Limit > 0 && len(final) > req.Limit {
		final = final[:req.Limit]
	}

	finalAds := make([]domain.Ad, len(final))
	items := make([]domain.SearchItem, len(final))
	for i, f := range final {
		finalAds[i] = f.ad
		item := domain.NewSearchItem(f.ad, details[f.ad.ID])
		sc := math.Round(f.score*100) / 100
		item.SimilarityScore = &sc
		items[i] = item
	}

	doc := SimilarDocument{
		SchemaVersion: domain.SchemaVersion,
		Items:         items,
		PriceStats:    domain.ComputePriceStats(finalAds),
	}
	if src.ID != 0 {
		doc.Source = domain.NewDetailDoc(src)
	}
	return doc, nil
}
