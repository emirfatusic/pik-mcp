package domain

// CompareRow kind constants classify rows in a CompareDocument.
const (
	CompareKindCore      = "core"
	CompareKindDerived   = "derived"
	CompareKindAttribute = "attribute"
	CompareKindSeller    = "seller"
)

// CompareRow represents one aligned attribute or field across all compared listings.
type CompareRow struct {
	Key       string `json:"key"`                  // e.g. "price", "city", "attr:ram"
	Label     string `json:"label"`                // human-readable label
	Kind      string `json:"kind"`                 // "core" | "derived" | "attribute" | "seller"
	AllEqual  bool   `json:"all_equal"`            // true when all values match
	BestIndex *int   `json:"best_index,omitempty"` // index into Listings for numeric/ordinal winners
	Values    []any  `json:"values"`               // aligned 1:1 with CompareDocument.Listings
}

// CompareListingSummary is the column header summary for one compared listing.
type CompareListingSummary struct {
	ID             int     `json:"id"`
	Title          string  `json:"title"`
	URL            string  `json:"url"`
	Price          float64 `json:"price"`
	Currency       string  `json:"currency"`
	PriceConfirmed bool    `json:"price_confirmed"`
	PriceUpdatedAt *string `json:"price_updated_at,omitempty"`
	CategoryID     int     `json:"category_id"`
	City           string  `json:"city,omitempty"`
	SellerType     string  `json:"seller_type,omitempty"`
	Available      bool    `json:"available"`
	VerifiedActive bool    `json:"verified_active"`
	Status         string  `json:"status"`
	CreatedAt      *string `json:"created_at,omitempty"`
	UpdatedAt      *string `json:"updated_at,omitempty"`
	RefreshedAt    *string `json:"refreshed_at,omitempty"`
	FetchedAt      *string `json:"fetched_at,omitempty"`
}

// CompareDocument is the schema-v1 machine-readable side-by-side comparison matrix.
type CompareDocument struct {
	SchemaVersion   int                     `json:"schema_version"`
	GeneratedAt     string                  `json:"generated_at"`
	FetchedAt       string                  `json:"fetched_at,omitempty"`
	FromCache       *bool                   `json:"from_cache,omitempty"`
	SessionVerified bool                    `json:"session_verified"`
	Listings        []CompareListingSummary `json:"listings"`
	Rows            []CompareRow            `json:"rows"`
	Warnings        []string                `json:"warnings,omitempty"` // e.g. cross-category comparison, unavailable ad
}
