package domain

import "strings"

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

	// SortBy fields accepted by the search API. Empty means OLX's own
	// relevance ordering.
	SortByPrice     = "price"
	SortByCreatedAt = "created_at"
	SortByRenewedAt = "renewed_at"
	SortByYear      = "year"
	SortByKM        = "km"
	SortByDistance  = "distance"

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

// SearchQuery is the set of filters for an OLX.ba article search.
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
	// above stay for callers (and the TUI) that want one value.
	BrandIDs  []int
	ModelIDs  []int
	CantonIDs []int
	CityIDs   []int

	// Attributes is the legacy OLX attribute filter in colon-separated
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
	// SortBy is one of the SortBy* constants; empty keeps OLX relevance.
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

// PageStats is the extended pagination metadata printed by --stats.
type PageStats struct {
	Total       int `json:"total"`
	Pages       int `json:"pages"`
	CurrentPage int `json:"current_page,omitempty"`
	Fetched     int `json:"fetched"`
	PerPage     int `json:"per_page,omitempty"`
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

// ReportsHaveClient reports whether any of the filters is client-side.
func ReportsHaveClient(reports []FilterReport) bool {
	for _, r := range reports {
		if r.Source == FilterClient {
			return true
		}
	}
	return false
}
