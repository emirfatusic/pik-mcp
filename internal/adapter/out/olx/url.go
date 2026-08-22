package olx

import (
	"encoding/hex"
	"net/url"
	"strconv"

	"github.com/mustafaGlobal/pik-mcp/internal/core/domain"
)

// buildSearchURL maps a domain search query to the OLX.ba search API URL.
// Attribute filters are hex-encoded per the API's attr/attr_encoded scheme.
//
// Verified against the live API (2026-08): `order_by`/`order_direction` are
// ignored, so sorting uses sort_by/sort_order; `brand_id`/`model_id`/
// `canton_id`/`city_id` are also ignored — the plural forms below are the
// live ones.
func buildSearchURL(q domain.SearchQuery) string {
	perPage := q.PerPage
	if perPage <= 0 {
		perPage = domain.DefaultPerPage
	} else if perPage > domain.MaxPerPage {
		perPage = domain.MaxPerPage
	}

	v := url.Values{
		"per_page": {strconv.Itoa(perPage)},
	}

	if q.Keyword != "" {
		v.Set("q", q.Keyword)
	}
	if q.CategoryID != nil {
		v.Set("category_id", strconv.Itoa(*q.CategoryID))
	}
	if q.BrandID != nil {
		v.Set("brands", strconv.Itoa(*q.BrandID))
	}
	if q.ModelID != nil {
		v.Set("models", strconv.Itoa(*q.ModelID))
	}
	if q.PriceFrom != nil {
		v.Set("price_from", strconv.Itoa(*q.PriceFrom))
	}
	if q.PriceTo != nil {
		v.Set("price_to", strconv.Itoa(*q.PriceTo))
	}
	if q.CantonID != nil {
		v.Set("canton", strconv.Itoa(*q.CantonID))
	}
	if q.CityID != nil {
		v.Set("cities", strconv.Itoa(*q.CityID))
	}
	if q.State != "" {
		v.Set("state", q.State)
	}
	if q.ListingType != "" {
		v.Set("listing_type", q.ListingType)
	}
	if q.SortBy != "" {
		v.Set("sort_by", q.SortBy)
	}
	if q.SortOrder != "" {
		v.Set("sort_order", q.SortOrder)
	}
	if q.Attributes != "" {
		v.Set("attr", hex.EncodeToString([]byte(q.Attributes)))
		v.Set("attr_encoded", "1")
	}
	if q.Page > 1 {
		v.Set("page", strconv.Itoa(q.Page))
	}

	return baseURL + "/api/search?" + v.Encode()
}
