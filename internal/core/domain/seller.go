package domain

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// ListingState identifies an inventory state for an authenticated seller's listings.
type ListingState string

const (
	ListingStateActive   ListingState = "active"
	ListingStateFinished ListingState = "finished"
	ListingStateInactive ListingState = "inactive"
	ListingStateExpired  ListingState = "expired"
	ListingStateHidden   ListingState = "hidden"
)

var validListingStates = []ListingState{
	ListingStateActive,
	ListingStateFinished,
	ListingStateInactive,
	ListingStateExpired,
	ListingStateHidden,
}

// ParseListingState validates and normalises a seller inventory state (defaulting empty to active).
func ParseListingState(s string) (ListingState, error) {
	norm := strings.ToLower(strings.TrimSpace(s))
	if norm == "" {
		return ListingStateActive, nil
	}
	st := ListingState(norm)
	if slices.Contains(validListingStates, st) {
		return st, nil
	}
	return "", fmt.Errorf("invalid listing state %q (expected one of: active, finished, inactive, expired, hidden)", s)
}

// RefreshLimits summarizes the authenticated user's ad-bump quota from GET /listing/refresh/limits.
type RefreshLimits struct {
	FreeLimit    int `json:"free_limit"`
	FreeCount    int `json:"free_count"`
	PaidCount    int `json:"paid_count"`
	ListingCount int `json:"listing_count"`
}

// SegmentLimit describes the quota for one OLX listing segment.
type SegmentLimit struct {
	Limit     int `json:"limit"`
	Used      int `json:"used"`
	Remaining int `json:"remaining"`
}

// ListingLimits summarizes per-segment posting quotas from GET /listing-limits.
type ListingLimits struct {
	Cars       *SegmentLimit  `json:"cars,omitempty"`
	RealEstate *SegmentLimit  `json:"real_estate,omitempty"`
	Other      *SegmentLimit  `json:"other,omitempty"`
	Raw        map[string]any `json:"raw,omitempty"`
}

// ListingAttributeInput is one validated {id, value} attribute pair for POST/PUT /listings.
type ListingAttributeInput struct {
	ID    int `json:"id"`
	Value any `json:"value"`
}

// ListingWriteInput holds the payload fields for creating or updating a listing.
type ListingWriteInput struct {
	Title            string                  `json:"title,omitempty"`
	Description      string                  `json:"description,omitempty"`
	ShortDescription string                  `json:"short_description,omitempty"`
	CategoryID       *int                    `json:"category_id,omitempty"`
	BrandID          *int                    `json:"brand_id,omitempty"`
	ModelID          *int                    `json:"model_id,omitempty"`
	Price            *float64                `json:"price,omitempty"`
	PriceByAgreement *bool                   `json:"price_by_agreement,omitempty"`
	ShowPrice        *bool                   `json:"show_price,omitempty"`
	ListingType      string                  `json:"listing_type,omitempty"`
	State            string                  `json:"state,omitempty"`
	CityID           *int                    `json:"city_id,omitempty"`
	CantonID         *int                    `json:"canton_id,omitempty"`
	CountryID        *int                    `json:"country_id,omitempty"`
	Address          string                  `json:"address,omitempty"`
	Available        *bool                   `json:"available,omitempty"`
	Quantity         *int                    `json:"quantity,omitempty"`
	SkuNumber        string                  `json:"sku_number,omitempty"`
	Shipping         string                  `json:"shipping,omitempty"`
	FreeDelivery     *bool                   `json:"free_delivery,omitempty"`
	Attributes       []ListingAttributeInput `json:"attributes,omitempty"`
	Extra            map[string]any          `json:"extra,omitempty"`
}

// ValidateCreate checks required fields and enum values before calling POST /listings.
func (in ListingWriteInput) ValidateCreate() error {
	if strings.TrimSpace(in.Title) == "" {
		return fmt.Errorf("title is required when creating a listing")
	}
	if in.CategoryID == nil || *in.CategoryID <= 0 {
		return fmt.Errorf("category_id must be a positive category ID when creating a listing")
	}
	return in.validateCommon()
}

// ValidateUpdate checks that at least one field is provided and enums are valid.
func (in ListingWriteInput) ValidateUpdate() error {
	if in.isEmpty() {
		return fmt.Errorf("at least one field must be provided when updating a listing")
	}
	return in.validateCommon()
}

func (in ListingWriteInput) isEmpty() bool {
	return strings.TrimSpace(in.Title) == "" &&
		strings.TrimSpace(in.Description) == "" &&
		strings.TrimSpace(in.ShortDescription) == "" &&
		in.CategoryID == nil &&
		in.BrandID == nil &&
		in.ModelID == nil &&
		in.Price == nil &&
		in.PriceByAgreement == nil &&
		in.ShowPrice == nil &&
		strings.TrimSpace(in.ListingType) == "" &&
		strings.TrimSpace(in.State) == "" &&
		in.CityID == nil &&
		in.CantonID == nil &&
		in.CountryID == nil &&
		strings.TrimSpace(in.Address) == "" &&
		in.Available == nil &&
		in.Quantity == nil &&
		strings.TrimSpace(in.SkuNumber) == "" &&
		strings.TrimSpace(in.Shipping) == "" &&
		in.FreeDelivery == nil &&
		len(in.Attributes) == 0 &&
		len(in.Extra) == 0
}

