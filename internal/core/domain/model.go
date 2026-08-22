package domain

// Model represents a product model (e.g., car model).
type Model struct {
	ID     int     `json:"id"`
	Name   string   `json:"name"`
	Slug   string   `json:"slug"`
	Models []Model `json:"models,omitempty"` // nested sub-models (e.g. "Q Series" contains Q1, Q2, Q3)
}
