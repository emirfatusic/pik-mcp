package domain

import (
	"math"
	"strings"
)

// Listing history event constants recorded in watch-history/listings.jsonl.
const (
	HistoryEventFirstSeen    = "first_seen"
	HistoryEventPriceChanged = "price_changed"
	HistoryEventRemoved      = "removed"
	HistoryEventReappeared   = "reappeared"
)

// ListingHistoryPoint records a single price or availability transition for a listing.
type ListingHistoryPoint struct {
	Timestamp  string  `json:"ts"`    // RFC3339 UTC
	Watch      string  `json:"watch"` // watch name that observed it
	ListingID  int     `json:"listing_id"`
	Event      string  `json:"event"` // "first_seen" | "price_changed" | "removed" | "reappeared"
	Price      float64 `json:"price"`
	PrevPrice  float64 `json:"prev_price,omitempty"`
	Title      string  `json:"title,omitempty"`
	CategoryID int     `json:"category_id,omitempty"`
}

// MarketHistoryPoint records aggregate price statistics for a watch run.
type MarketHistoryPoint struct {
	Timestamp string  `json:"ts"`
	Watch     string  `json:"watch"`
	Count     int     `json:"count"`
	Min       float64 `json:"min"`
	P25       float64 `json:"p25"`
	Median    float64 `json:"median"`
	Mean      float64 `json:"mean"`
	P75       float64 `json:"p75"`
	Max       float64 `json:"max"`
}

// ListingPriceHistory summarizes the full recorded price trajectory of one listing.
type ListingPriceHistory struct {
	SchemaVersion int                   `json:"schema_version"`
	ListingID     int                   `json:"listing_id"`
	Title         string                `json:"title,omitempty"`
	URL           string                `json:"url"`
	FirstSeen     string                `json:"first_seen,omitempty"`
	LastSeen      string                `json:"last_seen,omitempty"`
	InitialPrice  float64               `json:"initial_price,omitempty"`
	CurrentPrice  float64               `json:"current_price,omitempty"`
	LowestPrice   float64               `json:"lowest_price,omitempty"`
	HighestPrice  float64               `json:"highest_price,omitempty"`
	TotalDeltaKM  float64               `json:"total_delta_km,omitempty"`
	TotalDeltaPct float64               `json:"total_delta_pct,omitempty"`
	Points        []ListingHistoryPoint `json:"points"`
}

// MarketHistoryReport summarizes the recorded market median and volume trend for a watch.
type MarketHistoryReport struct {
	SchemaVersion  int                  `json:"schema_version"`
	Watch          string               `json:"watch"`
	Runs           int                  `json:"runs"`
	FirstRun       string               `json:"first_run,omitempty"`
	LastRun        string               `json:"last_run,omitempty"`
	InitialMedian  float64              `json:"initial_median,omitempty"`
	LatestMedian   float64              `json:"latest_median,omitempty"`
	LowestMedian   float64              `json:"lowest_median,omitempty"`
	HighestMedian  float64              `json:"highest_median,omitempty"`
	MedianDeltaKM  float64              `json:"median_delta_km,omitempty"`
	MedianDeltaPct float64              `json:"median_delta_pct,omitempty"`
	Sparkline      string               `json:"sparkline,omitempty"`
	Points         []MarketHistoryPoint `json:"points"`
}

// WatchHistoryPruneResult summarizes a retention compaction run on watch history logs.
type WatchHistoryPruneResult struct {
	SchemaVersion   int    `json:"schema_version"`
	Cutoff          string `json:"cutoff"`
	DryRun          bool   `json:"dry_run,omitempty"`
	ListingsRemoved int    `json:"listings_removed"`
	ListingsKept    int    `json:"listings_kept"`
	MarketsRemoved  int    `json:"markets_removed"`
	MarketsKept     int    `json:"markets_kept"`
}

var sparklineBlocks = []rune{'▁', '▂', '▃', '▄', '▅', '▆', '▇', '█'}

// Sparkline renders a compact Unicode sparkline for a slice of numeric values.
func Sparkline(vals []float64) string {
	if len(vals) == 0 {
		return ""
	}
	minVal, maxVal := vals[0], vals[0]
	for _, v := range vals[1:] {
		if v < minVal {
			minVal = v
		}
		if v > maxVal {
			maxVal = v
		}
	}
	var b strings.Builder
	b.Grow(len(vals) * 3)
	span := maxVal - minVal
	for _, v := range vals {
		if span == 0 {
			b.WriteRune(sparklineBlocks[3])
			continue
		}
		norm := (v - minVal) / span
		idx := int(math.Round(norm * float64(len(sparklineBlocks)-1)))
		if idx < 0 {
			idx = 0
		}
		if idx >= len(sparklineBlocks) {
			idx = len(sparklineBlocks) - 1
		}
		b.WriteRune(sparklineBlocks[idx])
	}
	return b.String()
}
