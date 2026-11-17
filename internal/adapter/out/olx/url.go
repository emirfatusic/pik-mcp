package olx

import (
	"encoding/hex"
	"net/url"
	"strconv"
	"strings"

	"github.com/mustafaGlobal/pik-mcp/internal/core/domain"
	"github.com/mustafaGlobal/pik-mcp/internal/core/port"
)

// buildSearchURL maps a domain search query to the default OLX.ba search API URL.
func buildSearchURL(q domain.SearchQuery) string {
	return buildSearchURLWithBase(port.DefaultBaseURL(), q)
}

// buildSearchURLWithBase maps a domain search query to the OLX.ba search API URL
// rooted at base.
//
// Verified against the live API (2026-08): `order_by`/`order_direction` are
// ignored, so sorting uses sort_by/sort_order; `brand_id`/`model_id`/
// `canton_id`/`city_id` are also ignored — the plural forms below are the
// live ones. Multiple cantons are sent as repeated `canton` parameters;
// brands, models and cities accept comma-separated lists.
//
// Attribute filters use the site's own encoding: the hex form of
// "id(value):id(value)", e.g. 7(Benzin):2(2008-2013).
func buildSearchURLWithBase(base string, q domain.SearchQuery) string {
	base = strings.TrimRight(strings.TrimSpace(base), "/")
	if base == "" {
		base = port.DefaultOLXBaseURL
	}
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
	brands := appendIDs(q.BrandIDs, q.BrandID)
	if len(brands) > 0 {
		v.Set("brands", joinInts(brands))
	}
	models := appendIDs(q.ModelIDs, q.ModelID)
	if len(models) > 0 {
		v.Set("models", joinInts(models))
	}
	if q.PriceFrom != nil {
		v.Set("price_from", strconv.Itoa(*q.PriceFrom))
	}
	if q.PriceTo != nil {
		v.Set("price_to", strconv.Itoa(*q.PriceTo))
	}
	cantons := appendIDs(q.CantonIDs, q.CantonID)
	for _, c := range cantons {
		v.Add("canton", strconv.Itoa(c))
	}
	cities := appendIDs(q.CityIDs, q.CityID)
	if len(cities) > 0 {
		v.Set("cities", joinInts(cities))
	}
	if q.State != "" {
		v.Set("state", q.State)
	}
	if q.ListingType != "" {
		v.Set("listing_type", q.ListingType)
	}
	if q.SortBy != "" && q.SortBy != domain.SortByDistance {
		v.Set("sort_by", q.SortBy)
	}
	if q.SortOrder != "" {
		v.Set("sort_order", q.SortOrder)
	}
	switch {
	case len(q.ServerAttributes) > 0:
		v.Set("attr", hex.EncodeToString([]byte(q.EncodeServerAttributes())))
		v.Set("attr_encoded", "1")
	case q.Attributes != "":
		v.Set("attr", hex.EncodeToString([]byte(q.Attributes)))
		v.Set("attr_encoded", "1")
	}
	if q.Page > 1 {
		v.Set("page", strconv.Itoa(q.Page))
	}

	return base + "/search?" + v.Encode()
}

func appendIDs(ids []int, single *int) []int {
	out := append([]int(nil), ids...)
	if single != nil {
		out = append(out, *single)
	}
	return out
}

func joinInts(ids []int) string {
	parts := make([]string, len(ids))
	for i, id := range ids {
		parts[i] = strconv.Itoa(id)
	}
	return strings.Join(parts, ",")
}
