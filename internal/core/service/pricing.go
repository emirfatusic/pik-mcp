package service

import (
	"context"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"

	"github.com/mustafaGlobal/pik-mcp/internal/core/domain"
	"github.com/mustafaGlobal/pik-mcp/internal/core/port"
)

// PriceSuggestRequest configures market-backed asking-price benchmarking for
// either an existing listing ID/URL or a synthetic listing specification.
type PriceSuggestRequest struct {
	IDOrURL       string
	Title         string
	CategoryID    int
	BrandID       int
	ModelID       int
	State         string
	CantonIDs     []int
	CityIDs       []int
	AttrSpecs     []string
	AreaM2        *float64
	AskingPrice   *float64
	MaxCandidates int
	MaxPages      int
	Concurrency   int
}

// SuggestListingPrice benchmarks an existing or synthetic listing against live
// comparable PIK ads to compute market percentiles, fast-sale & competitive
// asking prices, and a comparison against the seller's current/target price.
func SuggestListingPrice(ctx context.Context, gateway port.PikGateway, req PriceSuggestRequest) (domain.PriceSuggestion, error) {
	if strings.TrimSpace(req.IDOrURL) == "" && strings.TrimSpace(req.Title) == "" && req.CategoryID <= 0 {
		return domain.PriceSuggestion{}, fmt.Errorf("provide either listing id/url or title/category_id")
	}
	if req.AskingPrice != nil && *req.AskingPrice < 0 {
		return domain.PriceSuggestion{}, fmt.Errorf("asking price cannot be negative")
	}

	maxPages := req.MaxPages
	if maxPages <= 0 {
		maxPages = 2
	}
	maxCandidates := req.MaxCandidates
	if maxCandidates <= 0 {
		maxCandidates = 25
	}
	conc := req.Concurrency
	if conc <= 0 {
		conc = defaultHydrateConcurrency
	}

	src, err := buildPriceTarget(ctx, gateway, req)
	if err != nil {
		return domain.PriceSuggestion{}, err
	}

	var sellerPrice *float64
	if req.AskingPrice != nil && *req.AskingPrice > 0 {
		v := round2(*req.AskingPrice)
		sellerPrice = &v
	} else if src.Price > 0 {
		v := round2(src.Price)
		sellerPrice = &v
	}

	out := domain.PriceSuggestion{
		SchemaVersion:  domain.SchemaVersion,
		ListingID:      src.ID,
		Title:          src.Title,
		CategoryID:     src.CategoryID,
		BenchmarkUnit:  "KM",
		Confidence:     "insufficient",
		CurrentPriceKM: sellerPrice,
	}

	if domain.IsRealEstateCategory(src.CategoryID) {
		if reOut, ok, err := suggestRealEstatePrice(ctx, gateway, src, req, maxPages, maxCandidates, conc, sellerPrice); err != nil {
			return domain.PriceSuggestion{}, err
		} else if ok {
			return reOut, nil
		}
	}

	return suggestStandardPrice(ctx, gateway, src, req, maxPages, maxCandidates, sellerPrice, out)
}

