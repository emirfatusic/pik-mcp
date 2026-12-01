package pik

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/mustafaGlobal/pik-mcp/internal/core/domain"
)

type saveMutationResponseDTO struct {
	Message      string `json:"message"`
	Saved        bool   `json:"saved"`
	SavedVersion string `json:"saved_version"`
}

type followedSellerDTO struct {
	ID                  int    `json:"id"`
	Type                string `json:"type"`
	Username            string `json:"username"`
	Avatar              string `json:"avatar"`
	EmailVerified       bool   `json:"email_verified"`
	PhoneVerified       bool   `json:"phone_verified"`
	DeliveryEnabled     bool   `json:"delivery_enabled"`
	FastResponse        bool   `json:"fast_response"`
	AvgResponseTime     *int   `json:"avg_response_time"`
	AvgResponseTimeText string `json:"avg_response_time_text"`
	Feedbacks           struct {
		Positive int `json:"positive"`
		Neutral  int `json:"neutral"`
		Negative int `json:"negative"`
		Verified int `json:"verified"`
	} `json:"feedbacks"`
	CreatedAt        int64 `json:"created_at"`
	LastTimeActiveAt int64 `json:"last_time_active_at"`
}

func (s followedSellerDTO) toDomain() domain.FollowedSeller {
	profileURL := ""
	if strings.TrimSpace(s.Username) != "" {
		profileURL = "https://olx.ba/profil/" + url.PathEscape(s.Username) + "/aktivni"
	}
	return domain.FollowedSeller{
		ID:                  s.ID,
		Type:                s.Type,
		Username:            s.Username,
		Avatar:              s.Avatar,
		EmailVerified:       s.EmailVerified,
		PhoneVerified:       s.PhoneVerified,
		DeliveryEnabled:     s.DeliveryEnabled,
		FastResponse:        s.FastResponse,
		AvgResponseTime:     s.AvgResponseTime,
		AvgResponseTimeText: s.AvgResponseTimeText,
		Feedbacks: domain.SellerFeedbackSummary{
			Positive: s.Feedbacks.Positive,
			Neutral:  s.Feedbacks.Neutral,
			Negative: s.Feedbacks.Negative,
			Verified: s.Feedbacks.Verified,
		},
		CreatedAt:        s.CreatedAt,
		LastTimeActiveAt: s.LastTimeActiveAt,
		ProfileURL:       profileURL,
	}
}

type followedSellersResponseDTO struct {
	Data []followedSellerDTO `json:"data"`
	Meta struct {
		CurrentPage int `json:"current_page"`
		LastPage    int `json:"last_page"`
		PerPage     int `json:"per_page"`
		Total       int `json:"total"`
	} `json:"meta"`
}

// SavedListings implements port.PikFavoritesGateway.
func (c *Client) SavedListings(ctx context.Context, page int) (domain.SearchResult, error) {
	if page <= 0 {
		page = 1
	}
	endpoint := c.baseURL() + "/saved-listings?page=" + strconv.Itoa(page)
	body, err := c.doAuthed(ctx, http.MethodGet, endpoint, nil, true, true)
	if err != nil {
		return domain.SearchResult{}, err
	}
	var resp adListResponse
	if err := json.Unmarshal(body, &resp); err != nil {
		return domain.SearchResult{}, fmt.Errorf("error decoding saved listings JSON: %w", err)
	}
	for i := range resp.Data {
		resp.Data[i].Enrich()
	}
	currentPage := resp.Meta.CurrentPage
	if currentPage <= 0 {
		currentPage = page
	}
	lastPage := resp.Meta.LastPage
	if lastPage <= 0 {
		lastPage = currentPage
	}
	return domain.SearchResult{
		Ads: resp.Data,
		Meta: domain.SearchMeta{
			Total:       resp.Meta.Total,
			LastPage:    lastPage,
			CurrentPage: currentPage,
			PerPage:     resp.Meta.PerPage,
		},
	}, nil
}

// SaveListing implements port.PikFavoritesGateway.
func (c *Client) SaveListing(ctx context.Context, listingID int) (domain.FavoriteMutationResult, error) {
	if listingID <= 0 {
		return domain.FavoriteMutationResult{}, fmt.Errorf("listing_id must be positive")
	}
	endpoint := fmt.Sprintf("%s/listings/%d/save", c.baseURL(), listingID)
	body, err := c.doAuthed(ctx, http.MethodPost, endpoint, []byte("{}"), true, true)
	if err != nil {
		return domain.FavoriteMutationResult{}, err
	}
	res := decodeSaveMutation(body, listingID, "", true)
	c.invalidateFavoritesCache(listingID, "")
	return res, nil
}

