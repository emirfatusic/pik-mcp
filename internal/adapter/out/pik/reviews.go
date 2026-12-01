package pik

import (
	"context"
	"fmt"
	"net/url"
	"strconv"
	"strings"

	"github.com/mustafaGlobal/pik-mcp/internal/core/domain"
)

type reviewDTO struct {
	ID   int `json:"id"`
	From struct {
		ID       int    `json:"id"`
		Username string `json:"username"`
		Type     string `json:"type"`
	} `json:"from"`
	Text       string  `json:"text"`
	FeedbackBy *string `json:"feedback_by"`
	Type       string  `json:"type"`
	Verified   bool    `json:"verified"`
	Ecommerce  bool    `json:"ecommerce"`
	Rating     int     `json:"rating"`
	Reply      *string `json:"reply"`
	RepliedAt  *int64  `json:"replied_at"`
	CreatedAt  int64   `json:"created_at"`
}

func (r reviewDTO) toDomain() domain.Review {
	feedbackBy := ""
	if r.FeedbackBy != nil {
		feedbackBy = *r.FeedbackBy
	}
	reply := ""
	if r.Reply != nil {
		reply = *r.Reply
	}
	return domain.Review{
		ID: r.ID,
		From: domain.ReviewAuthor{
			ID:       r.From.ID,
			Username: r.From.Username,
			Type:     r.From.Type,
		},
		Text:       r.Text,
		FeedbackBy: feedbackBy,
		Type:       r.Type,
		Verified:   r.Verified,
		Ecommerce:  r.Ecommerce,
		Rating:     r.Rating,
		Reply:      reply,
		RepliedAt:  r.RepliedAt,
		CreatedAt:  r.CreatedAt,
	}
}

type reviewsResponseDTO struct {
	Data []reviewDTO `json:"data"`
	Meta struct {
		CurrentPage int `json:"current_page"`
		LastPage    int `json:"last_page"`
		PerPage     int `json:"per_page"`
		Total       int `json:"total"`
		Positive    int `json:"positive"`
		Neutral     int `json:"neutral"`
		Negative    int `json:"negative"`
		Verified    int `json:"verified"`
	} `json:"meta"`
}

// UserReviews implements port.PikReviewsGateway.
// Uses c.getJSON so public profile reviews work unauthenticated and respect response caching.
func (c *Client) UserReviews(ctx context.Context, username string, rating string, page int) (domain.UserReviewsPage, error) {
	user := strings.TrimPrefix(strings.TrimSpace(username), "@")
	if user == "" {
		return domain.UserReviewsPage{}, fmt.Errorf("username is required")
	}
	parsedRating, err := domain.ParseReviewRating(rating)
	if err != nil {
		return domain.UserReviewsPage{}, err
	}
	if page <= 0 {
		page = 1
	}

	q := url.Values{"page": {strconv.Itoa(page)}}
	if parsedRating != "" {
		q.Set("rating", parsedRating)
	}
	endpoint := fmt.Sprintf("%s/users/%s/feedbacks?%s", c.baseURL(), url.PathEscape(user), q.Encode())

	var resp reviewsResponseDTO
	if err := c.getJSON(ctx, endpoint, &resp); err != nil {
		return domain.UserReviewsPage{}, err
	}

	reviews := make([]domain.Review, 0, len(resp.Data))
	for _, item := range resp.Data {
		reviews = append(reviews, item.toDomain())
	}

	currentPage := resp.Meta.CurrentPage
	if currentPage <= 0 {
		currentPage = page
	}
	lastPage := resp.Meta.LastPage
	if lastPage <= 0 {
		lastPage = currentPage
	}

	return domain.UserReviewsPage{
		Username:     user,
		RatingFilter: parsedRating,
		Reviews:      reviews,
		Summary: domain.ReviewSummary{
			Total:    resp.Meta.Total,
			Positive: resp.Meta.Positive,
			Neutral:  resp.Meta.Neutral,
			Negative: resp.Meta.Negative,
			Verified: resp.Meta.Verified,
		},
		Page:     currentPage,
		LastPage: lastPage,
		PerPage:  resp.Meta.PerPage,
	}, nil
}