func buildPriceTarget(ctx context.Context, gateway port.PikGateway, req PriceSuggestRequest) (domain.ListingDetail, error) {
	var src domain.ListingDetail
	if strings.TrimSpace(req.IDOrURL) != "" {
		id, err := domain.ParseListingID(req.IDOrURL)
		if err != nil {
			return domain.ListingDetail{}, err
		}
		d, err := gateway.Listing(ctx, id)
		if err != nil {
			return domain.ListingDetail{}, err
		}
		src = d
	}

	if t := strings.TrimSpace(req.Title); t != "" {
		src.Title = t
	}
	if req.CategoryID > 0 {
		src.CategoryID = req.CategoryID
	}
	if req.BrandID > 0 {
		src.Brand.ID = req.BrandID
	}
	if req.ModelID > 0 {
		src.ModelID = req.ModelID
	}
	if st := strings.TrimSpace(req.State); st != "" {
		src.State = strings.ToLower(st)
	}

	if len(domain.SplitAttributeSpecs(req.AttrSpecs)) > 0 {
		resolvedAttrs := resolveSyntheticAttributes(ctx, gateway, src.CategoryID, req.AttrSpecs)
		src.Attributes = mergeListingAttributes(src.Attributes, resolvedAttrs)
	}
	if req.AreaM2 != nil && *req.AreaM2 > 0 {
		src.Attributes = mergeListingAttributes(src.Attributes, []domain.Attribute{
			{Code: "kvadrata", Name: "Kvadratura", Type: "number", Value: *req.AreaM2},
		})
	}

	if src.CategoryID > 0 && src.Brand.ID > 0 && src.Brand.Name == "" {
		if bm := loadBrandNames(ctx, gateway, src.CategoryID); len(bm) > 0 {
			src.Brand.Name = bm[src.Brand.ID]
		}
	}
	if src.CategoryID > 0 && src.Brand.ID > 0 && src.ModelID > 0 && src.Model.Name == "" {
		if models, err := gateway.Models(ctx, src.CategoryID, src.Brand.ID); err == nil {
			for _, m := range models {
				if m.ID == src.ModelID {
					src.Model.Name = m.Name
					break
				}
			}
		}
	}
	return src, nil
}

func resolveSyntheticAttributes(ctx context.Context, gateway port.PikGateway, catID int, specs []string) []domain.Attribute {
	items := domain.SplitAttributeSpecs(specs)
	if len(items) == 0 {
		return nil
	}
	var set domain.AttributeSet
	hasSet := false
	if catID > 0 {
		if attrs, err := gateway.CategoryAttributes(ctx, catID); err == nil {
			set = domain.AttributeSetFor(catID, attrs)
			hasSet = true
		}
	}

	var out []domain.Attribute
	for _, spec := range items {
		idx := strings.IndexAny(spec, ":=")
		if idx <= 0 {
			continue
		}
		code := strings.TrimSpace(spec[:idx])
		rawVal := strings.TrimSpace(spec[idx+1:])
		if code == "" || rawVal == "" {
			continue
		}
		attr := domain.Attribute{
			Code:  code,
			Name:  code,
			Type:  "string",
			Value: parseLooseAttrValue(rawVal),
		}
		if hasSet {
			if desc, ok := set.Find(code); ok {
				attr.ID = desc.ID
				attr.Code = desc.Code
				attr.Name = desc.Name
				attr.Type = desc.Type
			}
		}
		out = append(out, attr)
	}
	return out
}

func parseLooseAttrValue(raw string) any {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "true", "da", "yes":
		return true
	case "false", "ne", "no":
		return false
	}
	if f, err := strconv.ParseFloat(strings.ReplaceAll(strings.TrimSpace(raw), ",", "."), 64); err == nil {
		return f
	}
	return raw
}

func mergeListingAttributes(existing, extra []domain.Attribute) []domain.Attribute {
	if len(extra) == 0 {
		return existing
	}
	out := append([]domain.Attribute{}, existing...)
	indexByCode := make(map[string]int, len(out))
	for i, a := range out {
		if a.Code != "" {
			indexByCode[domain.NormaliseText(a.Code)] = i
		}
	}
	for _, a := range extra {
		key := domain.NormaliseText(a.Code)
		if idx, ok := indexByCode[key]; ok {
			out[idx] = a
		} else {
			indexByCode[key] = len(out)
			out = append(out, a)
		}
	}
	return out
}

