package olx

import (
	"encoding/json"

	"github.com/mustafaGlobal/pik-mcp/internal/core/domain"
)

// Wire shapes of the OLX.ba JSON API. Transport concerns stay in the
// adapter; the core only sees domain types.

type adListResponse struct {
	Data []domain.Ad `json:"data"`
	Meta struct {
		Total       int `json:"total"`
		LastPage    int `json:"last_page"`
		CurrentPage int `json:"current_page"`
		PerPage     int `json:"per_page"`
	} `json:"meta"`
}

type categoryListResponse struct {
	Data []domain.Category `json:"data"`
}

type categorySuggestResponse struct {
	Data []domain.CategorySuggestion `json:"data"`
}

type categoryDetailResponse struct {
	Data domain.CategoryDetail `json:"data"`
}

type rawDataResponse struct {
	Data json.RawMessage `json:"data"`
}

type attributeListResponse struct {
	Data []domain.CategoryAttribute `json:"data"`
}

type locationListResponse struct {
	Data []domain.Country `json:"data"`
}

type cityListResponse struct {
	Data []domain.City `json:"data"`
}

type brandListResponse struct {
	Data []domain.Brand   `json:"data"`
	Meta domain.BrandMeta `json:"meta"`
}

type modelListResponse struct {
	Data []domain.Model `json:"data"`
}
