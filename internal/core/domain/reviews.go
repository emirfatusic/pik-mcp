package domain

import (
	"fmt"
	"strings"
)

// ReviewAuthor identifies the user who left a review (dojam).
type ReviewAuthor struct {
	ID       int    `json:"id"`
	Username string `json:"username"`
	Type     string `json:"type,omitempty"`
}

// Review represents one seller or buyer review (dojam) on OLX.ba.
type Review struct {
	ID         int          `json:"id"`
	From       ReviewAuthor `json:"from"`
	Text       string       `json:"text"`
	FeedbackBy string       `json:"feedback_by,omitempty"`
	Type       string       `json:"type,omitempty"`
	Verified   bool         `json:"verified"`
	Ecommerce  bool         `json:"ecommerce,omitempty"`
	Rating     int          `json:"rating"`
	Reply      string       `json:"reply,omitempty"`
	RepliedAt  *int64       `json:"replied_at,omitempty"`
	CreatedAt  int64        `json:"created_at,omitempty"`
}

// ReviewSummary aggregates positive, neutral, negative, and verified review counts.
type ReviewSummary struct {
	Total    int `json:"total"`
	Positive int `json:"positive"`
	Neutral  int `json:"neutral"`
	Negative int `json:"negative"`
	Verified int `json:"verified"`
}

// UserReviewsPage is one paginated page of public reviews for a user.
type UserReviewsPage struct {
	Username     string        `json:"username"`
	RatingFilter string        `json:"rating_filter,omitempty"`
	Reviews      []Review      `json:"reviews"`
	Summary      ReviewSummary `json:"summary"`
	Page         int           `json:"page"`
	LastPage     int           `json:"last_page"`
	PerPage      int           `json:"per_page"`
}

// ParseReviewRating validates and normalizes a review rating filter.
func ParseReviewRating(raw string) (string, error) {
	v := strings.ToLower(strings.TrimSpace(raw))
	switch v {
	case "", "all":
		return "", nil
	case "positive", "neutral", "negative":
		return v, nil
	default:
		return "", fmt.Errorf("invalid review rating %q: must be 'all', 'positive', 'neutral', or 'negative'", raw)
	}
}