func suggestRealEstatePrice(
	ctx context.Context,
	gateway port.PikGateway,
	src domain.ListingDetail,
	req PriceSuggestRequest,
	maxPages, maxCandidates, conc int,
	sellerPrice *float64,
) (domain.PriceSuggestion, bool, error) {
	srcAd := adFromDetail(src)
	areaM2, _ := domain.ExtractAreaM2(srcAd, &src)
	cond := domain.ListingCondition(&src)

	cantons := append([]int(nil), req.CantonIDs...)
	cities := append([]int(nil), req.CityIDs...)
	usedAutoCity := false
	if len(cantons) == 0 && len(cities) == 0 && src.MainCity() != nil && src.MainCity().ID > 0 {
		cities = []int{src.MainCity().ID}
		usedAutoCity = true
	}

	collectUnitPeers := func(cIDs, cityIDs []int) ([]float64, []float64, string, error) {
		cat := src.CategoryID
		var peers []domain.Ad
		seen := map[int]bool{}
		if src.ID > 0 {
			seen[src.ID] = true
		}
		for page := 1; page <= maxPages; page++ {
			sr, err := gateway.SearchAds(ctx, domain.SearchQuery{
				CategoryID: &cat,
				CantonIDs:  cIDs,
				CityIDs:    cityIDs,
				PerPage:    domain.MaxPerPage,
				Page:       page,
			})
			if err != nil {
				return nil, nil, "", err
			}
			for _, ad := range sr.Ads {
				if seen[ad.ID] {
					continue
				}
				seen[ad.ID] = true
				if ad.CategoryID == 0 {
					ad.CategoryID = cat
				}
				peers = append(peers, ad)
			}
			if sr.Meta.LastPage <= 0 || page >= sr.Meta.LastPage || len(sr.Ads) == 0 {
				break
			}
		}
		EnrichAds(peers, LoadAllCities(ctx, gateway))
		peers = domain.ApplyFilters(peers, nil, domain.ListingFilters{
			Availability: domain.AvailabilityAvailable,
			HasPrice:     true,
			ExcludeNoise: true,
		}).Ads
		if len(peers) > maxCandidates {
			peers = peers[:maxCandidates]
		}
		if len(peers) == 0 {
			return nil, nil, "", nil
		}
		details := HydrateDetails(ctx, gateway, peers, conc, nil, nil)
		var allUnit, condUnit []float64
		for _, ad := range peers {
			if (ad.CategoryID == 23 || ad.CategoryID == 24) && ad.Price < 15000 {
				continue
			}
			if ad.CategoryID == 29 && ad.Price < 500 {
				continue
			}
			d := details[ad.ID]
			if !KeepCandidateAfterHydrate(ad, d, false) {
				continue
			}
			a, _ := domain.ExtractAreaM2(ad, d)
			if a == nil || *a <= 0 {
				continue
			}
			up := ad.Price / *a
			if up <= 0 {
				continue
			}
			allUnit = append(allUnit, up)
			if cond != "" && domain.NormaliseText(domain.ListingCondition(d)) == domain.NormaliseText(cond) {
				condUnit = append(condUnit, up)
			}
		}
		label := fmt.Sprintf("cat:%d (KM/m2)", cat)
		if len(cityIDs) > 0 {
			label = fmt.Sprintf("cat:%d city:%d (KM/m2)", cat, cityIDs[0])
		}
		return allUnit, condUnit, label, nil
	}

	allUnit, condUnit, label, err := collectUnitPeers(cantons, cities)
	if err != nil {
		return domain.PriceSuggestion{}, false, err
	}
	if usedAutoCity && len(allUnit) < 5 {
		broadAll, broadCond, broadLabel, broadErr := collectUnitPeers(nil, nil)
		if broadErr == nil && len(broadAll) > len(allUnit) {
			allUnit, condUnit, label = broadAll, broadCond, broadLabel
		}
	}

	chosen := allUnit
	if cond != "" && len(condUnit) >= 3 {
		chosen = condUnit
		label = fmt.Sprintf("%s %s", label, cond)
	}
	unitStats := domain.ComputeFloatStats(chosen)
	if unitStats == nil {
		return domain.PriceSuggestion{}, false, nil
	}

	out := domain.PriceSuggestion{
		SchemaVersion:  domain.SchemaVersion,
		ListingID:      src.ID,
		Title:          src.Title,
		CategoryID:     src.CategoryID,
		BenchmarkQuery: label,
		BenchmarkUnit:  "KM/m2",
		Confidence:     priceConfidence(unitStats.Count),
		SampleSize:     unitStats.Count,
		UnitStats:      unitStats,
		AreaM2:         areaM2,
		CurrentPriceKM: sellerPrice,
	}

	fastM2, compM2 := recommendPrices(unitStats)
	out.FastSalePerM2 = &fastM2
	out.CompetitivePerM2 = &compM2

	if areaM2 != nil && *areaM2 > 0 {
		a := *areaM2
		scaled := &domain.PriceStats{
			Count:  unitStats.Count,
			Min:    round2(unitStats.Min * a),
			P25:    round2(unitStats.P25 * a),
			Median: round2(unitStats.Median * a),
			Mean:   round2(unitStats.Mean * a),
			P75:    round2(unitStats.P75 * a),
			Max:    round2(unitStats.Max * a),
		}
		out.Stats = scaled
		fastKM, compKM := recommendPrices(scaled)
		out.FastSalePriceKM = &fastKM
		out.CompetitivePriceKM = &compKM
		if sellerPrice != nil && *sellerPrice > 0 {
			out.Comparison = compareSellerPrice(*sellerPrice, scaled, compKM, fastKM)
		}
	} else {
		out.Notes = append(out.Notes, "area_m2 unknown; set kvadrata or --area-m2 to scale KM/m2 into total KM recommendations")
	}

	if unitStats.Count < 5 {
		out.Notes = append(out.Notes, fmt.Sprintf("small sample (%d comparable listings); treat estimate as directional", unitStats.Count))
	}
	return out, true, nil
}

