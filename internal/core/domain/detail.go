package domain

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Additional is the free-form part of a listing detail.
type Additional struct {
	Description string `json:"description"`
	CreatedAt   int64  `json:"created_at"`
	UpdatedAt   int64  `json:"updated_at"`
}

// Medal is a trust badge shown on a seller profile.
type Medal struct {
	Type  string `json:"type"`
	Text  string `json:"text"`
	Value any    `json:"value"`
	URL   string `json:"url"`
}

// User is the seller object of a listing detail.
type User struct {
	ID              int     `json:"id"`
	Type            string  `json:"type"`
	Username        string  `json:"username"`
	Avatar          string  `json:"avatar"`
	Medals          []Medal `json:"medals"`
	DeliveryEnabled bool    `json:"delivery_enabled"`
	PhoneVerified   bool    `json:"phone_verified"`
	AvgResponseTime int     `json:"avg_response_time"`
	Location        *City   `json:"location"`
}

// Ref is an id/name/slug reference used for category, brand and model.
type Ref struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
	Slug string `json:"slug,omitempty"`
}

// PriceChange records one historical price point emitted by PIK in
// ListingDetail.price_history.
type PriceChange struct {
	Price     float64 `json:"price"`
	CreatedAt int64   `json:"created_at"`
}

// ListingDetail is the wire shape of GET /api/listings/{id}. The core keeps
// it as a transport-friendly struct; DetailDocument (schema.go) is the stable
// machine output.
type ListingDetail struct {
	ID               int        `json:"id"`
	Type             string     `json:"type"`
	Views            int        `json:"views"`
	Title            string     `json:"title"`
	Slug             string     `json:"slug"`
	ShortDescription string     `json:"short_description"`
	Additional       Additional `json:"additional"`
	User             User       `json:"user"`

	ShowPrice             bool            `json:"show_price"`
	Price                 float64         `json:"price"`
	DisplayPrice          string          `json:"display_price"`
	RegularPrice          *float64        `json:"regular_price"`
	PriceChanges          []PriceChange   `json:"price_history"`
	HasDiscount           bool            `json:"has_discount"`
	HasListingDiscount    bool            `json:"has_listing_discount"`
	ListingDiscountEndsAt json.RawMessage `json:"listing_discount_ends_at"`
	ListingDiscountPrice  *float64        `json:"listing_discount_price"`
	HasEcommerceDiscount  bool            `json:"has_ecommerce_discount"`
	PriceByAgreement      bool            `json:"price_by_agreement"`

	ListingType  string `json:"listing_type"`
	Visible      bool   `json:"visible"`
	Quantity     int    `json:"quantity"`
	Status       string `json:"status"`
	Available    bool   `json:"available"`
	State        string `json:"state"`
	Shipping     string `json:"shipping"`
	FreeDelivery bool   `json:"free_delivery"`

	Attributes []Attribute `json:"attributes"`
	ModelID    int         `json:"model_id"`
	CategoryID int         `json:"category_id"`
	Images     []string    `json:"images"`
	Cities     []City      `json:"cities"`
	Category   Ref         `json:"category"`
	Brand      Ref         `json:"brand"`
	Model      Ref         `json:"model"`
	Date       int64       `json:"date"`
	CreatedAt  int64       `json:"created_at"`
	SkuNumber  string      `json:"sku_number"`
	DistanceKM *float64    `json:"-"`
}

// URL returns the public article URL.
func (d ListingDetail) URL() string {
	return fmt.Sprintf("https://olx.ba/artikal/%d", d.ID)
}

// IsAvailable reports whether the listing is effectively available, treating
// status="active" as available regardless of PIK's raw Available flag and
// returning false whenever Status is non-empty and not "active" (e.g.
// inactive, finished, expired, hidden, sold, reserved).
func (d ListingDetail) IsAvailable() bool {
	catID := d.CategoryID
	if catID == 0 {
		catID = d.Category.ID
	}
	return IsEffectivelyAvailable(catID, d.Available, d.Status)
}

