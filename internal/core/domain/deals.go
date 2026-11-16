package domain

import (
	"fmt"
	"math"
	"sort"
)

// DealItem is one below-market deal with its benchmark statistics.
type DealItem struct {
	SearchItem
	MarketMedian   float64  `json:"market_median"`
	MarketMin      float64  `json:"market_min"`
	MarketMax      float64  `json:"market_max"`
	MarketSamples  int      `json:"market_samples"`
	VsMarketPct    float64  `json:"vs_market_pct"`
	BenchmarkQuery string   `json:"benchmark_query"`
	BenchmarkUnit  string   `json:"benchmark_unit,omitempty"`
	Condition      string   `json:"condition,omitempty"`
	AreaMismatch   bool     `json:"area_mismatch,omitempty"`
}

// DealsDocument is the schema-v1 JSON output of `pik deals --json` and MCP `find_deals`.
type DealsDocument struct {
	SchemaVersion int        `json:"schema_version"`
	Items         []DealItem `json:"items"`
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
		ad        Ad
		detail    *ListingDetail
		area      float64
		mismatch  bool
		unitPrice float64
		condition string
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
		area, mismatch := ExtractAreaM2(ad, d)
		if area == nil || *area <= 0 {
			continue
		}
		up := ad.Price / *area
		if up <= 0 {
			continue
		}
		cond := ListingCondition(d)
		entries = append(entries, entry{
			ad:        ad,
			detail:    d,
			area:      *area,
			mismatch:  mismatch,
			unitPrice: up,
			condition: cond,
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
		deals = append(deals, DealItem{
			SearchItem:     item,
			MarketMedian:   ps.Median,
			MarketMin:      ps.Min,
			MarketMax:      ps.Max,
			MarketSamples:  ps.Count,
			VsMarketPct:    math.Round(pct*100) / 100,
			BenchmarkQuery: benchLabel,
			BenchmarkUnit:  "KM/m2",
			Condition:      e.condition,
			AreaMismatch:   e.mismatch,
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