func suggestStandardPrice(
	ctx context.Context,
	gateway port.PikGateway,
	src domain.ListingDetail,
	req PriceSuggestRequest,
	maxPages, maxCandidates int,
	sellerPrice *float64,
	out domain.PriceSuggestion,
) (domain.PriceSuggestion, error) {
	srcAd := adFromDetail(src)
	srcAd.Enrich()

	// Cars: match peers with server-side spec filters, loosening step by step.
	var ladderSteps []domain.PeerStep
	if src.CategoryID == carCategoryID {
		spec := VehicleSpecFromDetail(src)
		res, steps, ok, err := runVehiclePeerLadder(ctx, gateway, src, spec, req, maxPages, maxCandidates)
		if err != nil {
			return domain.PriceSuggestion{}, err
		}
		if ok {
			out.BenchmarkQuery = strings.TrimSpace(src.Brand.Name + " " + src.Model.Name)
			return applyLadderResult(out, res, spec, steps, sellerPrice), nil
		}
		ladderSteps = steps
	}

	// Build queries from both Deals benchmark heuristics (brand+model+year) and
	// Similar query generator (with Price=0 to avoid self-anchoring bias).
	var queries []domain.SearchQuery
	seenQuery := map[string]bool{}
	addQuery := func(q domain.SearchQuery) {
		k := fmt.Sprintf("%s|%v|%v|%v|%v|%v|%v", q.Keyword, q.CategoryID, q.BrandIDs, q.ModelID, q.CantonIDs, q.CityIDs, len(q.ServerAttributes))
		if seenQuery[k] {
			return
		}
		seenQuery[k] = true
		queries = append(queries, q)
	}

	var benchLabel string
	brandID, modelID, kw, label, ok := buildDealBenchmarkSpec(srcAd, DealsRequest{
		BrandIDs: nonZeroSlice(src.Brand.ID),
		ModelIDs: nonZeroSlice(src.ModelID),
	})
	if ok {
		benchLabel = label
		q := domain.SearchQuery{
			Keyword:   kw,
			BrandIDs:  nonZeroSlice(brandID),
			ModelIDs:  nonZeroSlice(modelID),
			CantonIDs: append([]int(nil), req.CantonIDs...),
			CityIDs:   append([]int(nil), req.CityIDs...),
			State:     src.State,
			PerPage:   domain.MaxPerPage,
			Page:      1,
		}
		if src.CategoryID > 0 {
			c := src.CategoryID
			q.CategoryID = &c
		}
		if srcAd.Year != nil && *srcAd.Year >= 1950 && src.CategoryID > 0 {
			yFrom, yTo := *srcAd.Year-1, *srcAd.Year+1
			benchLabel = fmt.Sprintf("%s (%d-%d)", benchLabel, yFrom, yTo)
			if attrs, err := gateway.CategoryAttributes(ctx, src.CategoryID); err == nil {
				set := domain.AttributeSetFor(src.CategoryID, attrs)
				if d, found := set.Find("godiste"); found && d.Filterable {
					if f, err := domain.ResolveAttributeSpec(set, fmt.Sprintf("godiste:%d-%d", yFrom, yTo)); err == nil {
						q.ServerAttributes = []domain.AttributeFilter{f}
					}
				}
			}
		}
		addQuery(q)
	}

	benchSrc := src
	benchSrc.Price = 0
	for _, q := range domain.BuildSimilarQueries(benchSrc, domain.SimilarOptions{
		CantonIDs: req.CantonIDs,
		CityIDs:   req.CityIDs,
		SameState: src.State != "",
		PerPage:   domain.MaxPerPage,
	}) {
		addQuery(q)
	}
	if benchLabel == "" {
		if strings.TrimSpace(src.Title) != "" {
			benchLabel = src.Title
		} else if src.CategoryID > 0 {
			benchLabel = fmt.Sprintf("cat:%d", src.CategoryID)
		}
	}
	out.BenchmarkQuery = benchLabel
	if len(ladderSteps) > 0 {
		out.WideningSteps = append(ladderSteps, domain.PeerStep{Level: maxLadderLevel + 1, Filters: []string{"legacy: " + benchLabel}})
		out.Notes = append(out.Notes, "no spec-matched peer level reached the minimum sample; fell back to brand/model/year peers, which may mix engines, gearboxes and body types")
	}

	seenAd := map[int]bool{}
	if src.ID > 0 {
		seenAd[src.ID] = true
	}
	var candidates []domain.Ad
	for _, q := range queries {
		for page := 1; page <= maxPages; page++ {
			q.Page = page
			sr, err := gateway.SearchAds(ctx, q)
			if err != nil {
				return domain.PriceSuggestion{}, err
			}
			for _, ad := range sr.Ads {
				if seenAd[ad.ID] {
					continue
				}
				seenAd[ad.ID] = true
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

	EnrichAds(candidates, LoadAllCities(ctx, gateway))
	candidates = domain.ApplyFilters(candidates, nil, domain.ListingFilters{
		Availability:   domain.AvailabilityAvailable,
		HasPrice:       true,
		ExcludeNoise:   true,
		ExcludeForeign: true,
	}).Ads

	// Filter vehicle peers by year (+/-1), fuel, and power (+/-20%) when enough peers remain.
	comparable := filterComparablePeers(srcAd, candidates)
	truncated := len(comparable) > maxCandidates
	if truncated {
		type scored struct {
			ad    domain.Ad
			score float64
		}
		ranked := make([]scored, len(comparable))
		for i, ad := range comparable {
			ranked[i] = scored{ad: ad, score: domain.ScoreSimilarity(benchSrc, ad, nil)}
		}
		sort.SliceStable(ranked, func(i, j int) bool {
			return ranked[i].score > ranked[j].score
		})
		comparable = make([]domain.Ad, maxCandidates)
		for i := 0; i < maxCandidates; i++ {
			comparable[i] = ranked[i].ad
		}
	}

	comparable = dropPlaceholderOutliers(comparable)
	stats := domain.ComputePriceStats(comparable)
	if stats == nil || stats.Count == 0 {
		out.Notes = append(out.Notes, "no comparable active listings with explicit prices found")
		return out, nil
	}

	out.Stats = stats
	out.SampleSize = stats.Count
	// Cars that fell through the spec ladder are benchmarked against mixed
	// peers; rate them as the loosest level.
	matchLevel := 0
	if len(ladderSteps) > 0 {
		matchLevel = maxLadderLevel + 1
	}
	out.Confidence = priceConfidence(stats.Count)
	if src.CategoryID == carCategoryID {
		out.Confidence = peerConfidence(stats.Count, matchLevel, truncated)
	}

	fastKM, compKM := recommendPrices(stats)
	out.FastSalePriceKM = &fastKM
	out.CompetitivePriceKM = &compKM

	if sellerPrice != nil && *sellerPrice > 0 {
		out.Comparison = compareSellerPrice(*sellerPrice, stats, compKM, fastKM)
	}
	if src.CategoryID == carCategoryID {
		markLowConfidence(&out)
	}
	if stats.Count < 5 {
		out.Notes = append(out.Notes, fmt.Sprintf("small sample (%d comparable listings); treat estimate as directional", stats.Count))
	}
	return out, nil
}

func adFromDetail(d domain.ListingDetail) domain.Ad {
	ad := domain.Ad{
		ID:          d.ID,
		Title:       d.Title,
		CategoryID:  d.CategoryID,
		BrandID:     d.Brand.ID,
		BrandName:   d.Brand.Name,
		ModelID:     d.ModelID,
		ModelName:   d.Model.Name,
		Price:       d.Price,
		State:       d.State,
		Status:      d.Status,
		Available:   d.IsAvailable(),
		ListingType: d.ListingType,
		Images:      d.Images,
		UserType:    d.User.Type,
	}
	if c := d.MainCity(); c != nil {
		ad.CityID = c.ID
		ad.CityName = c.Name
		ad.CantonID = c.CantonID
	}
	attrs := d.TriStateAttributes()
	if y := floatFromAny(attrs["godiste"]); y != nil {
		yi := int(*y)
		ad.Year = &yi
	}
	km := floatFromAny(attrs["kilometra-a"])
	if km == nil {
		km = floatFromAny(attrs["kilometraza"])
	}
	if km != nil {
		kmi := int(*km)
		ad.KM = &kmi
	}
	if v, ok := attrs["transmisija"]; ok && v != nil {
		ad.Transmission = fmt.Sprint(v)
	}
	if v, ok := attrs["tip"]; ok && v != nil {
		ad.Body = fmt.Sprint(v)
	}
	if cc := floatFromAny(attrs["kubikaza"]); cc != nil {
		n := domain.NormalizeEngineCC(*cc)
		ad.EngineCC = &n
	}
	if f, ok := attrs["gorivo"]; ok {
		ad.Fuel = fmt.Sprint(f)
	}
	if kw := floatFromAny(attrs["kilovata-kw"]); kw != nil {
		kwi := int(*kw)
		ad.PowerKW = &kwi
	}
	if a := floatFromAny(attrs["kvadrata"]); a != nil {
		ad.AreaM2 = a
	}
	return ad
}

func floatFromAny(v any) *float64 {
	switch t := v.(type) {
	case float64:
		return &t
	case int:
		f := float64(t)
		return &f
	case int64:
		f := float64(t)
		return &f
	case string:
		if f, err := strconv.ParseFloat(strings.ReplaceAll(strings.TrimSpace(t), ",", "."), 64); err == nil {
			return &f
		}
	}
	return nil
}

func filterComparablePeers(src domain.Ad, candidates []domain.Ad) []domain.Ad {
	if len(candidates) == 0 {
		return nil
	}
	cur := candidates
	if src.Year != nil && *src.Year >= 1950 {
		yFrom, yTo := *src.Year-1, *src.Year+1
		var yearMatched []domain.Ad
		for _, m := range cur {
			if m.Year != nil && (*m.Year < yFrom || *m.Year > yTo) {
				continue
			}
			yearMatched = append(yearMatched, m)
		}
		if len(yearMatched) >= 3 {
			cur = yearMatched
		}
	}
	if src.CategoryID == 18 {
		if src.Fuel != "" {
			var fuelMatched []domain.Ad
			for _, m := range cur {
				if m.Fuel != "" && !domain.MatchAnyFuel(m.Fuel, src.Fuel) {
					continue
				}
				fuelMatched = append(fuelMatched, m)
			}
			if len(fuelMatched) >= 3 {
				cur = fuelMatched
			}
		}
		if src.PowerKW != nil && *src.PowerKW > 0 {
			var kwMatched []domain.Ad
			for _, m := range cur {
				if m.PowerKW != nil && *m.PowerKW > 0 {
					diff := math.Abs(float64(*m.PowerKW-*src.PowerKW)) / float64(*src.PowerKW)
					if diff > 0.20 {
						continue
					}
				}
				kwMatched = append(kwMatched, m)
			}
			if len(kwMatched) >= 3 {
				cur = kwMatched
			}
		}
	}
	return cur
}

func dropPlaceholderOutliers(ads []domain.Ad) []domain.Ad {
	if len(ads) < 4 {
		return ads
	}
	raw := domain.ComputePriceStats(ads)
	if raw == nil || raw.Median < 500 {
		return ads
	}
	floor := math.Max(50, raw.Median*0.15)
	var clean []domain.Ad
	for _, ad := range ads {
		if ad.Price >= floor {
			clean = append(clean, ad)
		}
	}
	if len(clean) >= 3 {
		return clean
	}
	return ads
}

func recommendPrices(stats *domain.PriceStats) (fastSale, competitive float64) {
	if stats == nil || stats.Median <= 0 {
		return 0, 0
	}
	competitive = round2(stats.Median * 0.97)
	if stats.P25 > 0 && stats.P25 < stats.Median {
		fastSale = round2(stats.P25)
	} else {
		fastSale = round2(stats.Median * 0.90)
	}
	if competitive < fastSale {
		competitive = round2(stats.Median)
	}
	if fastSale > competitive {
		fastSale = competitive
	}
	return fastSale, competitive
}

func compareSellerPrice(price float64, stats *domain.PriceStats, competitive, fastSale float64) *domain.PriceComparison {
	deltaMedian := round2(price - stats.Median)
	pct := round2((price - stats.Median) / stats.Median * 100)
	deltaComp := round2(price - competitive)

	pos := "competitive"
	switch {
	case price < fastSale:
		pos = "underpriced"
	case price <= stats.Median*1.03:
		pos = "competitive"
	case stats.P75 > 0 && price <= stats.P75:
		pos = "above_median"
	case stats.P75 == 0 && price <= stats.Median*1.15:
		pos = "above_median"
	default:
		pos = "overpriced"
	}

	dir := "at"
	if pct > 0.5 {
		dir = fmt.Sprintf("+%.1f%% above", pct)
	} else if pct < -0.5 {
		dir = fmt.Sprintf("%.1f%% below", math.Abs(pct))
	}
	summary := fmt.Sprintf("%s market median (%.2f KM) — %s", dir, stats.Median, strings.ReplaceAll(pos, "_", " "))

	return &domain.PriceComparison{
		CurrentPriceKM:       round2(price),
		DeltaVsMedianKM:      deltaMedian,
		DeltaVsMedianPct:     pct,
		DeltaVsCompetitiveKM: deltaComp,
		Position:             pos,
		Summary:              summary,
	}
}

func priceConfidence(count int) string {
	switch {
	case count <= 0:
		return "insufficient"
	case count < 5:
		return "low"
	case count < 15:
		return "medium"
	default:
		return "high"
	}
}

func nonZeroSlice(v int) []int {
	if v <= 0 {
		return nil
	}
	return []int{v}
}

func round2(v float64) float64 {
	return math.Round(v*100) / 100
}