// RemoveSavedListing implements port.PikFavoritesGateway.
func (c *Client) RemoveSavedListing(ctx context.Context, listingID int) (domain.FavoriteMutationResult, error) {
	if listingID <= 0 {
		return domain.FavoriteMutationResult{}, fmt.Errorf("listing_id must be positive")
	}
	endpoint := fmt.Sprintf("%s/listings/%d/delete-save", c.baseURL(), listingID)
	body, err := c.doAuthed(ctx, http.MethodPost, endpoint, []byte("{}"), true, true)
	if err != nil {
		return domain.FavoriteMutationResult{}, err
	}
	res := decodeSaveMutation(body, listingID, "", false)
	c.invalidateFavoritesCache(listingID, "")
	return res, nil
}

// FollowedSellers implements port.PikFavoritesGateway.
func (c *Client) FollowedSellers(ctx context.Context, page int) (domain.FollowedSellersPage, error) {
	if page <= 0 {
		page = 1
	}
	endpoint := c.baseURL() + "/saved-users?page=" + strconv.Itoa(page)
	body, err := c.doAuthed(ctx, http.MethodGet, endpoint, nil, true, true)
	if err != nil {
		return domain.FollowedSellersPage{}, err
	}
	var resp followedSellersResponseDTO
	if err := json.Unmarshal(body, &resp); err != nil {
		return domain.FollowedSellersPage{}, fmt.Errorf("error decoding followed sellers JSON: %w", err)
	}
	sellers := make([]domain.FollowedSeller, 0, len(resp.Data))
	for _, s := range resp.Data {
		sellers = append(sellers, s.toDomain())
	}
	currentPage := resp.Meta.CurrentPage
	if currentPage <= 0 {
		currentPage = page
	}
	lastPage := resp.Meta.LastPage
	if lastPage <= 0 {
		lastPage = currentPage
	}
	return domain.FollowedSellersPage{
		Sellers:  sellers,
		Page:     currentPage,
		LastPage: lastPage,
		PerPage:  resp.Meta.PerPage,
		Total:    resp.Meta.Total,
	}, nil
}

// FollowSeller implements port.PikFavoritesGateway.
func (c *Client) FollowSeller(ctx context.Context, usernameOrID string) (domain.FavoriteMutationResult, error) {
	target := strings.TrimPrefix(strings.TrimSpace(usernameOrID), "@")
	if target == "" {
		return domain.FavoriteMutationResult{}, fmt.Errorf("seller username or user ID is required")
	}
	endpoint := fmt.Sprintf("%s/users/%s/save", c.baseURL(), url.PathEscape(target))
	body, err := c.doAuthed(ctx, http.MethodPost, endpoint, []byte("{}"), true, true)
	if err != nil {
		return domain.FavoriteMutationResult{}, err
	}
	res := decodeSaveMutation(body, 0, target, true)
	c.invalidateFavoritesCache(0, target)
	return res, nil
}

// UnfollowSeller implements port.PikFavoritesGateway.
func (c *Client) UnfollowSeller(ctx context.Context, usernameOrID string) (domain.FavoriteMutationResult, error) {
	target := strings.TrimPrefix(strings.TrimSpace(usernameOrID), "@")
	if target == "" {
		return domain.FavoriteMutationResult{}, fmt.Errorf("seller username or user ID is required")
	}
	endpoint := fmt.Sprintf("%s/users/%s/delete-save", c.baseURL(), url.PathEscape(target))
	body, err := c.doAuthed(ctx, http.MethodPost, endpoint, []byte("{}"), true, true)
	if err != nil {
		return domain.FavoriteMutationResult{}, err
	}
	res := decodeSaveMutation(body, 0, target, false)
	c.invalidateFavoritesCache(0, target)
	return res, nil
}

func decodeSaveMutation(body []byte, listingID int, username string, defaultSaved bool) domain.FavoriteMutationResult {
	res := domain.FavoriteMutationResult{
		ListingID: listingID,
		Username:  username,
		Saved:     defaultSaved,
	}
	var dto saveMutationResponseDTO
	if err := json.Unmarshal(body, &dto); err == nil {
		res.Message = dto.Message
		res.Saved = dto.Saved
		res.SavedVersion = dto.SavedVersion
	}
	return res
}

func (c *Client) invalidateFavoritesCache(listingID int, username string) {
	if c.cache == nil {
		return
	}
	c.cache.deleteMatching("/saved-listings", "/saved-users", "/me/saved")
	if listingID > 0 {
		c.invalidateListingCache(listingID)
	}
	if username != "" {
		c.cache.deleteMatching("/users/" + url.PathEscape(username))
	}
}
