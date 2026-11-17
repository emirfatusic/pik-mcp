package domain

// PriceComparison compares a seller's current or target asking price against
// the benchmark market distribution.
type PriceComparison struct {
	CurrentPriceKM       float64 `json:"current_price_km"`
	DeltaVsMedianKM      float64 `json:"delta_vs_median_km"`
	DeltaVsMedianPct     float64 `json:"delta_vs_median_pct"`
	DeltaVsCompetitiveKM float64 `json:"delta_vs_competitive_km"`
	Position             string  `json:"position"`
	Summary              string  `json:"summary"`
}

// PriceSuggestion is the schema-v1 output of SuggestListingPrice across CLI,
// MCP, and TUI.
type PriceSuggestion struct {
	SchemaVersion      int              `json:"schema_version"`
	ListingID          int              `json:"listing_id,omitempty"`
	Title              string           `json:"title,omitempty"`
	CategoryID         int              `json:"category_id,omitempty"`
	BenchmarkQuery     string           `json:"benchmark_query"`
	BenchmarkUnit      string           `json:"benchmark_unit"`
	Confidence         string           `json:"confidence"`
	SampleSize         int              `json:"sample_size"`
	Stats              *PriceStats      `json:"stats,omitempty"`
	UnitStats          *PriceStats      `json:"unit_stats,omitempty"`
	AreaM2             *float64         `json:"area_m2,omitempty"`
	FastSalePriceKM    *float64         `json:"fast_sale_price_km,omitempty"`
	CompetitivePriceKM *float64         `json:"competitive_price_km,omitempty"`
	FastSalePerM2      *float64         `json:"fast_sale_per_m2,omitempty"`
	CompetitivePerM2   *float64         `json:"competitive_per_m2,omitempty"`
	CurrentPriceKM     *float64         `json:"current_price_km,omitempty"`
	Comparison         *PriceComparison `json:"comparison,omitempty"`
	Notes              []string         `json:"notes,omitempty"`
}
