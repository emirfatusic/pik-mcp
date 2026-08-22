package domain

// Brand represents a brand (e.g., car brand).
type Brand struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
	Slug string `json:"slug"`
}

// BrandMeta accompanies the brand list and tells the caller whether
// brand/model selection is required for the category.
type BrandMeta struct {
	BrandRequired bool `json:"brand_required"`
	ModelRequired bool `json:"model_required"`
	HasModels     bool `json:"has_models"`
}
