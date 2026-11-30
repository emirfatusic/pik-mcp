// Package service provides reusable application-level workflows shared between
// the CLI and MCP inbound adapters.
package service

import (
	"context"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/mustafaGlobal/pik-mcp/internal/core/domain"
	"github.com/mustafaGlobal/pik-mcp/internal/core/port"
)

const defaultHydrateConcurrency = 8

// CityInfo bundles a City with its parent canton name for card enrichment.
type CityInfo struct {
	City       domain.City
	CantonName string
}

// LoadAllCities fetches the PIK location hierarchy and indexes cities by ID.
// It prefers the single-request AllCities (/cities) endpoint when supported,
// falling back to Locations + per-canton Cities. Gateway errors are treated
// as non-fatal so callers with limited mock gateways degrade gracefully.
func LoadAllCities(ctx context.Context, gateway port.PikGateway) map[int]CityInfo {
	_, out, _ := LoadCityHierarchy(ctx, gateway)
	return out
}

// LoadCityHierarchy returns the country -> canton -> city hierarchy and an
// ID-indexed map, preferring the single-call AllCities endpoint when supported
// and falling back to Locations + per-canton Cities.
func LoadCityHierarchy(ctx context.Context, gateway port.PikGateway) ([]domain.Country, map[int]CityInfo, error) {
	if dg, ok := gateway.(port.PikDiscoveryGateway); ok {
		if countries, err := dg.AllCities(ctx); err == nil && hierarchyHasCities(countries) {
			return countries, indexHierarchyCities(countries), nil
		}
	}
	countries, err := gateway.Locations(ctx)
	if err != nil {
		return nil, map[int]CityInfo{}, err
	}
	for i := range countries {
		for j := range countries[i].Cantons {
			ca := &countries[i].Cantons[j]
			cities, err := gateway.Cities(ctx, ca.ID)
			if err != nil {
				continue
			}
			for k := range cities {
				if cities[k].CantonID == 0 {
					cities[k].CantonID = ca.ID
				}
			}
			ca.Cities = cities
		}
	}
	return countries, indexHierarchyCities(countries), nil
}

func hierarchyHasCities(countries []domain.Country) bool {
	for _, co := range countries {
		for _, ca := range co.Cantons {
			if len(ca.Cities) > 0 {
				return true
			}
		}
	}
	return false
}

