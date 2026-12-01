package domain

// DailyViewPoint is one day of listing views from GET /listings/:id/analytics.
type DailyViewPoint struct {
	Date      string `json:"date"`
	Count     int    `json:"count"`
	Sponsored int    `json:"sponsored"`
}

// AnalyticsBucket is one labeled count entry (platform or traffic source).
type AnalyticsBucket struct {
	Label string `json:"label"`
	Count int    `json:"count"`
}

// AnalyticsKeyword is one search keyword that led buyers to a listing.
type AnalyticsKeyword struct {
	Keyword string `json:"keyword"`
	Count   int    `json:"count"`
}

// AnalyticsPageHit tracks which search result page index drove listing views.
type AnalyticsPageHit struct {
	Page  int `json:"page"`
	Count int `json:"count"`
}

// LiveViewStats reports current/today live view counters for a listing.
type LiveViewStats struct {
	Now   int `json:"now"`
	Today int `json:"today"`
}

// ListingAnalytics holds per-listing engagement analytics with unformatted numeric values.
type ListingAnalytics struct {
	SchemaVersion       int                `json:"schema_version"`
	ListingID           int                `json:"listing_id"`
	TotalViews          int                `json:"total_views"`
	TotalSponsoredViews int                `json:"total_sponsored_views"`
	Live                LiveViewStats      `json:"live"`
	Views               []DailyViewPoint   `json:"views"`
	Platforms           []AnalyticsBucket  `json:"platforms,omitempty"`
	Sources             []AnalyticsBucket  `json:"sources,omitempty"`
	Keywords            []AnalyticsKeyword `json:"keywords,omitempty"`
	Pages               []AnalyticsPageHit `json:"pages,omitempty"`
}

// CreditTransaction represents one entry in the authenticated user's PIK credit ledger.
type CreditTransaction struct {
	ID        int     `json:"id"`
	Type      string  `json:"type"`
	ListingID *int    `json:"listing_id,omitempty"`
	Title     string  `json:"title"`
	Amount    float64 `json:"amount"`
	CreatedAt int64   `json:"created_at"`
}

// CreditTransactionsPage is one paginated page of PIK credit ledger entries.
type CreditTransactionsPage struct {
	SchemaVersion int                 `json:"schema_version"`
	Transactions  []CreditTransaction `json:"transactions"`
	Page          int                 `json:"page"`
	LastPage      int                 `json:"last_page"`
	PerPage       int                 `json:"per_page"`
	Total         int                 `json:"total"`
}
