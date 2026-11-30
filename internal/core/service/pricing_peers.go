package service

import (
	"context"
	"fmt"
	"math"
	"sort"
	"strings"

	"github.com/mustafaGlobal/pik-mcp/internal/core/domain"
	"github.com/mustafaGlobal/pik-mcp/internal/core/port"
)

const (
	carCategoryID = 18
	// minLadderPeers is the sample size that stops the peer ladder.
	minLadderPeers = 5
	// maxLadderLevel is the loosest server-filtered level; beyond it the
	// legacy brand/model/year queries run.
	maxLadderLevel = 4
	// kmAdjustPerStep is the price change per kmAdjustStep of mileage gap.
	kmAdjustPerStep = 0.01
	kmAdjustStep    = 10000.0
	kmAdjustCap     = 0.15
)

// VehicleSpec is the part of a car listing used to match pricing peers.
type VehicleSpec struct {
	Year         *int
	PowerKW      *int
	EngineL      *float64
	Transmission string
	Body         string
	Drivetrain   string
	Fuel         string
	KM           *int
}

// VehicleSpecFromDetail reads the matching spec from a listing's attributes.
func VehicleSpecFromDetail(d domain.ListingDetail) VehicleSpec {
	attrs := d.TriStateAttributes()
	var s VehicleSpec
	if v := floatFromAny(attrs["godiste"]); v != nil {
		y := int(*v)
		s.Year = &y
	}
	if v := floatFromAny(attrs["kilovata-kw"]); v != nil && *v > 0 {
		kw := int(*v)
		s.PowerKW = &kw
	}
	if v := floatFromAny(attrs["kubikaza"]); v != nil && *v > 0 {
		l := *v
		if l >= 100 {
			l = math.Round(l/100) / 10
		}
		s.EngineL = &l
	}
	if v := floatFromAny(attrs["kilometra-a"]); v != nil {
		km := int(*v)
		s.KM = &km
	}
	str := func(code string) string {
		if v, ok := attrs[code]; ok && v != nil {
			return strings.TrimSpace(fmt.Sprint(v))
		}
		return ""
	}
	s.Transmission = str("transmisija")
	s.Body = str("tip")
	s.Drivetrain = str("pogon")
	s.Fuel = str("gorivo")
	return s
}

// VehiclePeerAttrFilters builds the server-side attribute filters of one
// ladder level. Level 0 is the tightest match; each level loosens it:
//
//	0: year ±1, kW ±10% (or engine size), transmission, body, drivetrain, fuel, km ±50,000
//	1: drop km
//	2: drop body and drivetrain
//	3: kW ±20%, year ±2
//	4: drop transmission
//
// Specs the category cannot filter on are skipped. Labels are the CODE:VALUE
// specs applied.
func VehiclePeerAttrFilters(set domain.AttributeSet, s VehicleSpec, level int) ([]domain.AttributeFilter, []string) {
	var specs []string
	yearSpan, kwSpan := 1, 0.10
	if level >= 3 {
		yearSpan, kwSpan = 2, 0.20
	}
	if s.Year != nil && *s.Year >= 1950 {
		specs = append(specs, fmt.Sprintf("godiste:%d-%d", *s.Year-yearSpan, *s.Year+yearSpan))
	}
	if s.PowerKW != nil {
		lo := int(math.Round(float64(*s.PowerKW) * (1 - kwSpan)))
		hi := int(math.Round(float64(*s.PowerKW) * (1 + kwSpan)))
		specs = append(specs, fmt.Sprintf("kilovata-kw:%d-%d", lo, hi))
	} else if s.EngineL != nil {
		specs = append(specs, fmt.Sprintf("kubikaza:%.1f-%.1f", *s.EngineL, *s.EngineL))
	}
	if s.Transmission != "" && level < 4 {
		specs = append(specs, "transmisija:"+s.Transmission)
	}
	if level < 2 {
		if s.Body != "" {
			specs = append(specs, "tip:"+s.Body)
		}
		if s.Drivetrain != "" {
			specs = append(specs, "pogon:"+s.Drivetrain)
		}
	}
	if s.Fuel != "" {
		specs = append(specs, "gorivo:"+s.Fuel)
	}
	if s.KM != nil && level == 0 {
		specs = append(specs, fmt.Sprintf("kilometra-a:%d-%d", max(0, *s.KM-50000), *s.KM+50000))
	}
	var filters []domain.AttributeFilter
	var labels []string
	for _, spec := range specs {
		f, err := domain.ResolveAttributeSpec(set, spec)
		if err != nil {
			continue
		}
		filters = append(filters, f)
		labels = append(labels, spec)
	}
	return filters, labels
}

