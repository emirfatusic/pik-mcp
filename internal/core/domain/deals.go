package domain

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
)

// DealItem is one below-market deal with its benchmark statistics.
type DealItem struct {
	SearchItem
	MarketMedian   float64 `json:"market_median"`
	MarketMin      float64 `json:"market_min"`
	MarketMax      float64 `json:"market_max"`
	MarketSamples  int     `json:"market_samples"`
	VsMarketPct    float64 `json:"vs_market_pct"`
	BenchmarkQuery string  `json:"benchmark_query"`
	BenchmarkUnit  string  `json:"benchmark_unit,omitempty"`
	Condition       string  `json:"condition,omitempty"`
	AreaMismatch    bool    `json:"area_mismatch,omitempty"`
	TerraceAdjusted bool    `json:"terrace_adjusted,omitempty"`
	BudgetRange     string  `json:"budget_range,omitempty"`
}

// BudgetBucket is an inclusive KM price range [Min, Max] used to stratify deal
// results across budget tiers. Max == 0 means unbounded above.
type BudgetBucket struct {
	Min   int
	Max   int
	Label string
}

// ParseBudgetBuckets parses either an integer count N (splitting [priceFrom, priceTo]
// into N equal bands) or explicit comma-separated ranges like
// "0-4500,4501-8000,8001-11500,11501-15000".
func ParseBudgetBuckets(spec string, priceFrom, priceTo *int) ([]BudgetBucket, error) {
	spec = strings.TrimSpace(spec)
	if spec == "" {
		return nil, nil
	}
	if n, err := strconv.Atoi(spec); err == nil {
		if n <= 0 || n > 20 {
			return nil, fmt.Errorf("buckets count must be between 1 and 20, got %d", n)
		}
		if priceTo == nil || *priceTo <= 0 {
			return nil, fmt.Errorf("buckets count %d requires --price-to or --budget-eur (or specify explicit ranges like 0-5000,5001-10000)", n)
		}
		lo := 0
		if priceFrom != nil && *priceFrom > 0 {
			lo = *priceFrom
		}
		hi := *priceTo
		if hi <= lo {
			return nil, fmt.Errorf("invalid price bounds %d..%d for buckets", lo, hi)
		}
		span := hi - lo
		buckets := make([]BudgetBucket, 0, n)
		for i := 0; i < n; i++ {
			bMin := lo + (span*i)/n
			if i > 0 {
				bMin++
			}
			bMax := lo + (span*(i+1))/n
			if i == n-1 {
				bMax = hi
			}
			buckets = append(buckets, BudgetBucket{
				Min:   bMin,
				Max:   bMax,
				Label: fmt.Sprintf("%d-%d KM", bMin, bMax),
			})
		}
		return buckets, nil
	}

	parts := strings.Split(spec, ",")
	buckets := make([]BudgetBucket, 0, len(parts))
	for _, raw := range parts {
		part := strings.TrimSpace(raw)
		if part == "" {
			continue
		}
		dash := strings.IndexByte(part, '-')
		if dash < 0 {
			return nil, fmt.Errorf("invalid bucket range %q (expected min-max, e.g. 0-5000)", part)
		}
		loStr := strings.TrimSpace(part[:dash])
		hiStr := strings.TrimSpace(part[dash+1:])
		var lo, hi int
		if loStr != "" {
			v, err := strconv.Atoi(loStr)
			if err != nil || v < 0 {
				return nil, fmt.Errorf("invalid bucket lower bound in %q", part)
			}
			lo = v
		}
		if hiStr != "" {
			v, err := strconv.Atoi(hiStr)
			if err != nil || v <= 0 {
				return nil, fmt.Errorf("invalid bucket upper bound in %q", part)
			}
			hi = v
		}
		if hi > 0 && hi < lo {
			return nil, fmt.Errorf("invalid bucket range %q: max < min", part)
		}
		label := fmt.Sprintf("%d-%d KM", lo, hi)
		if hi == 0 {
			label = fmt.Sprintf("%d+ KM", lo)
		}
		buckets = append(buckets, BudgetBucket{Min: lo, Max: hi, Label: label})
	}
	if len(buckets) == 0 {
		return nil, fmt.Errorf("empty buckets specification")
	}
	return buckets, nil
}

// SelectBucketDeals assigns deals to budget buckets and keeps up to perBucket
// top deals (sorted by VsMarketPct desc) from each bucket, preserving bucket order.
func SelectBucketDeals(deals []DealItem, buckets []BudgetBucket, perBucket int) []DealItem {
	if len(buckets) == 0 {
		return deals
	}
	if perBucket <= 0 {
		perBucket = 3
	}
	grouped := make([][]DealItem, len(buckets))
	for _, d := range deals {
		p := d.Price.Amount
		for i, b := range buckets {
			if p >= float64(b.Min) && (b.Max == 0 || p <= float64(b.Max)) {
				d.BudgetRange = b.Label
				grouped[i] = append(grouped[i], d)
				break
			}
		}
	}
	var out []DealItem
	for _, g := range grouped {
		sort.SliceStable(g, func(i, j int) bool {
			return g[i].VsMarketPct > g[j].VsMarketPct
		})
		if len(g) > perBucket {
			g = g[:perBucket]
		}
		out = append(out, g...)
	}
	return out
}

