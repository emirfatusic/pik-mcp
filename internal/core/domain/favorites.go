package domain

// FavoriteMutationResult summarizes a save/unsave or follow/unfollow action.
type FavoriteMutationResult struct {
	ListingID    int    `json:"listing_id,omitempty"`
	Username     string `json:"username,omitempty"`
	Saved        bool   `json:"saved"`
	Message      string `json:"message,omitempty"`
	SavedVersion string `json:"saved_version,omitempty"`
}

// SellerFeedbackSummary holds positive/neutral/negative/verified feedback counts.
type SellerFeedbackSummary struct {
	Positive int `json:"positive"`
	Neutral  int `json:"neutral"`
	Negative int `json:"negative"`
	Verified int `json:"verified"`
}

// FollowedSeller represents a saved/followed OLX.ba seller or shop.
type FollowedSeller struct {
	ID                  int                   `json:"id"`
	Type                string                `json:"type,omitempty"`
	Username            string                `json:"username"`
	Avatar              string                `json:"avatar,omitempty"`
	EmailVerified       bool                  `json:"email_verified,omitempty"`
	PhoneVerified       bool                  `json:"phone_verified,omitempty"`
	DeliveryEnabled     bool                  `json:"delivery_enabled,omitempty"`
	FastResponse        bool                  `json:"fast_response,omitempty"`
	AvgResponseTime     *int                  `json:"avg_response_time,omitempty"`
	AvgResponseTimeText string                `json:"avg_response_time_text,omitempty"`
	Feedbacks           SellerFeedbackSummary `json:"feedbacks"`
	CreatedAt           int64                 `json:"created_at,omitempty"`
	LastTimeActiveAt    int64                 `json:"last_time_active_at,omitempty"`
	ProfileURL          string                `json:"profile_url,omitempty"`
}

// FollowedSellersPage is one paginated page of followed sellers.
type FollowedSellersPage struct {
	Sellers  []FollowedSeller `json:"sellers"`
	Page     int              `json:"page"`
	LastPage int              `json:"last_page"`
	PerPage  int              `json:"per_page"`
	Total    int              `json:"total"`
}