func indexHierarchyCities(countries []domain.Country) map[int]CityInfo {
	out := map[int]CityInfo{}
	for _, co := range countries {
		for _, ca := range co.Cantons {
			for _, city := range ca.Cities {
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
func LoadCategoryNames(ctx context.Context, gateway port.PikGateway) map[int]string {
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

// ResolveStrictCityNames splits known PIK city names into target names
// (matching targetCityIDs) and all other known city names for --strict-city.
func ResolveStrictCityNames(ctx context.Context, gateway port.PikGateway, targetCityIDs []int, citiesByID map[int]CityInfo) (targets, others []string) {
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
	gateway port.PikGateway,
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
				if ctx.Err() != nil {
					return
				}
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
	if len(out) > 0 {
		batch := make([]*domain.ListingDetail, 0, len(out))
		for _, d := range out {
			batch = append(batch, d)
		}
		NormalizeListingAttributeTypes(ctx, gateway, batch...)
	}
	return out
}

// NormalizeListingAttributeTypes enriches hydrated listing details with their
// category's attribute descriptors so boolean ("1"/"0") and numeric attributes
// normalize consistently. Category lookups are best-effort and deduplicated per
// category ID.
func NormalizeListingAttributeTypes(ctx context.Context, gateway port.PikGateway, details ...*domain.ListingDetail) {
	NormalizeListingAttributeTypesWithCache(ctx, gateway, make(map[int]domain.AttributeSet), details...)
}

// NormalizeListingAttributeTypesWithCache works like NormalizeListingAttributeTypes
// while reusing a caller-supplied category-attribute cache across streaming calls.
func NormalizeListingAttributeTypesWithCache(ctx context.Context, gateway port.PikGateway, cache map[int]domain.AttributeSet, details ...*domain.ListingDetail) {
	if gateway == nil || len(details) == 0 {
		return
	}
	if cache == nil {
		cache = make(map[int]domain.AttributeSet)
	}
	for _, d := range details {
		if d == nil || d.CategoryID <= 0 || len(d.Attributes) == 0 {
			continue
		}
		set, ok := cache[d.CategoryID]
		if !ok {
			if raw, err := gateway.CategoryAttributes(ctx, d.CategoryID); err == nil && len(raw) > 0 {
				set = domain.AttributeSetFor(d.CategoryID, raw)
			}
			cache[d.CategoryID] = set
		}
		d.ApplyAttributeSet(set)
	}
}

// DealsRequest configures below-market deal discovery across CLI and MCP.
type DealsRequest struct {
	Keyword           string
	CategoryIDs       []int
	BrandIDs          []int
	ModelIDs          []int
	PriceFrom         *int
	PriceTo           *int
	CantonIDs         []int
	CityIDs           []int
	State             string
	SellerType        string
	AttrSpecs         []string
	Fuel              string
	Transmission      string
	MinYear           *int
	MaxYear           *int
	MinKM             *int
	MaxKM             *int
	MinPower          *int
	MaxPower          *int
	MinRAMGB          *int
	MaxRAMGB          *int
	MinSSDGB          *int
	CPU               string
	MinCPUGen         *int
	RAMType           string
	MinPhotos         int
	HasDescription    bool
	DescContains      []string
	DescExcludes      []string
	TitleContains     []string
	Require           []string
	MinDiscount       float64
	MaxCandidates     int // 0 = inspect all fetched candidates
	MaxPages          int
	All               bool
	Limit             int
	Buckets           string
	PerBucket         int
	IncludeSold       bool
	HasPrice          bool
	StrictCity        bool
	ExcludeNoise      bool
	ExcludeForeign    bool
	ExcludeTitle      []string
	ExcludeBrandIDs   []int
	ExcludeBrands     []string
	ExcludeModelIDs   []int
	ExcludeModels     []string
	DedupeCrossSeller bool
	Details           bool
	VerifyDetails     bool
	ExactModel        bool
	PerUnit           string // "", "auto", "price", "m2", "kvadrata"
	CreatedSince        *time.Time
	RefreshedSince      *time.Time
	UpdatedSince        *time.Time
	Fresh               bool
	Concurrency         int
	TimeBudget          time.Duration // optional soft time limit (0 = unlimited); returns partial results when exceeded
	MaxBenchmarkQueries int           // optional cap on unique peer benchmark search queries (0 = unlimited)
	OnProgress          func(msg string)
}

// DealsOutcome bundles discovered deals with execution metadata (including
// whether the scan stopped early due to a time budget, query cap, or rate limit).
type DealsOutcome struct {
	Items            []domain.DealItem
	Partial          bool
	PartialReason    string
	Warnings         []string
	PagesFetched     int
	BenchmarkQueries int
}

// FindDeals searches candidates and benchmarks them either against peer prices
// (year-scoped for vehicles) or, for real-estate unit pricing, against KM/m²
// peers in the same category (and condition when >=3 peers match).
func FindDeals(ctx context.Context, gateway port.PikGateway, req DealsRequest) ([]domain.DealItem, error) {
	out, err := FindDealsWithMeta(ctx, gateway, req)
	if err != nil {
		return nil, err
	}
	return out.Items, nil
}

// FindDealsWithMeta runs FindDeals and also reports partial-execution metadata
// when a soft TimeBudget, MaxBenchmarkQueries cap, or mid-scan rate limit cuts
// the scan short.
func FindDealsWithMeta(ctx context.Context, gateway port.PikGateway, req DealsRequest) (DealsOutcome, error) {
	if req.MinDiscount < -99 || req.MinDiscount >= 100 {
		return DealsOutcome{}, fmt.Errorf("min_discount must be between -99 and 99")
	}
	if req.MaxCandidates < 0 {
		return DealsOutcome{}, fmt.Errorf("max_candidates must be zero or positive")
	}
	if req.Limit < 0 {
		return DealsOutcome{}, fmt.Errorf("limit must be zero or positive")
	}
	if req.PerBucket < 0 {
		return DealsOutcome{}, fmt.Errorf("per_bucket must be zero or positive")
	}
	perUnit := strings.ToLower(strings.TrimSpace(req.PerUnit))
	switch perUnit {
	case "", "auto", "price", "m2", "kvadrata":
	default:
		return DealsOutcome{}, fmt.Errorf("per_unit must be auto, price, or m2, got %q", req.PerUnit)
	}

	buckets, err := domain.ParseBudgetBuckets(req.Buckets, req.PriceFrom, req.PriceTo)
	if err != nil {
		return DealsOutcome{}, err
	}

	for _, pat := range req.ExcludeTitle {
		if err := domain.ValidateTextPattern(pat); err != nil {
			return DealsOutcome{}, fmt.Errorf("exclude_title: %w", err)
		}
	}
	for _, pat := range req.TitleContains {
		if err := domain.ValidateTextPattern(pat); err != nil {
			return DealsOutcome{}, fmt.Errorf("title_contains: %w", err)
		}
	}
	for _, pat := range req.DescContains {
		if err := domain.ValidateTextPattern(pat); err != nil {
			return DealsOutcome{}, fmt.Errorf("desc_contains: %w", err)
		}
	}
	for _, pat := range req.DescExcludes {
		if err := domain.ValidateTextPattern(pat); err != nil {
			return DealsOutcome{}, fmt.Errorf("desc_excludes: %w", err)
		}
	}

	var singleCat *int
	if len(req.CategoryIDs) == 1 {
		v := req.CategoryIDs[0]
		singleCat = &v
	} else if len(req.AttrSpecs) > 0 {
		return DealsOutcome{}, fmt.Errorf("--attr requires exactly one category")
	}

	budgetCtx := ctx
	var cancelBudget context.CancelFunc
	if req.TimeBudget > 0 {
		budgetCtx, cancelBudget = context.WithTimeout(ctx, req.TimeBudget)
		defer cancelBudget()
	}
	budgetExpired := func() bool {
		return req.TimeBudget > 0 && budgetCtx.Err() != nil && ctx.Err() == nil
	}

	var outcome DealsOutcome
	markPartial := func(reason, warning string) {
		outcome.Partial = true
		if outcome.PartialReason == "" {
			outcome.PartialReason = reason
		}
		if warning != "" {
			outcome.Warnings = append(outcome.Warnings, warning)
		}
	}

	catFilters, err := ResolveCategoryFilters(budgetCtx, gateway, singleCat, req.AttrSpecs, DerivedFilterInput{
		Fuel:         req.Fuel,
		Transmission: req.Transmission,
		MinYear:      req.MinYear,
		MaxYear:      req.MaxYear,
		MinKM:        req.MinKM,
		MaxKM:        req.MaxKM,
		MinPower:     req.MinPower,
		MaxPower:     req.MaxPower,
	}, nil)
	if err != nil {
		return DealsOutcome{}, err
	}
	serverAttrs := catFilters.ServerAttrs
	clientAttrChecks := catFilters.ClientAttrChecks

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
		switch {
		case req.All:
			maxPages = 50
		case useM2:
			maxPages = 3
		case isScopedDealsRequest(req, serverAttrs):
			maxPages = 5
		default:
			maxPages = 2
		}
	}

	citiesByID := LoadAllCities(budgetCtx, gateway)
	catNames := LoadCategoryNames(budgetCtx, gateway)
	var targetCities, otherCities []string
	if req.StrictCity && len(req.CityIDs) > 0 {
		targetCities, otherCities = ResolveStrictCityNames(budgetCtx, gateway, req.CityIDs, citiesByID)
	}

	availMode := domain.AvailabilityAvailable
	if req.IncludeSold {
		availMode = domain.AvailabilityAll
	}
	baseFilters := domain.ListingFilters{
		Availability:   availMode,
		Fuel:           req.Fuel,
		Transmission:   req.Transmission,
		MinYear:        req.MinYear,
		MaxYear:        req.MaxYear,
		MinKM:          req.MinKM,
		MaxKM:          req.MaxKM,
		MinPower:       req.MinPower,
		MaxPower:       req.MaxPower,
		MinRAMGB:       req.MinRAMGB,
		MaxRAMGB:       req.MaxRAMGB,
		MinSSDGB:       req.MinSSDGB,
		CPU:            req.CPU,
		MinCPUGen:      req.MinCPUGen,
		RAMType:        req.RAMType,
		SellerType:      req.SellerType,
		MinPhotos:       req.MinPhotos,
		MinPrice:        req.PriceFrom,
		MaxPrice:        req.PriceTo,
		HasPrice:        req.HasPrice,
		HasDescription:  req.HasDescription,
		ExcludeNoise:    req.ExcludeNoise,
		ExcludeForeign:  req.ExcludeForeign,
		ExcludeTitle:    req.ExcludeTitle,
		ExcludeBrandIDs: req.ExcludeBrandIDs,
		ExcludeBrands:   req.ExcludeBrands,
		ExcludeModelIDs: req.ExcludeModelIDs,
		ExcludeModels:   req.ExcludeModels,
		TitleContains:   req.TitleContains,
		DescContains:    req.DescContains,
		DescExcludes:    req.DescExcludes,
		Require:         req.Require,
		AttrChecks:      clientAttrChecks,
		StrictCity:      req.StrictCity,
		TargetCities:    targetCities,
		OtherCities:     otherCities,
		CreatedSince:    req.CreatedSince,
		RefreshedSince:  req.RefreshedSince,
		UpdatedSince:    req.UpdatedSince,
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

	brandMaps := map[int]map[int]string{}
	getBrandMap := func(catID int) map[int]string {
		if catID == 0 {
			return nil
		}
		if m, ok := brandMaps[catID]; ok {
			return m
		}
		m := loadBrandNames(ctx, gateway, catID)
		brandMaps[catID] = m
		return m
	}

	hydrateCtx, tracker := port.WithFetchTracker(budgetCtx)
	if req.Fresh {
		hydrateCtx = port.WithNoCache(hydrateCtx)
	}

	seen := map[int]bool{}
	var perCat [][]domain.Ad
	stopScanning := false
	for _, catPtr := range catPtrs {
		if stopScanning {
			break
		}
		var group []domain.Ad
		for page := 1; page <= maxPages; page++ {
			if budgetCtx.Err() != nil {
				markPartial("time_budget_exceeded", fmt.Sprintf("stopped scanning after %d page(s) because time budget (%s) was reached", outcome.PagesFetched, req.TimeBudget))
				stopScanning = true
				break
			}
			q := domain.SearchQuery{
				Keyword:          req.Keyword,
				CategoryID:       catPtr,
				BrandIDs:         req.BrandIDs,
				ModelIDs:         req.ModelIDs,
				PriceFrom:        req.PriceFrom,
				PriceTo:          req.PriceTo,
				CantonIDs:        req.CantonIDs,
				CityIDs:          req.CityIDs,
				State:            req.State,
				ServerAttributes: serverAttrs,
				PerPage:          domain.MaxPerPage,
				Page:             page,
			}
			sr, err := gateway.SearchAds(hydrateCtx, q)
			if err != nil {
				if budgetExpired() {
					markPartial("time_budget_exceeded", fmt.Sprintf("stopped scanning after %d page(s) because time budget (%s) was reached", outcome.PagesFetched, req.TimeBudget))
					stopScanning = true
					break
				}
				if errors.Is(err, port.ErrRateLimited) && outcome.PagesFetched > 0 {
					markPartial("rate_limited", fmt.Sprintf("stopped scanning after %d page(s) due to PIK rate limit: %v", outcome.PagesFetched, err))
					stopScanning = true
					break
				}
				return DealsOutcome{}, err
			}
			outcome.PagesFetched++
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
		for i := range group {
			if group[i].BrandName == "" && group[i].BrandID != 0 && group[i].CategoryID != 0 {
				if bm := getBrandMap(group[i].CategoryID); len(bm) > 0 {
					group[i].BrandName = bm[group[i].BrandID]
				}
			}
		}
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
		return outcome, nil
	}

	// Only hydrate upfront when unit pricing, exact-model lookup, or pre-benchmark detail filters require it.
	// StrictCity / Details / ExcludeForeign detail verification happens lazily on matched deals.
	needPreHydrate := useM2 || req.ExactModel || len(clientAttrChecks) > 0 || catFilters.NeedDetails ||
		req.HasDescription || len(req.DescContains) > 0 || len(req.DescExcludes) > 0 || len(req.Require) > 0 ||
		req.CreatedSince != nil || req.UpdatedSince != nil

	var details map[int]*domain.ListingDetail
	if needPreHydrate {
		if budgetCtx.Err() != nil {
			markPartial("time_budget_exceeded", "skipped candidate detail hydration because time budget was reached")
		} else {
			if req.OnProgress != nil {
				req.OnProgress(fmt.Sprintf("hydrating %d candidates for detailed filtering/unit pricing...", len(candidates)))
			}
			details = HydrateDetails(hydrateCtx, gateway, candidates, req.Concurrency, nil, nil)
			if budgetExpired() && len(details) < len(candidates) {
				markPartial("time_budget_exceeded", fmt.Sprintf("hydrated %d/%d candidates before time budget was reached", len(details), len(candidates)))
			}
			fres := domain.ApplyFilters(candidates, details, baseFilters)
			candidates = domain.DedupeWithOptions(fres.Ads, false, domain.DedupeOptions{
				CrossSeller: req.DedupeCrossSeller,
			}).Ads
		}
	}

	if useM2 {
		unitLimit := req.Limit
		if len(buckets) > 0 {
			unitLimit = 0
		}
		deals := domain.EvaluateUnitDeals(candidates, details, req.MinDiscount, unitLimit)
		if len(buckets) > 0 {
			deals = domain.SelectBucketDeals(deals, buckets, req.PerBucket)
		}
		stampDealsFetch(deals, tracker)
		if !req.Details {
			stripDealDetails(deals)
		}
		outcome.Items = deals
		return outcome, nil
	}

	if req.OnProgress != nil {
		req.OnProgress(fmt.Sprintf("benchmarking %d candidates against market prices...", len(candidates)))
	}

	attrSets := map[int]domain.AttributeSet{}
	if catFilters.HaveSet && singleCat != nil {
		attrSets[*singleCat] = catFilters.AttrSet
	}
	matched, benchMeta := benchmarkPriceCandidates(budgetCtx, gateway, candidates, details, req, availMode, attrSets)
	outcome.BenchmarkQueries = benchMeta.queries
	if benchMeta.hitBudget {
		markPartial("time_budget_exceeded", fmt.Sprintf("stopped market benchmarking after %d queries because time budget (%s) was reached", benchMeta.queries, req.TimeBudget))
	}
	if benchMeta.hitCap {
		markPartial("benchmark_query_cap_reached", fmt.Sprintf("stopped market benchmarking at cap of %d unique benchmark queries", req.MaxBenchmarkQueries))
	}
	if benchMeta.rateLimited {
		markPartial("rate_limited", "some benchmark queries were skipped due to PIK rate limiting")
	}

	// Lazy detail verification for winning deals only (avoids hydrating hundreds of non-deals).
	needPostVerify := details == nil && (req.StrictCity || req.Details || req.ExcludeForeign || req.VerifyDetails)
	if needPostVerify && len(matched) > 0 {
		if budgetCtx.Err() != nil {
			markPartial("time_budget_exceeded", "skipped detail verification of matched deals because time budget was reached")
			for i := range matched {
				f := false
				matched[i].deal.DetailsFetched = &f
				matched[i].deal.VerifiedActive = &f
				matched[i].deal.AvailabilitySource = "search_index"
				matched[i].deal.Warnings = append(matched[i].deal.Warnings, "details not verified (time budget reached)")
			}
		} else {
			matched = verifyMatchedDeals(hydrateCtx, tracker, gateway, matched, buckets, req, baseFilters)
		}
	}

	deals := make([]domain.DealItem, len(matched))
	for i, m := range matched {
		deals[i] = *m.deal
	}
	stampDealsFetch(deals, tracker)
	if len(buckets) > 0 {
		deals = domain.SelectBucketDeals(deals, buckets, req.PerBucket)
	} else if req.Limit > 0 && len(deals) > req.Limit {
		deals = deals[:req.Limit]
	}
	if !req.Details {
		stripDealDetails(deals)
	}
	outcome.Items = deals
	return outcome, nil
}

type dealBenchResult struct {
	ad   domain.Ad
	deal *domain.DealItem
}

type benchmarkMeta struct {
	queries     int
	hitCap      bool
	hitBudget   bool
	rateLimited bool
}

var errBenchmarkCapReached = errors.New("benchmark query cap reached")

func benchmarkPriceCandidates(
	ctx context.Context,
	gateway port.PikGateway,
	candidates []domain.Ad,
	details map[int]*domain.ListingDetail,
	req DealsRequest,
	availMode domain.AvailabilityMode,
	attrSets map[int]domain.AttributeSet,
) ([]dealBenchResult, benchmarkMeta) {
	if len(candidates) == 0 {
		return nil, benchmarkMeta{}
	}
	if attrSets == nil {
		attrSets = map[int]domain.AttributeSet{}
	}
	var attrMu sync.Mutex
	getAttrSet := func(catID int) (domain.AttributeSet, bool) {
		if catID == 0 {
			return domain.AttributeSet{}, false
		}
		attrMu.Lock()
		set, ok := attrSets[catID]
		attrMu.Unlock()
		if ok {
			return set, len(set.Descriptors) > 0
		}
		attrs, err := gateway.CategoryAttributes(ctx, catID)
		if err != nil {
			attrMu.Lock()
			attrSets[catID] = domain.AttributeSet{}
			attrMu.Unlock()
			return domain.AttributeSet{}, false
		}
		s := domain.AttributeSetFor(catID, attrs)
		attrMu.Lock()
		attrSets[catID] = s
		attrMu.Unlock()
		return s, len(s.Descriptors) > 0
	}

	type benchKey struct {
		catID    int
		brandID  int
		modelID  int
		query    string
		yearFrom int
		yearTo   int
		state    string
		kwFrom   int
		kwTo     int
	}
	type benchEntry struct {
		done chan struct{}
		ads  []domain.Ad
		err  error
	}
	var benchMu sync.Mutex
	benchCache := map[benchKey]*benchEntry{}
	var hitCap atomic.Bool
	var hitBudget atomic.Bool
	var hitRateLimit atomic.Bool
	var uniqueQueries atomic.Int64

	fetchBenchmarkPeers := func(key benchKey, q domain.SearchQuery) ([]domain.Ad, error) {
		benchMu.Lock()
		if e, ok := benchCache[key]; ok {
			benchMu.Unlock()
			<-e.done
			return e.ads, e.err
		}
		if ctx.Err() != nil {
			benchMu.Unlock()
			hitBudget.Store(true)
			return nil, ctx.Err()
		}
		if req.MaxBenchmarkQueries > 0 && len(benchCache) >= req.MaxBenchmarkQueries {
			benchMu.Unlock()
			hitCap.Store(true)
			return nil, errBenchmarkCapReached
		}
		e := &benchEntry{done: make(chan struct{})}
		benchCache[key] = e
		benchMu.Unlock()

		uniqueQueries.Add(1)
		sr, err := gateway.SearchAds(ctx, q)
		if err == nil {
			for j := range sr.Ads {
				if key.catID != 0 && sr.Ads[j].CategoryID == 0 {
					sr.Ads[j].CategoryID = key.catID
				}
				sr.Ads[j].Enrich()
			}
			e.ads = sr.Ads
		} else {
			if errors.Is(err, context.DeadlineExceeded) || ctx.Err() != nil {
				hitBudget.Store(true)
			}
			if errors.Is(err, port.ErrRateLimited) {
				hitRateLimit.Store(true)
			}
		}
		e.err = err
		close(e.done)
		return e.ads, e.err
	}

	results := make([]dealBenchResult, len(candidates))
	benchTotal := 0
	for _, ad := range candidates {
		if ad.Price > 0 {
			benchTotal++
		}
	}
	var completed atomic.Int64
	var matchedCount atomic.Int64
	var progressMu sync.Mutex
	lastProgress := time.Now()
	reportProgress := func() {
		if req.OnProgress == nil || benchTotal == 0 {
			return
		}
		done := int(completed.Add(1))
		progressMu.Lock()
		shouldReport := done == benchTotal || done%25 == 0 || time.Since(lastProgress) >= 3*time.Second
		if shouldReport {
			lastProgress = time.Now()
		}
		progressMu.Unlock()
		if shouldReport {
			req.OnProgress(fmt.Sprintf("benchmarking %d/%d candidates (%d deals)...", done, benchTotal, matchedCount.Load()))
		}
	}

	conc := req.Concurrency
	if conc <= 0 {
		conc = defaultHydrateConcurrency
	}
	sem := make(chan struct{}, conc)
	var wg sync.WaitGroup
	for i, ad := range candidates {
		if ad.Price <= 0 {
			continue
		}
		i, ad := i, ad
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer reportProgress()
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-ctx.Done():
				hitBudget.Store(true)
				return
			}
			if ctx.Err() != nil {
				hitBudget.Store(true)
				return
			}

			brandID, modelID, query, benchLabel, ok := buildDealBenchmarkSpec(ad, req)
			if !ok {
				return
			}
			var catPtr *int
			if ad.CategoryID != 0 {
				v := ad.CategoryID
				catPtr = &v
			}
			var benchBrandIDs, benchModelIDs []int
			if brandID != 0 {
				benchBrandIDs = []int{brandID}
			}
			if modelID != 0 {
				benchModelIDs = []int{modelID}
			}

			yFrom, yTo := 0, 0
			var benchServerAttrs []domain.AttributeFilter
			if ad.Year != nil && *ad.Year >= 1950 {
				yFrom = *ad.Year - 1
				yTo = *ad.Year + 1
				benchLabel = fmt.Sprintf("%s (%d-%d)", benchLabel, yFrom, yTo)
				if set, ok := getAttrSet(ad.CategoryID); ok {
					if d, found := set.Find("godiste"); found && d.Filterable {
						if f, err := domain.ResolveAttributeSpec(set, fmt.Sprintf("godiste:%d-%d", yFrom, yTo)); err == nil {
							benchServerAttrs = []domain.AttributeFilter{f}
						}
					}
				}
			}

			// Search cards carry no kW, so a car with known power (exact_model
			// hydration) is benchmarked against peers PIK filters to kW ±20%.
			kwFrom, kwTo := 0, 0
			if ad.CategoryID == carCategoryID && ad.PowerKW != nil && *ad.PowerKW > 0 {
				if set, ok := getAttrSet(ad.CategoryID); ok {
					lo, hi := dealsKWBand(*ad.PowerKW)
					if f, err := domain.ResolveAttributeSpec(set, fmt.Sprintf("kilovata-kw:%d-%d", lo, hi)); err == nil {
						benchServerAttrs = append(benchServerAttrs, f)
						kwFrom, kwTo = lo, hi
						benchLabel = fmt.Sprintf("%s, %d-%d kW", benchLabel, lo, hi)
					}
				}
			}

			benchState := req.State
			if benchState == "" {
				benchState = ad.State
			}
			peers, err := fetchBenchmarkPeers(
				benchKey{catID: ad.CategoryID, brandID: brandID, modelID: modelID, query: query, yearFrom: yFrom, yearTo: yTo, state: benchState, kwFrom: kwFrom, kwTo: kwTo},
				domain.SearchQuery{
					Keyword:          query,
					CategoryID:       catPtr,
					BrandIDs:         benchBrandIDs,
					ModelIDs:         benchModelIDs,
					State:            benchState,
					ServerAttributes: benchServerAttrs,
					PerPage:          domain.MaxPerPage,
					Page:             1,
				},
			)
			if err != nil {
				return
			}

			marketFiltered := domain.ApplyFilters(peers, nil, domain.ListingFilters{
				Availability:   availMode,
				HasPrice:       true,
				ExcludeNoise:   true,
				ExcludeForeign: true,
			}).Ads

			var comparable []domain.Ad
			for _, m := range marketFiltered {
				if m.Price <= 0 || m.Price < ad.Price*0.35 {
					continue
				}
				if ad.State != "" && m.State != "" && !strings.EqualFold(ad.State, m.State) {
					continue
				}
				if yFrom > 0 && m.Year != nil && (*m.Year < yFrom || *m.Year > yTo) {
					continue
				}
				if ad.CategoryID == 18 {
					if ad.Fuel != "" && m.Fuel != "" && !domain.MatchAnyFuel(m.Fuel, ad.Fuel) {
						continue
					}
					if ad.PowerKW != nil && *ad.PowerKW > 0 && m.PowerKW != nil && *m.PowerKW > 0 {
						diff := math.Abs(float64(*m.PowerKW-*ad.PowerKW)) / float64(*ad.PowerKW)
						if diff > 0.20 {
							continue
						}
					}
				}
				if domain.IsTechCategory(ad.CategoryID) && ad.Tech != nil && m.Tech != nil {
					if ad.Tech.CPUVendor != "" && m.Tech.CPUVendor != "" && ad.Tech.CPUVendor != m.Tech.CPUVendor {
						continue
					}
					if ad.Tech.CPUTier != "" && m.Tech.CPUTier != "" && ad.Tech.CPUTier != m.Tech.CPUTier {
						continue
					}
					if ad.Tech.CPUGen != nil && m.Tech.CPUGen != nil {
						diff := *ad.Tech.CPUGen - *m.Tech.CPUGen
						if diff < 0 {
							diff = -diff
						}
						if diff > 1 {
							continue
						}
					}
				}
				comparable = append(comparable, m)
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
			matchedCount.Add(1)
			results[i] = dealBenchResult{
				ad: ad,
				deal: &domain.DealItem{
					SearchItem:     item,
					MarketMedian:   ps.Median,
					MarketMin:      ps.Min,
					MarketMax:      ps.Max,
					MarketSamples:  ps.Count,
					VsMarketPct:    math.Round(pct*100) / 100,
					BenchmarkQuery: benchLabel,
				},
			}
		}()
	}
	wg.Wait()

	var matched []dealBenchResult
	for _, r := range results {
		if r.deal != nil {
			matched = append(matched, r)
		}
	}
	sort.SliceStable(matched, func(i, j int) bool {
		return matched[i].deal.VsMarketPct > matched[j].deal.VsMarketPct
	})
	return matched, benchmarkMeta{
		queries:     int(uniqueQueries.Load()),
		hitCap:      hitCap.Load(),
		hitBudget:   hitBudget.Load(),
		rateLimited: hitRateLimit.Load(),
	}
}

func stripDealDetails(deals []domain.DealItem) {
	for i := range deals {
		deals[i].Detail = nil
	}
}

func stampDealsFetch(deals []domain.DealItem, tracker *port.FetchTracker) {
	now := time.Now().UTC()
	for i := range deals {
		if deals[i].FetchedAt != nil {
			continue
		}
		fetchedAt := now
		fromCache := false
		if rec, ok := tracker.LatestForSubstring(fmt.Sprintf("/listings/%d", deals[i].ID)); ok && !rec.FetchedAt.IsZero() {
			fetchedAt = rec.FetchedAt
			fromCache = rec.FromCache
		}
		deals[i].StampFetch(fetchedAt, fromCache)
	}
}

func isGenericModelName(name string) bool {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "ostalo", "ostali", "ostali modeli", "other", "drugo":
		return true
	default:
		return false
	}
}

func buildDealBenchmarkSpec(ad domain.Ad, req DealsRequest) (brandID, modelID int, keyword, label string, ok bool) {
	brandID = ad.BrandID
	if brandID == 0 && len(req.BrandIDs) == 1 {
		brandID = req.BrandIDs[0]
	}
	modelID = ad.ModelID
	if modelID == 0 && len(req.ModelIDs) == 1 {
		modelID = req.ModelIDs[0]
	}
	if isGenericModelName(ad.ModelName) {
		modelID = 0
	}
	if brandID != 0 && modelID != 0 {
		switch {
		case ad.BrandName != "" && ad.ModelName != "":
			label = ad.BrandName + " " + ad.ModelName
		case ad.BrandName != "":
			label = fmt.Sprintf("%s model:%d", ad.BrandName, modelID)
		case ad.ModelName != "":
			label = fmt.Sprintf("brand:%d %s", brandID, ad.ModelName)
		default:
			label = fmt.Sprintf("brand:%d model:%d", brandID, modelID)
		}
		return brandID, modelID, "", label, true
	}
	if brandID != 0 {
		mq := domain.ExtractDealModelQuery(ad.Title, ad.BrandName)
		if mq == "" {
			return 0, 0, "", "", false
		}
		if ad.BrandName != "" {
			label = ad.BrandName + " " + mq
		} else {
			label = fmt.Sprintf("brand:%d %s", brandID, mq)
		}
		return brandID, 0, mq, label, true
	}
	q := domain.ExtractDealBenchmarkQuery(ad.Title, ad.BrandName)
	if q == "" {
		return 0, 0, "", "", false
	}
	return 0, 0, q, q, true
}

func verifyMatchedDeals(
	ctx context.Context,
	tracker *port.FetchTracker,
	gateway port.PikGateway,
	matched []dealBenchResult,
	buckets []domain.BudgetBucket,
	req DealsRequest,
	baseFilters domain.ListingFilters,
) []dealBenchResult {
	verifyBatch := func(batch []dealBenchResult) []*dealBenchResult {
		if len(batch) == 0 {
			return nil
		}
		toHydrate := make([]domain.Ad, len(batch))
		for i := range batch {
			toHydrate[i] = batch[i].ad
		}
		if req.OnProgress != nil {
			req.OnProgress(fmt.Sprintf("verifying details for %d top deal candidates...", len(toHydrate)))
		}
		postDetails := HydrateDetails(ctx, gateway, toHydrate, req.Concurrency, nil, nil)
		now := time.Now().UTC()
		out := make([]*dealBenchResult, len(batch))
		for i, r := range batch {
			d := postDetails[r.ad.ID]
			if isEmptyStubDetail(d) {
				cp := r
				dealCopy := *r.deal
				f := false
				dealCopy.DetailsFetched = &f
				dealCopy.VerifiedActive = &f
				dealCopy.AvailabilitySource = "search_index"
				dealCopy.Warnings = append(dealCopy.Warnings, "details could not be verified in this session")
				cp.deal = &dealCopy
				out[i] = &cp
				continue
			}
			fres := domain.ApplyFilters([]domain.Ad{r.ad}, map[int]*domain.ListingDetail{r.ad.ID: d}, baseFilters)
			if len(fres.Ads) == 0 {
				continue
			}
			r.ad = fres.Ads[0]
			r.deal.SearchItem = domain.NewSearchItem(r.ad, d)
			fetchedAt := now
			fromCache := false
			if rec, ok := tracker.LatestForSubstring(fmt.Sprintf("/listings/%d", r.ad.ID)); ok && !rec.FetchedAt.IsZero() {
				fetchedAt = rec.FetchedAt
				fromCache = rec.FromCache
			}
			r.deal.StampFetch(fetchedAt, fromCache)
			out[i] = &r
		}
		return out
	}

	if len(buckets) == 0 {
		if req.Limit <= 0 {
			var out []dealBenchResult
			for _, res := range verifyBatch(matched) {
				if res != nil {
					out = append(out, *res)
				}
			}
			return out
		}
		batchSize := req.Limit * 3
		if batchSize < 30 {
			batchSize = 30
		}
		verified := make([]dealBenchResult, 0, req.Limit)
		for offset := 0; offset < len(matched) && len(verified) < req.Limit; offset += batchSize {
			end := offset + batchSize
			if end > len(matched) {
				end = len(matched)
			}
			for _, res := range verifyBatch(matched[offset:end]) {
				if res != nil {
					verified = append(verified, *res)
				}
			}
		}
		return verified
	}

	// Bucketed mode: verify candidates per bucket so high-discount deals in one
	// price tier never starve other budget buckets.
	pb := req.PerBucket
	if pb <= 0 {
		pb = 3
	}
	perBucketBatch := pb * 3
	if perBucketBatch < 10 {
		perBucketBatch = 10
	}

	grouped := make([][]dealBenchResult, len(buckets))
	for _, r := range matched {
		p := r.deal.Price.Amount
		for bi, b := range buckets {
			if p >= float64(b.Min) && (b.Max == 0 || p <= float64(b.Max)) {
				grouped[bi] = append(grouped[bi], r)
				break
			}
		}
	}

	cursors := make([]int, len(buckets))
	bucketVerified := make([][]dealBenchResult, len(buckets))
	for {
		var roundBatch []dealBenchResult
		var roundBucketIdx []int
		for bi := range buckets {
			if len(bucketVerified[bi]) >= pb || cursors[bi] >= len(grouped[bi]) {
				continue
			}
			end := cursors[bi] + perBucketBatch
			if end > len(grouped[bi]) {
				end = len(grouped[bi])
			}
			for j := cursors[bi]; j < end; j++ {
				roundBatch = append(roundBatch, grouped[bi][j])
				roundBucketIdx = append(roundBucketIdx, bi)
			}
			cursors[bi] = end
		}
		if len(roundBatch) == 0 {
			break
		}

		for i, res := range verifyBatch(roundBatch) {
			if res != nil {
				bi := roundBucketIdx[i]
				bucketVerified[bi] = append(bucketVerified[bi], *res)
			}
		}
	}

	var out []dealBenchResult
	for _, bv := range bucketVerified {
		out = append(out, bv...)
	}
	return out
}

func isScopedDealsRequest(req DealsRequest, serverAttrs []domain.AttributeFilter) bool {
	return len(req.CityIDs) > 0 || len(req.CantonIDs) > 0 ||
		strings.TrimSpace(req.Keyword) != "" ||
		req.PriceFrom != nil || req.PriceTo != nil ||
		len(req.BrandIDs) > 0 || len(req.ModelIDs) > 0 ||
		len(serverAttrs) > 0 || req.Fuel != "" ||
		req.MinYear != nil || req.MaxYear != nil ||
		req.MinRAMGB != nil || req.MaxRAMGB != nil ||
		req.MinSSDGB != nil || req.CPU != "" ||
		req.MinCPUGen != nil || req.RAMType != ""
}

func isEmptyStubDetail(d *domain.ListingDetail) bool {
	return d == nil || (d.Status == "" && !d.Available && d.DescriptionText() == "" && len(d.Attributes) == 0)
}

func loadBrandNames(ctx context.Context, gateway port.PikGateway, categoryID int) map[int]string {
	brands, _, err := gateway.Brands(ctx, categoryID)
	if err != nil {
		return nil
	}
	out := make(map[int]string, len(brands))
	for _, b := range brands {
		out[b.ID] = b.Name
	}
	return out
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
// when includeSold is false, treating status="active" as available even when
// PIK emits available=false.
func KeepCandidateAfterHydrate(ad domain.Ad, detail *domain.ListingDetail, includeSold bool) bool {
	if includeSold || detail == nil {
		return true
	}
	catID := detail.CategoryID
	if catID == 0 {
		catID = ad.CategoryID
	}
	return domain.IsEffectivelyAvailable(catID, detail.Available, detail.Status)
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
	Fresh         bool
	Concurrency   int
}

// SimilarDocument is returned by FindSimilar / MCP find_similar.
type SimilarDocument struct {
	SchemaVersion   int                 `json:"schema_version"`
	FetchedAt       string              `json:"fetched_at,omitempty"`
	SessionVerified bool                `json:"session_verified"`
	Source          *domain.DetailDoc   `json:"source,omitempty"`
	Items           []domain.SearchItem `json:"items"`
	PriceStats      *domain.PriceStats  `json:"price_stats,omitempty"`
	Warnings        []string            `json:"warnings,omitempty"`
}

// FindSimilar locates comparable listings by reference listing ID/URL or free-text query.
func FindSimilar(ctx context.Context, gateway port.PikGateway, req SimilarRequest) (SimilarDocument, error) {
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

	liveCtx, tracker := port.WithFetchTracker(ctx)
	if req.Fresh {
		liveCtx = port.WithNoCache(liveCtx)
	}

	var src domain.ListingDetail
	if req.IDOrURL != "" {
		id, err := domain.ParseListingID(req.IDOrURL)
		if err != nil {
			return SimilarDocument{}, err
		}
		d, err := gateway.Listing(liveCtx, id)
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
	// Search cards carry no kW or gearbox, so for cars a first query asks PIK
	// for peers within kW ±20% and the same gearbox; those peers are known to
	// match even before their details are fetched.
	kwQueryFirst := false
	var kwSpec VehicleSpec
	if src.CategoryID == carCategoryID && len(queries) > 0 {
		spec := VehicleSpecFromDetail(src)
		if spec.PowerKW != nil {
			if attrs, aErr := gateway.CategoryAttributes(ctx, src.CategoryID); aErr == nil && len(attrs) > 0 {
				set := domain.AttributeSetFor(src.CategoryID, attrs)
				kwSpec = VehicleSpec{Year: spec.Year, PowerKW: spec.PowerKW, Transmission: spec.Transmission, Fuel: spec.Fuel}
				filters, labels := VehiclePeerAttrFilters(set, kwSpec, 3)
				if hasFilterCode(filters, "kilovata-kw") {
					q := queries[0]
					q.ServerAttributes = append(append([]domain.AttributeFilter(nil), q.ServerAttributes...), filters...)
					queries = append([]domain.SearchQuery{q}, queries...)
					kwQueryFirst = true
					if !containsLabel(labels, "transmisija:") {
						kwSpec.Transmission = ""
					}
				}
			}
		}
	}
	kwMatched := map[int]bool{}
	seen := map[int]bool{}
	if src.ID != 0 {
		seen[src.ID] = true
	}
	var candidates []domain.Ad
	for qi, q := range queries {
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
				if kwQueryFirst && qi == 0 {
					kwMatched[ad.ID] = true
					if ad.Transmission == "" && kwSpec.Transmission != "" {
						ad.Transmission = kwSpec.Transmission
					}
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
	if len(kwMatched) > 0 {
		var matched []domain.Ad
		for _, ad := range candidates {
			if kwMatched[ad.ID] {
				matched = append(matched, ad)
			}
		}
		if len(matched) >= minLadderPeers {
			candidates = matched
		}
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
		details = HydrateDetails(liveCtx, gateway, toHydrate, req.Concurrency, nil, nil)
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

	now := time.Now().UTC()
	finalAds := make([]domain.Ad, len(final))
	items := make([]domain.SearchItem, len(final))
	allVerified := len(final) > 0
	for i, f := range final {
		finalAds[i] = f.ad
		item := domain.NewSearchItem(f.ad, details[f.ad.ID])
		if item.DetailsFetched == nil || !*item.DetailsFetched {
			allVerified = false
		}
		fetchedAt := now
		fromCache := false
		if rec, ok := tracker.LatestForSubstring(fmt.Sprintf("/listings/%d", f.ad.ID)); ok && !rec.FetchedAt.IsZero() {
			fetchedAt = rec.FetchedAt
			fromCache = rec.FromCache
		}
		item.StampFetch(fetchedAt, fromCache)
		sc := math.Round(f.score*100) / 100
		item.SimilarityScore = &sc
		items[i] = item
	}

	doc := SimilarDocument{
		SchemaVersion:   domain.SchemaVersion,
		FetchedAt:       now.Format(time.RFC3339),
		SessionVerified: allVerified,
		Items:           items,
		PriceStats:      domain.ComputePriceStats(finalAds),
	}
	if src.ID != 0 {
		doc.Source = domain.NewDetailDoc(src)
		fetchedAt := now
		fromCache := false
		if rec, ok := tracker.LatestForSubstring(fmt.Sprintf("/listings/%d", src.ID)); ok && !rec.FetchedAt.IsZero() {
			fetchedAt = rec.FetchedAt
			fromCache = rec.FromCache
		}
		doc.Source.StampFetch(fetchedAt, fromCache)
	}
	return doc, nil
}

// dealsKWBand is the kW ±20% band of a deal benchmark, centred on kW rounded to
// 10 so nearby engines share one cached benchmark query.
func dealsKWBand(kw int) (int, int) {
	c := math.Round(float64(kw)/10) * 10
	return int(math.Round(c * 0.8)), int(math.Round(c * 1.2))
}
