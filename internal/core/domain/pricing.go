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

// PriceSuggestion is the schema-v1 output of SuggestListingPrice across CLI
// and MCP.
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
	// Vehicle peer matching (cars): the server-side filters of the level that
	// produced the sample, every level tried, the peers used, and whether
	// prices were adjusted to the source's mileage.
	PeerMatchLevel *int       `json:"peer_match_level,omitempty"`
	AppliedFilters []string   `json:"applied_filters,omitempty"`
	WideningSteps  []PeerStep `json:"widening_steps,omitempty"`
	Peers          []PeerRef  `json:"peers,omitempty"`
	KMAdjusted     bool       `json:"km_adjusted,omitempty"`
}

// PeerStep records one level of the peer-matching ladder.
type PeerStep struct {
	Level   int      `json:"level"`
	Filters []string `json:"filters"`
	Peers   int      `json:"peers"`
}

// PeerRef is one comparable listing used in a price benchmark.
type PeerRef struct {
	ID            int      `json:"id"`
	URL           string   `json:"url"`
	Price         float64  `json:"price"`
	AdjustedPrice *float64 `json:"adjusted_price,omitempty"`
	Year          *int     `json:"year,omitempty"`
	KM            *int     `json:"km,omitempty"`
	Fuel          string   `json:"fuel,omitempty"`
}
