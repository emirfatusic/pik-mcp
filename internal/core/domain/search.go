package domain

import (
	"sort"
	"strings"
)

// Listing conditions and types accepted by the search API.
const (
	StateNew  = "new"
	StateUsed = "used"

	ListingTypeSell = "sell"
	ListingTypeBuy  = "buy"
	ListingTypeRent = "rent"

	// Seller types after normalising the API's user_type.
	SellerShop    = "shop"
	SellerPrivate = "private"

	// SortBy fields accepted by the search API. Empty means PIK's own
	// relevance ordering.
	SortByPrice     = "price"
	SortByCreatedAt = "created_at"
	SortByRenewedAt = "renewed_at"
	SortByYear      = "year"
	SortByKM        = "km"
	SortByDistance   = "distance"
	SortByDiscount   = "discount"
	SortByPricePerM2 = "price_per_m2"

	SortOrderAsc  = "asc"
	SortOrderDesc = "desc"

	// DefaultPerPage is used when SearchQuery.PerPage is 0.
	DefaultPerPage = 40
	// MaxPerPage caps PerPage; the API accepts higher values but pages
	// grow unbounded, so the CLI clamps.
	MaxPerPage = 100
)

// AvailabilityMode selects which listings the client keeps.
type AvailabilityMode int

const (
	// AvailabilityAvailable keeps only available=true (the default).
	AvailabilityAvailable AvailabilityMode = iota
	// AvailabilityAll keeps sold and available listings.
	AvailabilityAll
	// AvailabilitySold keeps only unavailable listings.
	AvailabilitySold
)

// SearchQuery is the set of filters for a PIK article search.
// Nil pointers mean "no filter"; empty strings mean "no filter" for
// the string fields.
type SearchQuery struct {
	Keyword    string
	CategoryID *int
	BrandID    *int
	ModelID    *int
	PriceFrom  *int
	PriceTo    *int
	CantonID   *int
	CityID     *int

	// Plural forms support the CLI's multi-value flags. The single fields
	// above stay for callers that want one value.
	BrandIDs  []int
	ModelIDs  []int
	CantonIDs []int
	CityIDs   []int

	// Attributes is the legacy PIK attribute filter in colon-separated
	// form, e.g. "Boja:Crvena;Godište:2010-2020". The gateway hex-encodes
	// it verbatim.
	Attributes string
	// ServerAttributes are validated filters discovered from the category
	// attributes endpoint. They are encoded as id(value) pairs.
	ServerAttributes []AttributeFilter

	// State is the item condition: StateNew or StateUsed.
	State string
	// ListingType is sell, buy or rent.
	ListingType string
	// SortBy is one of the SortBy* constants; empty keeps PIK relevance.
	SortBy string
	// SortOrder is SortOrderAsc or SortOrderDesc; only meaningful with SortBy.
	SortOrder string
	// PerPage is results per page; 0 uses DefaultPerPage.
	PerPage int
	// Page is 1-based; 0 or 1 requests the first page.
	Page int
}

// HasServerFilters reports whether any filter requires the API (as opposed
// to post-processing on the client).
func (q SearchQuery) HasServerFilters() bool {
	return q.Keyword != "" || q.CategoryID != nil || q.BrandID != nil || q.ModelID != nil ||
		q.PriceFrom != nil || q.PriceTo != nil || q.CantonID != nil || q.CityID != nil ||
		len(q.BrandIDs) > 0 || len(q.ModelIDs) > 0 || len(q.CantonIDs) > 0 || len(q.CityIDs) > 0 ||
		q.Attributes != "" || len(q.ServerAttributes) > 0 || q.State != "" || q.ListingType != ""
}

// EncodeServerAttributes renders all validated filters for the API.
func (q SearchQuery) EncodeServerAttributes() string {
	parts := make([]string, 0, len(q.ServerAttributes))
	for _, f := range q.ServerAttributes {
		parts = append(parts, f.Encode())
	}
	return strings.Join(parts, ":")
}

