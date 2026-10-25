package domain

import "strings"

// Category represents a hierarchical category.
type Category struct {
	ID            int        `json:"id"`
	Name          string     `json:"name"`
	SubCategories []Category `json:"sub_categories"`
	// BrandMeta is populated by the brands endpoint, not the category tree.
	BrandMeta *BrandMeta `json:"brand_meta,omitempty"`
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