// HasDelivery reports whether the listing or its seller has delivery enabled.
func (d ListingDetail) HasDelivery() bool {
	if d.FreeDelivery || d.User.DeliveryEnabled {
		return true
	}
	s := strings.TrimSpace(d.Shipping)
	if s == "" || s == "0" || strings.EqualFold(s, "none") || strings.EqualFold(s, "no") || strings.EqualFold(s, "false") || strings.EqualFold(s, "no_shipping") {
		return false
	}
	return true
}

// Sources reported by PriceUpdatedAtSource.
const (
	PriceUpdatedFromHistory   = "price_history"
	PriceUpdatedFromCreatedAt = "created_at_fallback"
)

// PriceUpdatedAt returns the latest known price-change timestamp; see
// PriceUpdatedAtSource.
func (d ListingDetail) PriceUpdatedAt() int64 {
	ts, _ := d.PriceUpdatedAtSource()
	return ts
}

// PriceUpdatedAtSource returns when the price last changed and where that time
// came from: the newest price_history entry, else the listing's creation time
// (labelled as a fallback). Edit and bump times are never used — an edit to
// photos or text says nothing about the price.
func (d ListingDetail) PriceUpdatedAtSource() (int64, string) {
	var best int64
	for _, ch := range d.PriceChanges {
		if ch.CreatedAt > best {
			best = ch.CreatedAt
		}
	}
	if best > 0 {
		return best, PriceUpdatedFromHistory
	}
	if d.CreatedAt > 0 {
		return d.CreatedAt, PriceUpdatedFromCreatedAt
	}
	if d.Additional.CreatedAt > 0 {
		return d.Additional.CreatedAt, PriceUpdatedFromCreatedAt
	}
	return 0, ""
}

// MainCity returns the first city attached to the listing, if any.
func (d ListingDetail) MainCity() *City {
	if len(d.Cities) == 0 {
		return nil
	}
	return &d.Cities[0]
}

// ApplyAttributeSet enriches attribute types using the category's descriptor set.
// PIK listing detail responses often report "type": "string" even for checkbox
// booleans (emitted as "1"/"0" or "true"/"false") and numeric fields; applying
// the category descriptor set lets TriStateAttributes normalize them uniformly.
func (d *ListingDetail) ApplyAttributeSet(set AttributeSet) {
	if d == nil || len(d.Attributes) == 0 || len(set.Descriptors) == 0 {
		return
	}
	for i := range d.Attributes {
		a := &d.Attributes[i]
		var desc AttributeDescriptor
		var ok bool
		if a.Code != "" {
			desc, ok = set.Find(a.Code)
		}
		if !ok && a.ID > 0 {
			desc, ok = set.Find(strconv.Itoa(a.ID))
		}
		if !ok && a.Name != "" {
			desc, ok = set.Find(a.Name)
		}
		if !ok {
			continue
		}
		switch {
		case desc.Type == "bool" || desc.InputType == "checkbox":
			a.Type = "bool"
		case desc.Type == "number":
			a.Type = "number"
		}
	}
}

// TriStateAttributes maps attr_code to true/false/null for booleans and to
// numbers/strings for everything else.
//
// The API writes "false" for undeclared equipment booleans. That means "the
// seller did not declare it", not "the car does not have it", so false is
// emitted as nil. Explicit true stays true.
func (d ListingDetail) TriStateAttributes() map[string]any {
	out := make(map[string]any, len(d.Attributes))
	for _, a := range d.Attributes {
		key := a.Code
		if key == "" {
			key = NormaliseText(a.Name)
		}
		out[key] = triStateValue(a)
	}
	return out
}