// SearchMeta describes the pagination state of a search result page.
type SearchMeta struct {
	Total       int `json:"total"`
	LastPage    int `json:"last_page"`
	CurrentPage int `json:"current_page"`
	PerPage     int `json:"per_page"`
}

// SearchResult is one page of ads plus pagination metadata.
type SearchResult struct {
	Ads  []Ad       `json:"ads"`
	Meta SearchMeta `json:"meta"`
}

// PriceSummary holds summary statistics for a price slice.
type PriceSummary struct {
	Count  int     `json:"count"`
	Min    float64 `json:"min"`
	P25    float64 `json:"p25,omitempty"`
	Median float64 `json:"median"`
	P75    float64 `json:"p75,omitempty"`
	Mean   float64 `json:"mean"`
	Max    float64 `json:"max"`
}

// PriceStats summarises the prices of a result set, optionally broken down by
// availability (active vs sold) and seller type (private vs shop).
type PriceStats struct {
	Count    int           `json:"count"`
	Currency string        `json:"currency,omitempty"`
	Min      float64       `json:"min"`
	P25      float64       `json:"p25,omitempty"`
	Median   float64       `json:"median"`
	P75      float64       `json:"p75,omitempty"`
	Mean     float64       `json:"mean"`
	Max      float64       `json:"max"`
	Active   *PriceSummary `json:"active,omitempty"`
	Sold     *PriceSummary `json:"sold,omitempty"`
	Private  *PriceSummary `json:"private,omitempty"`
	Shop     *PriceSummary `json:"shop,omitempty"`
}

// PageStats is the extended pagination metadata printed by --stats.
type PageStats struct {
	Total        int         `json:"total"`
	Pages        int         `json:"pages"`
	CurrentPage  int         `json:"current_page,omitempty"`
	PagesFetched int         `json:"pages_fetched,omitempty"`
	HasMore      bool        `json:"has_more,omitempty"`
	Fetched      int         `json:"fetched"`
	PerPage      int         `json:"per_page,omitempty"`
	Matched      int         `json:"matched,omitempty"`
	Returned     int         `json:"returned,omitempty"`
	Limited      bool        `json:"limited,omitempty"`
	Limit        int         `json:"limit,omitempty"`
	PriceStats   *PriceStats `json:"price_stats,omitempty"`
}

// FilterSource says where a filter was applied.
type FilterSource string

const (
	FilterServer FilterSource = "server"
	FilterClient FilterSource = "client"
	FilterSort   FilterSource = "sort"
)

// FilterReport describes one applied filter for --explain and stderr echoes.
type FilterReport struct {
	Name    string       `json:"name"`
	Value   string       `json:"value"`
	Kind    string       `json:"kind,omitempty"`
	Source  FilterSource `json:"source"`
	Applied bool         `json:"applied"`
	Note    string       `json:"note,omitempty"`
}

// ComputePriceStats computes min, quartiles, median, mean and max across ads
// with a positive price, including active/sold and private/shop breakdowns
// when distinct segments exist. Returns nil when no ad has a positive price.
func ComputePriceStats(ads []Ad) *PriceStats {
	var all, active, sold, priv, shop []float64
	for _, ad := range ads {
		if ad.Price <= 0 {
			continue
		}
		all = append(all, ad.Price)
		if IsEffectivelyAvailable(ad.CategoryID, ad.Available, ad.Status) {
			active = append(active, ad.Price)
		} else {
			sold = append(sold, ad.Price)
		}
		switch ad.SellerType() {
		case "private":
			priv = append(priv, ad.Price)
		case "shop":
			shop = append(shop, ad.Price)
		}
	}
	base := computePriceSummary(all)
	if base == nil {
		return nil
	}
	ps := &PriceStats{
		Count:  base.Count,
		Min:    base.Min,
		P25:    base.P25,
		Median: base.Median,
		P75:    base.P75,
		Mean:   base.Mean,
		Max:    base.Max,
	}
	if len(sold) > 0 {
		ps.Active = computePriceSummary(active)
		ps.Sold = computePriceSummary(sold)
	}
	if len(priv) > 0 && len(shop) > 0 {
		ps.Private = computePriceSummary(priv)
		ps.Shop = computePriceSummary(shop)
	}
	return ps
}

