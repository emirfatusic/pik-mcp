package domain

// Category represents a hierarchical category.
type Category struct {
	ID            int        `json:"id"`
	Name          string     `json:"name"`
	SubCategories []Category `json:"sub_categories"`
}

// CategoryAttribute represents a filterable attribute of a category.
type CategoryAttribute struct {
	ID          int      `json:"id"`
	Type        string   `json:"type"`
	Name        string   `json:"name"`
	InputType   string   `json:"input_type"`
	DisplayName string   `json:"display_name"`
	Options     []string `json:"options"`
	Required    bool     `json:"required"`
}
