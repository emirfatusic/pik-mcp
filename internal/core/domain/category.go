package domain

import "strings"

// Category represents a hierarchical category.
type Category struct {
	ID            int        `json:"id"`
	Name          string     `json:"name"`
	SubCategories []Category `json:"sub_categories,omitempty"`
	// BrandMeta is populated by the brands endpoint, not the category tree.
	BrandMeta *BrandMeta `json:"brand_meta,omitempty"`
}

// CategorySuggestion represents a category suggested for a keyword by GET /categories/suggest.
type CategorySuggestion struct {
	ID               int      `json:"id"`
	Name             string   `json:"name"`
	Count            int      `json:"count"`
	ParentCategories []string `json:"parent_categories,omitempty"`
}

// CategoryMatch represents a category match with its full tree path from GET /categories/find.
type CategoryMatch struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
	Path string `json:"path"`
}

// CategoryDetail represents a single category with its metadata and listing rules
// from GET /category/:id or GET /categories/:id.
type CategoryDetail struct {
	ID                int     `json:"id"`
	Name              string  `json:"name"`
	NameSingular      string  `json:"name_singular,omitempty"`
	Slug              string  `json:"slug,omitempty"`
	ParentID          *int    `json:"parent_id,omitempty"`
	ShowPrice         bool    `json:"show_price"`
	ShowBrand         bool    `json:"show_brand"`
	BrandRequired     bool    `json:"brand_required"`
	ModelRequired     bool    `json:"model_required"`
	HasModels         bool    `json:"has_models"`
	HasVariants       bool    `json:"has_variants,omitempty"`
	ShowCondition     bool    `json:"show_condition"`
	ShowMap           bool    `json:"show_map,omitempty"`
	ShippingAvailable bool    `json:"shipping_available"`
	ListingFee        float64 `json:"listing_fee,omitempty"`
	BaseListingPrice  float64 `json:"base_listing_price,omitempty"`
	BookingEnabled    bool    `json:"booking_enabled,omitempty"`
	Disclaimer        *string `json:"disclaimer,omitempty"`
}

// PruneCategories optionally scopes the category tree to children of parentID
// and limits recursion depth (maxDepth < 0 keeps the full subtree; 0 keeps
// only the returned level without SubCategories). Returns false only when a
// positive parentID is not found anywhere in cats.
func PruneCategories(cats []Category, parentID int, maxDepth int) ([]Category, bool) {
	roots := cats
	if parentID > 0 {
		found, ok := findCategoryChildren(cats, parentID)
		if !ok {
			return nil, false
		}
		roots = found
	}
	return pruneCategoryDepth(roots, 0, maxDepth), true
}

func findCategoryChildren(cats []Category, parentID int) ([]Category, bool) {
	for _, c := range cats {
		if c.ID == parentID {
			return c.SubCategories, true
		}
		if len(c.SubCategories) > 0 {
			if sub, ok := findCategoryChildren(c.SubCategories, parentID); ok {
				return sub, true
			}
		}
	}
	return nil, false
}

func pruneCategoryDepth(cats []Category, depth int, maxDepth int) []Category {
	if len(cats) == 0 {
		return nil
	}
	out := make([]Category, len(cats))
	for i, c := range cats {
		out[i] = Category{
			ID:        c.ID,
			Name:      c.Name,
			BrandMeta: c.BrandMeta,
		}
		if (maxDepth < 0 || depth < maxDepth) && len(c.SubCategories) > 0 {
			out[i].SubCategories = pruneCategoryDepth(c.SubCategories, depth+1, maxDepth)
		}
	}
	return out
}

// CategoryAttribute represents a filterable attribute of a category as the
// API returns it. Name is the API's attr_code (confusing, but stable).
type CategoryAttribute struct {
	ID          int      `json:"id"`
	Type        string   `json:"type"`
	Name        string   `json:"name"`
	InputType   string   `json:"input_type"`
	DisplayName string   `json:"display_name"`
	Options     []string `json:"options"`
	Required    bool     `json:"required"`
	GroupName   string   `json:"group_name"`
}

// Descriptor converts the wire attribute into the stable descriptor shape.
func (a CategoryAttribute) Descriptor() AttributeDescriptor {
	d := AttributeDescriptor{
		ID:         a.ID,
		Code:       a.Name,
		Name:       a.DisplayName,
		Type:       a.Type,
		InputType:  a.InputType,
		Values:     a.Options,
		Filterable: true,
		Required:   a.Required,
		GroupName:  a.GroupName,
	}
	if d.Name == "" {
		d.Name = a.Name
	}
	switch {
	case a.InputType == "checkbox":
		d.Type = "bool"
	case a.InputType == "select" && len(a.Options) > 0:
		d.Type = "enum"
	case boolLikely(a.Name):
		d.Type = "bool"
	}
	if a.Type == "number" && len(a.Options) > 0 {
		d.Min, d.Max = numericBounds(a.Options)
	}
	if strings.Contains(strings.ToLower(a.DisplayName), "km") || strings.Contains(NormaliseText(a.Name), "kilometra") {
		d.Unit = "km"
	} else if strings.Contains(strings.ToLower(a.DisplayName), "(kw)") || strings.Contains(NormaliseText(a.Name), "kilovata") {
		d.Unit = "kW"
	} else if strings.Contains(NormaliseText(a.Name), "kubikaza") {
		d.Unit = "l"
	}
	return d
}

// AttributeSet converts a category's wire attributes into a descriptor set.
func AttributeSetFor(categoryID int, attrs []CategoryAttribute) AttributeSet {
	set := AttributeSet{CategoryID: categoryID}
	for _, a := range attrs {
		set.Descriptors = append(set.Descriptors, a.Descriptor())
	}
	return set
}

func numericBounds(options []string) (*float64, *float64) {
	var min, max *float64
	for _, o := range options {
		f, ok := parseNumber(o)
		if !ok {
			continue
		}
		if min == nil || f < *min {
			v := f
			min = &v
		}
		if max == nil || f > *max {
			v := f
			max = &v
		}
	}
	return min, max
}

func boolLikely(code string) bool {
	switch NormaliseText(code) {
	case "registrovan", "metalik", "abs", "esp", "airbag", "klima", "tempomat",
		"navigacija", "alarm", "udaren", "oldtimer", "ocar-injen", "ocarinen":
		return true
	}
	return false
}
