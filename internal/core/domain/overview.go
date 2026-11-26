package domain

// AccountAlert represents one actionable seller health or quota alert.
type AccountAlert struct {
	Code     string `json:"code"`
	Severity string `json:"severity"` // "info" | "warning" | "urgent"
	Message  string `json:"message"`
}

// InventoryCounts summarizes a seller's listing counts across all PIK states.
type InventoryCounts struct {
	Active   int `json:"active"`
	Finished int `json:"finished"`
	Inactive int `json:"inactive"`
	Expired  int `json:"expired"`
	Hidden   int `json:"hidden"`
	Total    int `json:"total"`
}

// RefreshQuotaSummary enriches RefreshLimits with remaining count and utilization percentage.
type RefreshQuotaSummary struct {
	FreeLimit     int     `json:"free_limit"`
	FreeCount     int     `json:"free_count"`
	FreeRemaining int     `json:"free_remaining"`
	PaidCount     int     `json:"paid_count"`
	ListingCount  int     `json:"listing_count"`
	UsedPercent   float64 `json:"used_percent"`
}

// SegmentLimitSummary enriches a per-segment posting quota with utilization and status.
type SegmentLimitSummary struct {
	Segment     string  `json:"segment"`
	Limit       int     `json:"limit"`
	Used        int     `json:"used"`
	Remaining   int     `json:"remaining"`
	UsedPercent float64 `json:"used_percent"`
	Status      string  `json:"status"` // "ok" | "warning" | "full"
}

// AccountOverview is a compact aggregated seller dashboard combining account
// identity, credit balance, inventory counts, quotas, and actionable alerts.
type AccountOverview struct {
	SchemaVersion int                   `json:"schema_version"`
	Account       UserProfile           `json:"account"`
	Inventory     InventoryCounts       `json:"inventory"`
	Refresh       *RefreshQuotaSummary  `json:"refresh,omitempty"`
	ListingLimits []SegmentLimitSummary `json:"listing_limits,omitempty"`
	Alerts        []AccountAlert        `json:"alerts,omitempty"`
	PartialErrors []string              `json:"partial_errors,omitempty"`
}
