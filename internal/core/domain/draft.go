package domain

// ListingTitleMaxLength is the hard character limit enforced by PIK on listing titles.
const ListingTitleMaxLength = 65

// DraftValidationIssue describes one blocking error or non-blocking warning
// discovered during pre-flight listing draft validation.
type DraftValidationIssue struct {
	Field    string   `json:"field"`
	Code     string   `json:"code"`
	Severity string   `json:"severity"` // "error" | "warning"
	Message  string   `json:"message"`
	Hints    []string `json:"hints,omitempty"`
}

// DraftFeeInfo summarizes category posting fees discovered via GET /category/:id.
type DraftFeeInfo struct {
	IsPaid           bool    `json:"is_paid"`
	ListingFee       float64 `json:"listing_fee,omitempty"`
	BaseListingPrice float64 `json:"base_listing_price,omitempty"`
	EstimatedFee     float64 `json:"estimated_fee,omitempty"`
	Currency         string  `json:"currency,omitempty"`
}

// RequiredAttributeHint is a concise descriptor for a missing required category attribute.
type RequiredAttributeHint struct {
	ID        int      `json:"id"`
	Code      string   `json:"code"`
	Name      string   `json:"name"`
	Type      string   `json:"type,omitempty"`
	InputType string   `json:"input_type,omitempty"`
	Values    []string `json:"values,omitempty"`
}

// DraftValidationResult is the structured pre-flight report returned by
// ValidateListingDraft before submitting POST /listings.
type DraftValidationResult struct {
	SchemaVersion             int                     `json:"schema_version"`
	Valid                     bool                    `json:"valid"`
	CategoryID                int                     `json:"category_id,omitempty"`
	CategoryName              string                  `json:"category_name,omitempty"`
	TitleLength               int                     `json:"title_length"`
	TitleMaxLength            int                     `json:"title_max_length"`
	Fee                       DraftFeeInfo            `json:"fee"`
	RequiresConfirm           bool                    `json:"requires_confirm"`
	Errors                    []DraftValidationIssue  `json:"errors,omitempty"`
	Warnings                  []DraftValidationIssue  `json:"warnings,omitempty"`
	MissingRequiredAttributes []RequiredAttributeHint `json:"missing_required_attributes,omitempty"`
	ResolvedAttributes        []ListingAttributeInput `json:"resolved_attributes,omitempty"`
}