// DealsDocument is the schema-v1 JSON output of `pik deals --json` and MCP `find_deals`.
type DealsDocument struct {
	SchemaVersion   int        `json:"schema_version"`
	FetchedAt       string     `json:"fetched_at,omitempty"`
	SessionVerified bool       `json:"session_verified"`
	Partial         bool       `json:"partial,omitempty"`
	PartialReason   string     `json:"partial_reason,omitempty"`
	Items           []DealItem `json:"items"`
	Warnings        []string   `json:"warnings,omitempty"`
}

// ComputeFloatStats returns min, quartiles, median, mean, and max for a slice
// of positive float64 values. Returns nil if no positive values are present.
func ComputeFloatStats(vals []float64) *PriceStats {
	clean := make([]float64, 0, len(vals))
	var sum float64
	for _, v := range vals {
		if v > 0 {
			clean = append(clean, v)
			sum += v
		}
	}
	if len(clean) == 0 {
		return nil
	}
	sort.Float64s(clean)
	n := len(clean)
	return &PriceStats{
		Count:  n,
		Min:    round2(clean[0]),
		P25:    round2(percentile(clean, 0.25)),
		Median: round2(percentile(clean, 0.50)),
		Mean:   round2(sum / float64(n)),
		P75:    round2(percentile(clean, 0.75)),
		Max:    round2(clean[n-1]),
	}
}

// EvaluateUnitDeals benchmarks listings by price per m² within their category
// (and condition bucket when >= 3 peers share the same condition).
func EvaluateUnitDeals(ads []Ad, details map[int]*ListingDetail, minDiscount float64, limit int) []DealItem {
	type entry struct {
		ad              Ad
		detail          *ListingDetail
		area            float64
		mismatch        bool
		terraceAdjusted bool
		balcony         *float64
		unitPrice       float64
		condition       string
	}

	var entries []entry
	byCat := map[int][]float64{}
	byCatCond := map[string][]float64{}

	for _, ad := range ads {
		if ad.Price <= 0 {
			continue
		}
		// Skip obvious placeholder / per-m²-as-total / rental prices in residential categories.
		if (ad.CategoryID == 23 || ad.CategoryID == 24) && ad.Price < 15000 {
			continue
		}
		if ad.CategoryID == 29 && ad.Price < 500 {
			continue
		}
		d := details[ad.ID]
		area, mismatch, terraceAdjusted, balcony := EffectiveDealAreaM2(ad, d)
		if area == nil || *area <= 0 {
			continue
		}
		up := ad.Price / *area
		if up <= 0 {
			continue
		}
		cond := ListingCondition(d)
		entries = append(entries, entry{
			ad:              ad,
			detail:          d,
			area:            *area,
			mismatch:        mismatch,
			terraceAdjusted: terraceAdjusted,
			balcony:         balcony,
			unitPrice:       up,
			condition:       cond,
		})
		byCat[ad.CategoryID] = append(byCat[ad.CategoryID], up)
		if cond != "" {
			key := fmt.Sprintf("%d:%s", ad.CategoryID, NormaliseText(cond))
			byCatCond[key] = append(byCatCond[key], up)
		}
	}

	var deals []DealItem
	for _, e := range entries {
		peers := byCat[e.ad.CategoryID]
		benchLabel := fmt.Sprintf("cat:%d (KM/m2)", e.ad.CategoryID)
		if e.condition != "" {
			key := fmt.Sprintf("%d:%s", e.ad.CategoryID, NormaliseText(e.condition))
			if condPeers := byCatCond[key]; len(condPeers) >= 3 {
				peers = condPeers
				benchLabel = fmt.Sprintf("cat:%d %s (KM/m2)", e.ad.CategoryID, e.condition)
			}
		}
		ps := ComputeFloatStats(peers)
		if ps == nil || ps.Count < 3 || ps.Median <= 0 {
			continue
		}
		pct := (ps.Median - e.unitPrice) / ps.Median * 100
		if pct < minDiscount {
			continue
		}
		item := NewSearchItem(e.ad, e.detail)
		areaVal := round2(e.area)
		upVal := round2(e.unitPrice)
		item.AreaM2 = &areaVal
		item.PricePerM2 = &upVal
		if e.balcony != nil {
			balVal := round2(*e.balcony)
			item.BalconyAreaM2 = &balVal
		}
		deals = append(deals, DealItem{
			SearchItem:      item,
			MarketMedian:    ps.Median,
			MarketMin:       ps.Min,
			MarketMax:       ps.Max,
			MarketSamples:   ps.Count,
			VsMarketPct:     math.Round(pct*100) / 100,
			BenchmarkQuery:  benchLabel,
			BenchmarkUnit:   "KM/m2",
			Condition:       e.condition,
			AreaMismatch:    e.mismatch,
			TerraceAdjusted: e.terraceAdjusted,
		})
	}

	sort.SliceStable(deals, func(i, j int) bool {
		return deals[i].VsMarketPct > deals[j].VsMarketPct
	})
	if limit > 0 && len(deals) > limit {
		deals = deals[:limit]
	}
	return deals
}
