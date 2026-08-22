package domain

// Listing conditions and types accepted by the search API.
const (
	StateNew  = "new"
	StateUsed = "used"

	ListingTypeSell = "sell"
	ListingTypeBuy  = "buy"
	ListingTypeRent = "rent"

	// SortBy fields accepted by the search API. Empty means OLX's own
	// relevance ordering.
	SortByPrice     = "price"
	SortByCreatedAt = "created_at"
	SortByRenewedAt = "renewed_at"

	SortOrderAsc  = "asc"
	SortOrderDesc = "desc"

	// DefaultPerPage is used when SearchQuery.PerPage is 0.
	DefaultPerPage = 40
	// MaxPerPage caps PerPage; the API accepts higher values but pages
	// grow unbounded, so the CLI clamps.
	MaxPerPage = 100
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
	// Attributes is the OLX attribute filter in colon-separated form,
	// e.g. "Boja:Crvena;Godište:2010-2020". The gateway hex-encodes it.
	Attributes string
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
