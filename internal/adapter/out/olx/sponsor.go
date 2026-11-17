package olx

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/mustafaGlobal/pik-mcp/internal/core/domain"
)

// SponsorPrice implements port.OlxAccountGateway.
func (c *Client) SponsorPrice(ctx context.Context, listingID int, req domain.SponsorPriceRequest) (domain.SponsorPriceBreakdown, error) {
	if listingID <= 0 {
		return domain.SponsorPriceBreakdown{}, fmt.Errorf("listing id must be positive")
	}
	if err := req.Validate(); err != nil {
		return domain.SponsorPriceBreakdown{}, err
	}

	q := url.Values{}
	q.Set("type", strconv.Itoa(req.Type))
	q.Set("days", strconv.Itoa(req.Days))
	q.Set("refresh_every", strconv.Itoa(req.RefreshEvery))
	for _, loc := range req.Locations {
		if trimmed := strings.TrimSpace(loc); trimmed != "" {
			q.Add("locations[]", trimmed)
		}
	}

	endpoint := fmt.Sprintf("%s/listings/%d/sponsore/price?%s", c.baseURL(), listingID, q.Encode())
	body, err := c.doAuthed(ctx, http.MethodGet, endpoint, nil, true, true)
	if err != nil {
		return domain.SponsorPriceBreakdown{}, err
	}
	return decodeSponsorPrice(body)
}

// SponsorListing implements port.OlxWriteGateway.
func (c *Client) SponsorListing(ctx context.Context, id int, req domain.SponsorPriceRequest) (domain.ListingMutationResult, error) {
	if id <= 0 {
		return domain.ListingMutationResult{}, fmt.Errorf("listing id must be positive")
	}
	if err := req.Validate(); err != nil {
		return domain.ListingMutationResult{}, err
	}
	payload, err := json.Marshal(req)
	if err != nil {
		return domain.ListingMutationResult{}, fmt.Errorf("encode sponsor payload: %w", err)
	}
	return c.mutateListingEndpoint(ctx, http.MethodPost, id, "/sponsore", payload)
}

// SetDiscount implements port.OlxWriteGateway.
func (c *Client) SetDiscount(ctx context.Context, id int, req domain.DiscountRequest) (domain.ListingMutationResult, error) {
	if id <= 0 {
		return domain.ListingMutationResult{}, fmt.Errorf("listing id must be positive")
	}
	if err := req.Validate(); err != nil {
		return domain.ListingMutationResult{}, err
	}
	payload, err := json.Marshal(req)
	if err != nil {
		return domain.ListingMutationResult{}, fmt.Errorf("encode discount payload: %w", err)
	}
	return c.mutateListingEndpoint(ctx, http.MethodPost, id, "/discount", payload)
}

// FinishDiscount implements port.OlxWriteGateway.
func (c *Client) FinishDiscount(ctx context.Context, id int) (domain.ListingMutationResult, error) {
	return c.mutateListingEndpoint(ctx, http.MethodPost, id, "/discount/finish", nil)
}

func decodeSponsorPrice(body []byte) (domain.SponsorPriceBreakdown, error) {
	trimmed := bytes.TrimSpace(body)
	var raw map[string]any
	if err := json.Unmarshal(trimmed, &raw); err != nil {
		return domain.SponsorPriceBreakdown{}, fmt.Errorf("error decoding sponsor price JSON: %w", err)
	}
	payload := raw
	if inner, ok := raw["data"].(map[string]any); ok {
		payload = inner
	}
	b := domain.SponsorPriceBreakdown{
		Search:    floatFromAny(payload["search"]),
		Refresh:   floatFromAny(payload["refresh"]),
		Locations: floatFromAny(payload["locations"]),
		Extras:    floatFromAny(payload["extras"]),
		Total:     floatFromAny(payload["total"]),
		Currency:  "KM",
		Raw:       payload,
	}
	if b.Total == 0 {
		b.Total = b.Search + b.Refresh + b.Locations + b.Extras
	}
	return b, nil
}

func floatFromAny(v any) float64 {
	switch n := v.(type) {
	case float64:
		return n
	case int:
		return float64(n)
	case int64:
		return float64(n)
	case string:
		f, _ := strconv.ParseFloat(strings.TrimSpace(n), 64)
		return f
	default:
		return 0
	}
}