func (in ListingWriteInput) validateCommon() error {
	if in.ListingType != "" {
		switch strings.ToLower(strings.TrimSpace(in.ListingType)) {
		case ListingTypeSell, ListingTypeBuy, ListingTypeRent:
		default:
			return fmt.Errorf("invalid listing_type %q (expected sell, buy, or rent)", in.ListingType)
		}
	}
	if in.State != "" {
		switch strings.ToLower(strings.TrimSpace(in.State)) {
		case StateNew, StateUsed:
		default:
			return fmt.Errorf("invalid state %q (expected new or used)", in.State)
		}
	}
	if in.Price != nil && *in.Price < 0 {
		return fmt.Errorf("price cannot be negative")
	}
	if in.Quantity != nil && *in.Quantity < 0 {
		return fmt.Errorf("quantity cannot be negative")
	}
	for _, attr := range in.Attributes {
		if attr.ID <= 0 {
			return fmt.Errorf("attribute id must be positive, got %d", attr.ID)
		}
	}
	return nil
}

// DraftAutoPublishWarning documents the OLX.ba API quirk on PUT /listings/:id.
const DraftAutoPublishWarning = "Note: on OLX.ba, the first PUT /listings/:id on a DRAFT listing automatically publishes it to active."

// ListingMutationResult summarizes the result of a listing lifecycle or metadata write.
type ListingMutationResult struct {
	ID      int            `json:"id,omitempty"`
	Status  string         `json:"status,omitempty"`
	Message string         `json:"message,omitempty"`
	Warning string         `json:"warning,omitempty"`
	URL     string         `json:"url,omitempty"`
	Listing *ListingDetail `json:"listing,omitempty"`
	Raw     map[string]any `json:"raw,omitempty"`
}

// ImageUploadResult summarizes POST /listings/:id/image-upload.
type ImageUploadResult struct {
	ListingID int            `json:"listing_id"`
	Uploaded  int            `json:"uploaded"`
	Images    []string       `json:"images,omitempty"`
	Message   string         `json:"message,omitempty"`
	Raw       map[string]any `json:"raw,omitempty"`
}

// SponsorPriceRequest configures a sponsorship price check or purchase.
type SponsorPriceRequest struct {
	Type         int      `json:"type"`
	Days         int      `json:"days"`
	RefreshEvery int      `json:"refresh_every"`
	Locations    []string `json:"locations,omitempty"`
}

var (
	validSponsorTypes   = []int{0, 1, 2}
	validSponsorDays    = []int{1, 2, 3, 5, 7, 14, 21, 30}
	validSponsorRefresh = []int{0, 3, 6, 8, 24}
)

// Validate checks sponsorship type, days, refresh_every, and locations.
func (r SponsorPriceRequest) Validate() error {
	if !slices.Contains(validSponsorTypes, r.Type) {
		return fmt.Errorf("invalid sponsorship type %d (expected 0, 1, or 2)", r.Type)
	}
	if !slices.Contains(validSponsorDays, r.Days) {
		return fmt.Errorf("invalid sponsorship days %d (expected one of: 1, 2, 3, 5, 7, 14, 21, 30)", r.Days)
	}
	if !slices.Contains(validSponsorRefresh, r.RefreshEvery) {
		return fmt.Errorf("invalid refresh_every %d (expected one of: 0, 3, 6, 8, 24)", r.RefreshEvery)
	}
	for _, loc := range r.Locations {
		if strings.TrimSpace(loc) == "" {
			return fmt.Errorf("sponsorship location cannot be empty")
		}
	}
	return nil
}

// SponsorPriceBreakdown holds the dry-run credit cost from GET /listings/:id/sponsore/price.
type SponsorPriceBreakdown struct {
	Search    float64        `json:"search"`
	Refresh   float64        `json:"refresh"`
	Locations float64        `json:"locations"`
	Extras    float64        `json:"extras"`
	Total     float64        `json:"total"`
	Currency  string         `json:"currency,omitempty"`
	Raw       map[string]any `json:"raw,omitempty"`
}

// DiscountRequest configures POST /listings/:id/discount.
// Price is the new final discounted price in KM (not the discount delta).
type DiscountRequest struct {
	Price float64 `json:"price"`
	Days  int     `json:"days"`
}

// Validate checks that price is positive and days is 3, 7, or 30.
func (r DiscountRequest) Validate() error {
	if r.Price <= 0 {
		return fmt.Errorf("discount price must be greater than 0 (it is the new final price in KM)")
	}
	if r.Days != 3 && r.Days != 7 && r.Days != 30 {
		return fmt.Errorf("invalid discount days %d (expected 3, 7, or 30)", r.Days)
	}
	return nil
}