// kmAdjustedPrice restates a peer's price at the source's mileage: 1% per
// 10,000 km of difference, capped at ±15%. A peer that drove more is worth
// more at the source's (lower) mileage.
func kmAdjustedPrice(price float64, peerKM, srcKM int) float64 {
	f := kmAdjustPerStep * float64(peerKM-srcKM) / kmAdjustStep
	f = math.Max(-kmAdjustCap, math.Min(kmAdjustCap, f))
	return round2(price * (1 + f))
}

type ladderResult struct {
	level     int
	labels    []string
	peers     []domain.Ad
	truncated bool
}

// runVehiclePeerLadder searches peers level by level and stops at the first
// level with at least minLadderPeers priced listings. ok is false when no
// server-filtered level reached that size (the caller then falls back to the
// legacy queries); steps lists every level tried.
func runVehiclePeerLadder(
	ctx context.Context,
	gateway port.PikGateway,
	src domain.ListingDetail,
	spec VehicleSpec,
	req PriceSuggestRequest,
	maxPages, maxCandidates int,
) (ladderResult, []domain.PeerStep, bool, error) {
	attrs, err := gateway.CategoryAttributes(ctx, src.CategoryID)
	if err != nil || len(attrs) == 0 {
		return ladderResult{}, nil, false, nil
	}
	set := domain.AttributeSetFor(src.CategoryID, attrs)
	cities := LoadAllCities(ctx, gateway)
	var steps []domain.PeerStep
	prevKey := ""
	for level := 0; level <= maxLadderLevel; level++ {
		filters, labels := VehiclePeerAttrFilters(set, spec, level)
		key := strings.Join(labels, ";")
		if len(filters) == 0 || key == prevKey {
			continue
		}
		prevKey = key
		catID := src.CategoryID
		q := domain.SearchQuery{
			CategoryID:       &catID,
			BrandIDs:         nonZeroSlice(src.Brand.ID),
			ModelIDs:         nonZeroSlice(src.ModelID),
			CantonIDs:        append([]int(nil), req.CantonIDs...),
			CityIDs:          append([]int(nil), req.CityIDs...),
			State:            src.State,
			ServerAttributes: filters,
			PerPage:          domain.MaxPerPage,
		}
		seen := map[int]bool{src.ID: true}
		var peers []domain.Ad
		for page := 1; page <= maxPages; page++ {
			q.Page = page
			sr, err := gateway.SearchAds(ctx, q)
			if err != nil {
				return ladderResult{}, steps, false, err
			}
			for _, ad := range sr.Ads {
				if seen[ad.ID] {
					continue
				}
				seen[ad.ID] = true
				if ad.CategoryID == 0 {
					ad.CategoryID = catID
				}
				peers = append(peers, ad)
			}
			if sr.Meta.LastPage <= 0 || page >= sr.Meta.LastPage || len(sr.Ads) == 0 {
				break
			}
		}
		EnrichAds(peers, cities)
		peers = domain.ApplyFilters(peers, nil, domain.ListingFilters{
			Availability:   domain.AvailabilityAvailable,
			HasPrice:       true,
			ExcludeNoise:   true,
			ExcludeForeign: true,
		}).Ads
		peers = dropPlaceholderOutliers(peers)
		steps = append(steps, domain.PeerStep{Level: level, Filters: labels, Peers: len(peers)})
		if len(peers) >= minLadderPeers {
			res := ladderResult{level: level, labels: labels, peers: peers}
			if len(peers) > maxCandidates {
				if spec.KM != nil {
					srcKM := *spec.KM
					sort.SliceStable(peers, func(i, j int) bool {
						return kmGap(peers[i].KM, srcKM) < kmGap(peers[j].KM, srcKM)
					})
				}
				res.peers = peers[:maxCandidates]
				res.truncated = true
			}
			return res, steps, true, nil
		}
	}
	return ladderResult{}, steps, false, nil
}

