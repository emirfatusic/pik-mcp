package domain

import (
	"fmt"
	"strconv"
	"strings"
)

// Attribute is one attribute value from a listing detail.
type Attribute struct {
	ID        int    `json:"id"`
	Type      string `json:"type"`
	Value     any    `json:"value"`
	Code      string `json:"attr_code"`
	Name      string `json:"name"`
	Required  bool   `json:"required"`
	GroupName string `json:"group_name"`
	Group     int    `json:"group_order"`
	Order     int    `json:"order"`
}

// AttributeDescriptor describes a filterable category attribute as returned
// by the attributes endpoint. Code is the API's real attr_code (the endpoint
// confusingly calls it "name").
type AttributeDescriptor struct {
	ID          int      `json:"id"`
	Code        string   `json:"code"`
	Name        string   `json:"name"`
	Type        string   `json:"type"`
	InputType   string   `json:"input_type"`
	Unit        string   `json:"unit,omitempty"`
	Min         *float64 `json:"min,omitempty"`
	Max         *float64 `json:"max,omitempty"`
	Values      []string `json:"values,omitempty"`
	Filterable  bool     `json:"filterable"`
	Required    bool     `json:"required"`
	GroupName   string   `json:"group_name,omitempty"`
}

// NormalisedCode returns the attribute code with diacritics removed and
// punctuation folded, for tolerant matching.
func (a AttributeDescriptor) NormalisedCode() string { return NormaliseText(a.Code) }

// AttributeSet is a category's descriptor list with fast lookup helpers.
type AttributeSet struct {
	CategoryID  int
	Descriptors []AttributeDescriptor
}

// Find resolves an attribute by attr_code, display name, or numeric id. The
// comparison ignores case, diacritics, underscores and hyphens.
func (s AttributeSet) Find(name string) (AttributeDescriptor, bool) {
	want := NormaliseText(name)
	if id, err := strconv.Atoi(strings.TrimSpace(name)); err == nil {
		for _, d := range s.Descriptors {
			if d.ID == id {
				return d, true
			}
		}
	}
	for _, d := range s.Descriptors {
		if NormaliseText(d.Code) == want || NormaliseText(d.Name) == want {
			return d, true
		}
	}
	// Also accept a display name without parenthetical units.
	for _, d := range s.Descriptors {
		n := NormaliseText(d.Name)
		if i := strings.Index(n, "("); i > 0 && strings.TrimSpace(n[:i]) == want {
			return d, true
		}
	}
	return AttributeDescriptor{}, false
}

// ValidValues renders the accepted values for an error message.
func (d AttributeDescriptor) ValidValues() string {
	if len(d.Values) > 0 {
		return strings.Join(d.Values, ", ")
	}
	if d.Type == "number" {
		if d.Min != nil && d.Max != nil {
			return fmt.Sprintf("number between %s and %s", formatNum(*d.Min), formatNum(*d.Max))
		}
		return "number or range min-max"
	}
	if d.InputType == "checkbox" {
		return "true/false"
	}
	return d.Type
}

func formatNum(f float64) string {
	if f == float64(int64(f)) {
		return strconv.FormatInt(int64(f), 10)
	}
	return strconv.FormatFloat(f, 'f', -1, 64)
}

// NormaliseText lowercases and folds Bosnian diacritics, spaces, underscores
// and hyphens so "Kilometraža", "kilometraza" and "kilometra-a" compare equal.
func NormaliseText(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	r := strings.NewReplacer(
		"š", "s", "đ", "d", "č", "c", "ć", "c", "ž", "z",
		"_", "-", "-", "-", " ", "-",
	)
	s = r.Replace(s)
	for strings.Contains(s, "--") {
		s = strings.ReplaceAll(s, "--", "-")
	}
	return s
}

// AttributeFilter is a validated filter destined for the search API.
type AttributeFilter struct {
	Descriptor AttributeDescriptor
	Values     []string // canonical API values; ranges stay "from-to"
	IsRange    bool
	IsBool     bool
}

// Encode renders the API's attr payload for one filter: "<id>(<value>)".
func (f AttributeFilter) Encode() string {
	v := strings.Join(f.Values, ",")
	return fmt.Sprintf("%d(%s)", f.Descriptor.ID, v)
}

// String is the human/diagnostic representation.
func (f AttributeFilter) String() string {
	return fmt.Sprintf("%s=%s", f.Descriptor.Code, strings.Join(f.Values, ","))
}
