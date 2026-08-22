package domain

// SearchQuery is the set of filters for an OLX.ba article search.
// Nil pointers mean "no filter".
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