// ResolveWriteAttributes converts CODE:VALUE (or ID:VALUE) specs into validated
// {id, value} pairs using the category's AttributeSet.
func ResolveWriteAttributes(set AttributeSet, specs []string) ([]ListingAttributeInput, error) {
	items := SplitAttributeSpecs(specs)
	if len(items) == 0 {
		return nil, nil
	}
	out := make([]ListingAttributeInput, 0, len(items))
	for _, spec := range items {
		code, rawVal, ok := splitCodeValue(spec)
		if !ok {
			return nil, &SpecError{Spec: spec, Message: "expected CODE:VALUE"}
		}
		desc, found := set.Find(code)
		if !found {
			return nil, &SpecError{
				Spec:    spec,
				Message: fmt.Sprintf("unknown attribute %q for category %d", code, set.CategoryID),
				Hints:   suggestDescriptorCodes(set, code),
			}
		}
		val, err := parseWriteAttributeValue(desc, rawVal, spec)
		if err != nil {
			return nil, err
		}
		out = append(out, ListingAttributeInput{ID: desc.ID, Value: val})
	}
	return out, nil
}

// ParseNumericWriteAttributes parses ID:VALUE specs when category metadata is
// unavailable (for example, partial updates without category_id).
func ParseNumericWriteAttributes(specs []string) ([]ListingAttributeInput, error) {
	items := SplitAttributeSpecs(specs)
	if len(items) == 0 {
		return nil, nil
	}
	out := make([]ListingAttributeInput, 0, len(items))
	for _, spec := range items {
		code, rawVal, ok := splitCodeValue(spec)
		if !ok {
			return nil, &SpecError{Spec: spec, Message: "expected ID:VALUE"}
		}
		id, err := strconv.Atoi(strings.TrimSpace(code))
		if err != nil || id <= 0 {
			return nil, fmt.Errorf("attribute %q requires category_id to resolve code %q (or pass numeric attribute ID like 123:%s)", spec, code, rawVal)
		}
		out = append(out, ListingAttributeInput{ID: id, Value: coerceScalarValue(rawVal)})
	}
	return out, nil
}

func splitCodeValue(spec string) (string, string, bool) {
	idx := strings.IndexAny(spec, ":=")
	if idx <= 0 {
		return "", "", false
	}
	key := strings.TrimSpace(spec[:idx])
	val := strings.TrimSpace(spec[idx+1:])
	if key == "" || val == "" {
		return "", "", false
	}
	return key, val, true
}

func parseWriteAttributeValue(desc AttributeDescriptor, rawVal, spec string) (any, error) {
	if desc.Type == "bool" || desc.InputType == "checkbox" {
		switch strings.ToLower(strings.TrimSpace(rawVal)) {
		case "true", "1", "yes", "da":
			return true, nil
		case "false", "0", "no", "ne":
			return false, nil
		default:
			return nil, &SpecError{Spec: spec, Message: fmt.Sprintf("attribute %q expects boolean true/false", desc.Code)}
		}
	}
	if len(desc.Values) > 0 {
		want := NormaliseText(rawVal)
		for _, opt := range desc.Values {
			if NormaliseText(opt) == want {
				return opt, nil
			}
		}
		return nil, &SpecError{
			Spec:    spec,
			Message: fmt.Sprintf("invalid value %q for %s (accepted: %s)", rawVal, desc.Code, strings.Join(desc.Values, ", ")),
		}
	}
	if desc.Type == "number" {
		f, err := strconv.ParseFloat(strings.ReplaceAll(strings.TrimSpace(rawVal), ",", "."), 64)
		if err != nil {
			return nil, &SpecError{Spec: spec, Message: fmt.Sprintf("attribute %q expects a numeric value", desc.Code)}
		}
		if desc.Min != nil && f < *desc.Min {
			return nil, &SpecError{Spec: spec, Message: fmt.Sprintf("value %s for %s is below minimum %s", rawVal, desc.Code, formatNum(*desc.Min))}
		}
		if desc.Max != nil && f > *desc.Max {
			return nil, &SpecError{Spec: spec, Message: fmt.Sprintf("value %s for %s exceeds maximum %s", rawVal, desc.Code, formatNum(*desc.Max))}
		}
		if f == float64(int64(f)) {
			return int64(f), nil
		}
		return f, nil
	}
	return rawVal, nil
}

func coerceScalarValue(raw string) any {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "true":
		return true
	case "false":
		return false
	}
	if i, err := strconv.ParseInt(strings.TrimSpace(raw), 10, 64); err == nil {
		return i
	}
	if f, err := strconv.ParseFloat(strings.ReplaceAll(strings.TrimSpace(raw), ",", "."), 64); err == nil {
		return f
	}
	return raw
}

func suggestDescriptorCodes(set AttributeSet, want string) []string {
	nw := NormaliseText(want)
	var hints []string
	for _, d := range set.Descriptors {
		if strings.Contains(NormaliseText(d.Code), nw) || strings.Contains(NormaliseText(d.Name), nw) {
			hints = append(hints, d.Code)
			if len(hints) >= 5 {
				break
			}
		}
	}
	return hints
}