func kmGap(km *int, src int) int {
	if km == nil {
		return math.MaxInt
	}
	d := *km - src
	if d < 0 {
		d = -d
	}
	return d
}

// applyLadderResult fills a suggestion from the ladder's peers, adjusting
// prices to the source's mileage when both mileages are known.
func applyLadderResult(out domain.PriceSuggestion, res ladderResult, spec VehicleSpec, steps []domain.PeerStep, sellerPrice *float64) domain.PriceSuggestion {
	level := res.level
	out.PeerMatchLevel = &level
	out.AppliedFilters = res.labels
	out.WideningSteps = steps
	out.BenchmarkQuery = strings.TrimSpace(fmt.Sprintf("%s %s", out.BenchmarkQuery, strings.Join(res.labels, "; ")))
	statsInput := make([]domain.Ad, 0, len(res.peers))
	for _, p := range res.peers {
		ref := domain.PeerRef{ID: p.ID, URL: p.URL(), Price: p.Price, Year: p.Year, KM: p.KM, Fuel: p.Fuel}
		adj := p
		if spec.KM != nil && p.KM != nil {
			v := kmAdjustedPrice(p.Price, *p.KM, *spec.KM)
			ref.AdjustedPrice = &v
			adj.Price = v
			out.KMAdjusted = true
		}
		out.Peers = append(out.Peers, ref)
		statsInput = append(statsInput, adj)
	}
	stats := domain.ComputePriceStats(statsInput)
	if stats == nil || stats.Count == 0 {
		return out
	}
	out.Stats = stats
	out.SampleSize = stats.Count
	out.Confidence = peerConfidence(stats.Count, level, res.truncated)
	fastKM, compKM := recommendPrices(stats)
	out.FastSalePriceKM = &fastKM
	out.CompetitivePriceKM = &compKM
	if sellerPrice != nil && *sellerPrice > 0 {
		out.Comparison = compareSellerPrice(*sellerPrice, stats, compKM, fastKM)
	}
	markLowConfidence(&out)
	if res.truncated {
		out.Notes = append(out.Notes, fmt.Sprintf("sample capped at %d peers (closest mileage kept); raise max_candidates for more", len(res.peers)))
	}
	if out.KMAdjusted {
		out.Notes = append(out.Notes, "peer prices adjusted to the listing's mileage (1% per 10,000 km, capped at ±15%)")
	}
	if level > 0 {
		out.Notes = append(out.Notes, fmt.Sprintf("peer filters widened to level %d of %d to find %d comparable listings", level, maxLadderLevel, stats.Count))
	}
	return out
}

// peerConfidence rates a benchmark by how tightly its peers match and whether
// the sample was cut: high needs a tight match (level 0-1), at least 15 peers
// and no truncation; medium needs level 0-2 and at least 8 peers.
func peerConfidence(count, level int, truncated bool) string {
	switch {
	case count < 3:
		return "insufficient"
	case level <= 1 && count >= 15 && !truncated:
		return "high"
	case level <= 2 && count >= 8:
		return "medium"
	default:
		return "low"
	}
}

// markLowConfidence prefixes the price verdict when the benchmark is weak, so
// "overpriced" is not read as a firm conclusion.
func markLowConfidence(out *domain.PriceSuggestion) {
	if out.Comparison != nil && (out.Confidence == "low" || out.Confidence == "insufficient") &&
		!strings.HasPrefix(out.Comparison.Summary, "low confidence: ") {
		out.Comparison.Summary = "low confidence: " + out.Comparison.Summary
	}
}

func hasFilterCode(filters []domain.AttributeFilter, code string) bool {
	for _, f := range filters {
		if f.Descriptor.Code == code {
			return true
		}
	}
	return false
}

func containsLabel(labels []string, prefix string) bool {
	for _, l := range labels {
		if strings.HasPrefix(l, prefix) {
			return true
		}
	}
	return false
}