func triStateValue(a Attribute) any {
	isBool := a.Type == "bool" || a.Type == "checkbox"
	switch v := a.Value.(type) {
	case bool:
		if v {
			return true
		}
		return nil
	case string:
		s := strings.TrimSpace(v)
		ls := strings.ToLower(s)
		switch ls {
		case "true":
			return true
		case "false", "":
			return nil
		case "1", "da":
			if isBool {
				return true
			}
		case "0", "ne":
			if isBool {
				return nil
			}
		}
		if a.Type == "number" {
			if f, err := strconv.ParseFloat(strings.ReplaceAll(s, ",", "."), 64); err == nil {
				return f
			}
		}
		return s
	case float64:
		if isBool {
			if v == 1 {
				return true
			}
			if v == 0 {
				return nil
			}
		}
		return v
	case int:
		if isBool {
			if v == 1 {
				return true
			}
			if v == 0 {
				return nil
			}
		}
		return float64(v)
	case nil:
		return nil
	default:
		return v
	}
}

// AttributeGroups returns attributes in display order, grouped by group name.
func (d ListingDetail) AttributeGroups() []AttributeGroup {
	order := []string{}
	groups := map[string][]Attribute{}
	for _, a := range d.Attributes {
		g := a.GroupName
		if g == "" {
			g = "Attributes"
		}
		if _, ok := groups[g]; !ok {
			order = append(order, g)
		}
		groups[g] = append(groups[g], a)
	}
	out := make([]AttributeGroup, 0, len(order))
	for _, name := range order {
		out = append(out, AttributeGroup{Name: name, Attributes: groups[name]})
	}
	return out
}

// AttributeGroup is an ordered group of attributes for human rendering.
type AttributeGroup struct {
	Name       string
	Attributes []Attribute
}

// FindAttribute resolves one attribute by attr_code/name, then by the same
// friendly aliases accepted by --attr/--require (ac -> klima, cruise ->
// tempomat, ...). The real code always wins, so a category's own attribute is
// never shadowed.
func (d ListingDetail) FindAttribute(name string) (Attribute, bool) {
	want := NormaliseText(name)
	if a, ok := d.findAttributeExact(want); ok {
		return a, true
	}
	for _, alias := range attributeAliases[want] {
		if a, ok := d.findAttributeExact(alias); ok {
			return a, true
		}
	}
	return Attribute{}, false
}

func (d ListingDetail) findAttributeExact(want string) (Attribute, bool) {
	for _, a := range d.Attributes {
		if NormaliseText(a.Code) == want || NormaliseText(a.Name) == want {
			return a, true
		}
	}
	return Attribute{}, false
}

// HasEquipment reports whether any candidate for an equipment name is
// explicitly declared. Unlike FindAttribute, it checks every alias, so
// "ac" matches both the klima enum and the digitalna-klima checkbox even when
// the first candidate is undeclared.
func (d ListingDetail) HasEquipment(name string) bool {
	want := NormaliseText(name)
	candidates := append([]string{want}, attributeAliases[want]...)
	for _, candidate := range candidates {
		if a, ok := d.findAttributeExact(candidate); ok && isExplicitTrue(a.Value) {
			return true
		}
	}
	return false
}

// DescriptionText strips HTML from additional.description, preserving line
// breaks and decoding the handful of entities PIK actually emits.
func (d ListingDetail) DescriptionText() string {
	return StripHTML(d.Additional.Description)
}

// discountEndsAtString accepts the two shapes the API has used for discount
// expiry: an RFC3339 string or a Unix timestamp. The stable schema exposes an
// RFC3339 string.
func discountEndsAtString(raw json.RawMessage) *string {
	s := strings.TrimSpace(string(raw))
	if s == "" || s == "null" || s == `""` {
		return nil
	}
	if s[0] == '"' {
		var v string
		if err := json.Unmarshal(raw, &v); err == nil && v != "" {
			return &v
		}
		return nil
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return nil
	}
	sec := int64(f)
	if sec > 1_000_000_000_000 { // milliseconds
		sec /= 1000
	}
	v := time.Unix(sec, 0).UTC().Format(time.RFC3339)
	return &v
}