// ConvertPriceStats returns a copy of ps converted to the requested display
// currency ("EUR"). For "KM" (or nil), ps is returned as-is.
func ConvertPriceStats(ps *PriceStats, currency string) *PriceStats {
	if ps == nil || !strings.EqualFold(strings.TrimSpace(currency), CurrencyEUR) {
		return ps
	}
	conv := func(v float64) float64 { return round2(KMToEUR(v)) }
	convSummary := func(s *PriceSummary) *PriceSummary {
		if s == nil {
			return nil
		}
		return &PriceSummary{
			Count:  s.Count,
			Min:    conv(s.Min),
			P25:    conv(s.P25),
			Median: conv(s.Median),
			P75:    conv(s.P75),
			Mean:   conv(s.Mean),
			Max:    conv(s.Max),
		}
	}
	return &PriceStats{
		Count:    ps.Count,
		Currency: CurrencyEUR,
		Min:      conv(ps.Min),
		P25:      conv(ps.P25),
		Median:   conv(ps.Median),
		P75:      conv(ps.P75),
		Mean:     conv(ps.Mean),
		Max:      conv(ps.Max),
		Active:   convSummary(ps.Active),
		Sold:     convSummary(ps.Sold),
		Private:  convSummary(ps.Private),
		Shop:     convSummary(ps.Shop),
	}
}

func computePriceSummary(prices []float64) *PriceSummary {
	if len(prices) == 0 {
		return nil
	}
	sorted := append([]float64(nil), prices...)
	sort.Float64s(sorted)
	var sum float64
	for _, p := range sorted {
		sum += p
	}
	n := len(sorted)
	return &PriceSummary{
		Count:  n,
		Min:    round2(sorted[0]),
		P25:    round2(percentile(sorted, 0.25)),
		Median: round2(percentile(sorted, 0.50)),
		P75:    round2(percentile(sorted, 0.75)),
		Mean:   round2(sum / float64(n)),
		Max:    round2(sorted[n-1]),
	}
}

func percentile(sorted []float64, p float64) float64 {
	n := len(sorted)
	if n == 1 {
		return sorted[0]
	}
	pos := p * float64(n-1)
	lo := int(pos)
	hi := lo + 1
	if hi >= n {
		return sorted[n-1]
	}
	frac := pos - float64(lo)
	return sorted[lo] + frac*(sorted[hi]-sorted[lo])
}

// ReportsHaveClient reports whether any of the filters is client-side.
func ReportsHaveClient(reports []FilterReport) bool {
	for _, r := range reports {
		if r.Source == FilterClient {
			return true
		}
	}
	return false
}

// SplitOrKeywords splits a primary keyword and any extra OR keywords on '|' or
// uppercase " OR ", trimming whitespace and deduplicating case-insensitively
// while preserving order.
func SplitOrKeywords(keyword string, extra []string) []string {
	var raw []string
	if strings.TrimSpace(keyword) != "" {
		raw = append(raw, keyword)
	}
	raw = append(raw, extra...)

	var out []string
	seen := make(map[string]bool)
	add := func(s string) {
		s = strings.TrimSpace(s)
		if s == "" {
			return
		}
		key := strings.ToLower(s)
		if seen[key] {
			return
		}
		seen[key] = true
		out = append(out, s)
	}
	for _, item := range raw {
		for _, pipePart := range strings.Split(item, "|") {
			for _, orPart := range splitWordOR(pipePart) {
				add(orPart)
			}
		}
	}
	return out
}

// splitWordOR splits on uppercase " OR " surrounded by whitespace so normal
// lowercase words (e.g. "or") are never treated as boolean operators.
func splitWordOR(s string) []string {
	var parts []string
	for {
		idx := strings.Index(s, " OR ")
		if idx < 0 {
			parts = append(parts, s)
			break
		}
		parts = append(parts, s[:idx])
		s = s[idx+4:]
	}
	return parts
}
