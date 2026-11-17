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

// MyListings implements port.OlxAccountGateway.
func (c *Client) MyListings(ctx context.Context, state domain.ListingState, page int) (domain.SearchResult, error) {
	parsedState, err := domain.ParseListingState(string(state))
	if err != nil {
		return domain.SearchResult{}, err
	}
	if page <= 0 {
		page = 1
	}

	me, err := c.meWithOptions(ctx, true)
	if err != nil {
		return domain.SearchResult{}, err
	}

	var endpoint string
	if parsedState == domain.ListingStateActive {
		if strings.TrimSpace(me.Username) != "" {
			endpoint = fmt.Sprintf("%s/users/%s/listings", c.baseURL(), url.PathEscape(me.Username))
		} else {
			endpoint = fmt.Sprintf("%s/users/%d/listings", c.baseURL(), me.ID)
		}
	} else {
		if me.ID <= 0 {
			return domain.SearchResult{}, fmt.Errorf("OLX /me response did not include user ID required for %s listings", parsedState)
		}
		endpoint = fmt.Sprintf("%s/users/%d/listings/%s", c.baseURL(), me.ID, parsedState)
	}
	if page > 1 {
		endpoint += "?page=" + strconv.Itoa(page)
	}

	body, err := c.doAuthed(ctx, http.MethodGet, endpoint, nil, true, true)
	if err != nil {
		return domain.SearchResult{}, err
	}
	var resp adListResponse
	if err := json.Unmarshal(body, &resp); err != nil {
		return domain.SearchResult{}, fmt.Errorf("error decoding my listings JSON: %w", err)
	}
	for i := range resp.Data {
		resp.Data[i].Enrich()
		if resp.Data[i].SellerUsername == "" && me.Username != "" {
			resp.Data[i].SellerUsername = me.Username
		}
		if resp.Data[i].Status == "" {
			resp.Data[i].Status = string(parsedState)
		}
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

// ListingLimits implements port.OlxAccountGateway.
func (c *Client) ListingLimits(ctx context.Context) (domain.ListingLimits, error) {
	body, err := c.doAuthed(ctx, http.MethodGet, c.baseURL()+"/listing-limits", nil, true, true)
	if err != nil {
		return domain.ListingLimits{}, err
	}
	return decodeListingLimits(body)
}

// RefreshLimits implements port.OlxAccountGateway.
func (c *Client) RefreshLimits(ctx context.Context) (domain.RefreshLimits, error) {
	body, err := c.doAuthed(ctx, http.MethodGet, c.baseURL()+"/listing/refresh/limits", nil, true, true)
	if err != nil {
		return domain.RefreshLimits{}, err
	}
	trimmed := bytes.TrimSpace(body)
	var wrapped struct {
		Data *domain.RefreshLimits `json:"data"`
	}
	if err := json.Unmarshal(trimmed, &wrapped); err == nil && wrapped.Data != nil {
		return *wrapped.Data, nil
	}
	var out domain.RefreshLimits
	if err := json.Unmarshal(trimmed, &out); err != nil {
		return domain.RefreshLimits{}, fmt.Errorf("error decoding refresh limits JSON: %w", err)
	}
	return out, nil
}

// CreateListing implements port.OlxWriteGateway.
func (c *Client) CreateListing(ctx context.Context, input domain.ListingWriteInput) (domain.ListingMutationResult, error) {
	if err := input.ValidateCreate(); err != nil {
		return domain.ListingMutationResult{}, err
	}
	payload, err := encodeListingWriteInput(input)
	if err != nil {
		return domain.ListingMutationResult{}, err
	}
	body, err := c.doAuthed(ctx, http.MethodPost, c.baseURL()+"/listings", payload, true, true)
	if err != nil {
		return domain.ListingMutationResult{}, err
	}
	res, err := decodeMutationResult(0, body)
	if err != nil {
		return domain.ListingMutationResult{}, err
	}
	c.invalidateListingCache(res.ID)
	return res, nil
}

// UpdateListing implements port.OlxWriteGateway.
func (c *Client) UpdateListing(ctx context.Context, id int, input domain.ListingWriteInput) (domain.ListingMutationResult, error) {
	if id <= 0 {
		return domain.ListingMutationResult{}, fmt.Errorf("listing id must be positive")
	}
	if err := input.ValidateUpdate(); err != nil {
		return domain.ListingMutationResult{}, err
	}
	payload, err := encodeListingWriteInput(input)
	if err != nil {
		return domain.ListingMutationResult{}, err
	}
	res, err := c.mutateListingEndpoint(ctx, http.MethodPut, id, "", payload)
	if err != nil {
		return domain.ListingMutationResult{}, err
	}
	res.Warning = domain.DraftAutoPublishWarning
	return res, nil
}

// PublishListing implements port.OlxWriteGateway.
func (c *Client) PublishListing(ctx context.Context, id int) (domain.ListingMutationResult, error) {
	return c.mutateListingEndpoint(ctx, http.MethodPost, id, "/publish", nil)
}

// DeleteListing implements port.OlxWriteGateway.
func (c *Client) DeleteListing(ctx context.Context, id int) (domain.ListingMutationResult, error) {
	return c.mutateListingEndpoint(ctx, http.MethodDelete, id, "", nil)
}

// FinishListing implements port.OlxWriteGateway.
func (c *Client) FinishListing(ctx context.Context, id int) (domain.ListingMutationResult, error) {
	return c.mutateListingEndpoint(ctx, http.MethodPost, id, "/finish", nil)
}

// HideListing implements port.OlxWriteGateway.
func (c *Client) HideListing(ctx context.Context, id int) (domain.ListingMutationResult, error) {
	return c.mutateListingEndpoint(ctx, http.MethodPost, id, "/hide", nil)
}

// UnhideListing implements port.OlxWriteGateway.
func (c *Client) UnhideListing(ctx context.Context, id int) (domain.ListingMutationResult, error) {
	return c.mutateListingEndpoint(ctx, http.MethodPost, id, "/unhide", nil)
}

// RefreshListing implements port.OlxWriteGateway.
func (c *Client) RefreshListing(ctx context.Context, id int) (domain.ListingMutationResult, error) {
	return c.mutateListingEndpoint(ctx, http.MethodPut, id, "/refresh", nil)
}

func (c *Client) mutateListingEndpoint(ctx context.Context, method string, id int, suffix string, payload []byte) (domain.ListingMutationResult, error) {
	if id <= 0 {
		return domain.ListingMutationResult{}, fmt.Errorf("listing id must be positive")
	}
	endpoint := fmt.Sprintf("%s/listings/%d%s", c.baseURL(), id, suffix)
	body, err := c.doAuthed(ctx, method, endpoint, payload, true, true)
	if err != nil {
		return domain.ListingMutationResult{}, err
	}
	res, err := decodeMutationResult(id, body)
	if err != nil {
		return domain.ListingMutationResult{}, err
	}
	c.invalidateListingCache(id)
	return res, nil
}

func encodeListingWriteInput(input domain.ListingWriteInput) ([]byte, error) {
	// Marshal typed fields first, then merge any Extra overrides.
	extra := input.Extra
	input.Extra = nil
	base, err := json.Marshal(input)
	if err != nil {
		return nil, fmt.Errorf("encode listing payload: %w", err)
	}
	if len(extra) == 0 {
		return base, nil
	}
	var merged map[string]any
	if err := json.Unmarshal(base, &merged); err != nil {
		return nil, fmt.Errorf("encode listing payload: %w", err)
	}
	for k, v := range extra {
		merged[k] = v
	}
	return json.Marshal(merged)
}

func decodeMutationResult(fallbackID int, body []byte) (domain.ListingMutationResult, error) {
	res := domain.ListingMutationResult{ID: fallbackID}
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) == 0 {
		if fallbackID > 0 {
			res.URL = fmt.Sprintf("https://olx.ba/artikal/%d", fallbackID)
		}
		return res, nil
	}

	var raw map[string]any
	if err := json.Unmarshal(trimmed, &raw); err != nil {
		return domain.ListingMutationResult{}, fmt.Errorf("error decoding OLX response JSON: %w", err)
	}

	payload := raw
	if inner, ok := raw["data"].(map[string]any); ok {
		payload = inner
	} else if inner, ok := raw["listing"].(map[string]any); ok {
		payload = inner
	}

	if id := intFromAny(payload["id"]); id > 0 {
		res.ID = id
	} else if id := intFromAny(raw["id"]); id > 0 {
		res.ID = id
	}
	if st, ok := payload["status"].(string); ok && st != "" {
		res.Status = st
	} else if st, ok := raw["status"].(string); ok && st != "" {
		res.Status = st
	}
	if msg, ok := raw["message"].(string); ok && msg != "" {
		res.Message = msg
	} else if msg, ok := payload["message"].(string); ok && msg != "" {
		res.Message = msg
	}

	if res.ID > 0 {
		res.URL = fmt.Sprintf("https://olx.ba/artikal/%d", res.ID)
	}

	// Hydrate ListingDetail if the response object looks like a listing record.
	if _, hasTitle := payload["title"]; hasTitle {
		if encoded, err := json.Marshal(payload); err == nil {
			var detail domain.ListingDetail
			if json.Unmarshal(encoded, &detail) == nil && detail.ID > 0 {
				res.Listing = &detail
			}
		}
	}
	res.Raw = raw
	return res, nil
}

func decodeListingLimits(body []byte) (domain.ListingLimits, error) {
	trimmed := bytes.TrimSpace(body)
	var raw map[string]any
	if err := json.Unmarshal(trimmed, &raw); err != nil {
		return domain.ListingLimits{}, fmt.Errorf("error decoding listing limits JSON: %w", err)
	}
	payload := raw
	if inner, ok := raw["data"].(map[string]any); ok {
		payload = inner
	}
	out := domain.ListingLimits{
		Cars:       extractSegmentLimit(payload, "cars", "automobili"),
		RealEstate: extractSegmentLimit(payload, "real-estate", "real_estate", "realestate", "nekretnine"),
		Other:      extractSegmentLimit(payload, "other", "ostalo"),
		Raw:        payload,
	}
	return out, nil
}

func extractSegmentLimit(m map[string]any, keys ...string) *domain.SegmentLimit {
	for _, k := range keys {
		v, ok := m[k]
		if !ok || v == nil {
			continue
		}
		if sub, ok := v.(map[string]any); ok {
			limit := intFromAny(sub["limit"])
			used := intFromAny(sub["used"])
			if used == 0 {
				used = intFromAny(sub["count"])
			}
			rem := intFromAny(sub["remaining"])
			if rem == 0 && limit > used {
				rem = limit - used
			}
			return &domain.SegmentLimit{Limit: limit, Used: used, Remaining: rem}
		}
		if n := intFromAny(v); n >= 0 {
			return &domain.SegmentLimit{Limit: n, Remaining: n}
		}
	}
	return nil
}

func intFromAny(v any) int {
	switch n := v.(type) {
	case float64:
		return int(n)
	case int:
		return n
	case int64:
		return int(n)
	case string:
		i, _ := strconv.Atoi(strings.TrimSpace(n))
		return i
	default:
		return 0
	}
}
