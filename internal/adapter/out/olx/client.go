package olx

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/mustafaGlobal/pik-mcp/internal/core/domain"
	"github.com/mustafaGlobal/pik-mcp/internal/core/port"
)

const baseURL = "https://olx.ba"

// Client is an outbound adapter implementing port.OlxGateway over the
// OLX.ba JSON API.
type Client struct {
	http *http.Client
}

// Compile-time check that the adapter satisfies the outbound port.
var _ port.OlxGateway = (*Client)(nil)

// NewClient creates an OLX API client with sane defaults.
func NewClient() *Client {
	return &Client{
		http: &http.Client{Timeout: 10 * time.Second},
	}
}

// SearchAds implements port.OlxGateway.
func (c *Client) SearchAds(ctx context.Context, q domain.SearchQuery) (domain.SearchResult, error) {
	var resp adListResponse
	if err := c.getJSON(ctx, buildSearchURL(q), &resp); err != nil {
		return domain.SearchResult{}, err
	}
	return domain.SearchResult{
		Ads: resp.Data,
		Meta: domain.SearchMeta{
			Total:       resp.Meta.Total,
			LastPage:    resp.Meta.LastPage,
			CurrentPage: resp.Meta.CurrentPage,
			PerPage:     resp.Meta.PerPage,
		},
	}, nil
}

// Categories implements port.OlxGateway.
func (c *Client) Categories(ctx context.Context) ([]domain.Category, error) {
	var resp categoryListResponse
	if err := c.getJSON(ctx, baseURL+"/api/categories?include_all=1", &resp); err != nil {
		return nil, err
	}
	return resp.Data, nil
}

// CategoryAttributes implements port.OlxGateway.
func (c *Client) CategoryAttributes(ctx context.Context, categoryID int) ([]domain.CategoryAttribute, error) {
	var resp attributeListResponse
	url := fmt.Sprintf("%s/api/categories/%d/attributes", baseURL, categoryID)
	if err := c.getJSON(ctx, url, &resp); err != nil {
		return nil, err
	}
	return resp.Data, nil
}

// Locations implements port.OlxGateway.
func (c *Client) Locations(ctx context.Context) ([]domain.Country, error) {
	var resp locationListResponse
	if err := c.getJSON(ctx, baseURL+"/api/country-states", &resp); err != nil {
		return nil, err
	}
	return resp.Data, nil
}

// Cities implements port.OlxGateway.
func (c *Client) Cities(ctx context.Context, cantonID int) ([]domain.City, error) {
	var resp cityListResponse
	url := fmt.Sprintf("%s/api/cantons/%d/cities", baseURL, cantonID)
	if err := c.getJSON(ctx, url, &resp); err != nil {
		return nil, err
	}
	return resp.Data, nil
}

// Brands implements port.OlxGateway.
func (c *Client) Brands(ctx context.Context, categoryID int) ([]domain.Brand, domain.BrandMeta, error) {
	var resp brandListResponse
	url := fmt.Sprintf("%s/api/categories/%d/brands", baseURL, categoryID)
	if err := c.getJSON(ctx, url, &resp); err != nil {
		return nil, domain.BrandMeta{}, err
	}
	return resp.Data, resp.Meta, nil
}

// Models implements port.OlxGateway.
func (c *Client) Models(ctx context.Context, categoryID, brandID int) ([]domain.Model, error) {
	var resp modelListResponse
	url := fmt.Sprintf("%s/api/categories/%d/brands/%d/models", baseURL, categoryID, brandID)
	if err := c.getJSON(ctx, url, &resp); err != nil {
		return nil, err
	}
	return resp.Data, nil
}

// getJSON performs a GET with OLX browser-mimicking headers, maps HTTP
// errors to sentinel errors, and decodes the response body into out.
func (c *Client) getJSON(ctx context.Context, url string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return fmt.Errorf("could not create request: %w", err)
	}

	req.Header.Set("accept", "application/json, text/plain, */*")
	req.Header.Set("accept-language", "en-US,en;q=0.9")
	req.Header.Set("priority", "u=1, i")
	req.Header.Set("sec-fetch-dest", "empty")
	req.Header.Set("sec-fetch-mode", "cors")
	req.Header.Set("sec-fetch-site", "same-origin")
	req.Header.Set("user-agent", "Mozilla/5.0 (Windows NT 11.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/138.0.0.0 Safari/537.36")
	req.Header.Set("x-xsrf-token", generateXSRFToken())

	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("error fetching data from OLX: %w", err)
	}
	defer resp.Body.Close()

	switch {
	case resp.StatusCode == http.StatusTooManyRequests:
		return ErrRateLimited
	case resp.StatusCode == http.StatusForbidden:
		return ErrBlocked
	case resp.StatusCode == http.StatusNotFound:
		return ErrNotFound
	case resp.StatusCode >= 500:
		return fmt.Errorf("%w: status %d", ErrServerError, resp.StatusCode)
	case resp.StatusCode != http.StatusOK:
		return fmt.Errorf("received non-200 status code: %d", resp.StatusCode)
	}

	if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
		return fmt.Errorf("error decoding JSON response: %w", err)
	}
	return nil
}
