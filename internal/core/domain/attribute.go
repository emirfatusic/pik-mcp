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
	ID         int      `json:"id"`
	Code       string   `json:"code"`
	Name       string   `json:"name"`
	Type       string   `json:"type"`
	InputType  string   `json:"input_type"`
	Unit       string   `json:"unit,omitempty"`
	Min        *float64 `json:"min,omitempty"`
	Max        *float64 `json:"max,omitempty"`
	Values     []string `json:"values,omitempty"`
	Filterable bool     `json:"filterable"`
	Required   bool     `json:"required"`
	GroupName  string   `json:"group_name,omitempty"`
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
	// Friendly English/CLI aliases for the most-used decision fields. The
	// real code always wins above, so a category that truly has a "fuel"
	// attribute is not shadowed.
	for _, alias := range attributeAliases[want] {
		for _, d := range s.Descriptors {
			if NormaliseText(d.Code) == alias || NormaliseText(d.Name) == alias {
				return d, true
			}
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

// attributeAliases maps friendly search flags to the site's attr codes. It is
// only consulted after real codes/names, so it never hides a category's own
// attribute. Keep these aliases read-only and documented.
var attributeAliases = map[string][]string{
	"fuel":             {"gorivo"},
	"year":             {"godiste"},
	"km":               {"kilometra-a", "kilometraza"},
	"mileage":          {"kilometra-a", "kilometraza"},
	"cc":               {"kubikaza"},
	"engine":           {"kubikaza"},
	"power":            {"kilovata-kw", "snaga-motora-kw", "snaga"},
	"kw":               {"kilovata-kw"},
	"hp":               {"konjskih-snaga"},
	"transmission":     {"transmisija"},
	"gear":             {"transmisija"},
	"registered":       {"registrovan", "registrovan-do"},
	"body":             {"tip"},
	"doors":            {"broj-vrata"},
	"customs":          {"ocarinjen"},
	"color":            {"boja"},
	"colour":           {"boja"},
	"ac":               {"klima", "digitalna-klima"},
	"aircon":           {"klima", "digitalna-klima"},
	"air-conditioning": {"klima", "digitalna-klima"},
	"cruise":           {"tempomat"},
	"cruise-control":   {"tempomat"},
	"airbags":          {"airbag"},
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

// SpecError is a helpful validation error that lists accepted codes/values.
type SpecError struct {
	Spec    string
	Message string
	Hints   []string
}

func (e *SpecError) Error() string {
	msg := fmt.Sprintf("attribute filter %q: %s", e.Spec, e.Message)
	if len(e.Hints) > 0 {
		msg += "\n  valid: " + strings.Join(e.Hints, ", ")
	}
	return msg
}

// SplitAttributeSpecs splits repeated/semicolon-separated --attr values.
func SplitAttributeSpecs(specs []string) []string {
	var out []string
	for _, s := range specs {
		for _, part := range strings.FieldsFunc(s, func(r rune) bool { return r == ';' || r == '\n' }) {
			part = strings.TrimSpace(part)
			if part != "" {
				out = append(out, part)
			}
		}
	}
	return out
}

// ResolveAttributeSpecs validates raw --attr specs against a category's
// descriptor set. Unknown codes and invalid values are hard errors that list
// the accepted codes/values; nothing is silently ignored.
func ResolveAttributeSpecs(set AttributeSet, specs []string) ([]AttributeFilter, error) {
	var out []AttributeFilter
	for _, spec := range SplitAttributeSpecs(specs) {
		f, err := ResolveAttributeSpec(set, spec)
		if err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, nil
}

// ResolveAttributeSpec validates one code:value filter.
func ResolveAttributeSpec(set AttributeSet, spec string) (AttributeFilter, error) {
	code, value, ok := splitSpec(spec)
	if !ok {
		return AttributeFilter{}, &SpecError{
			Spec:    spec,
			Message: "expected CODE:VALUE (for example gorivo:benzin or godiste:2008-2013)",
			Hints:   descriptorHints(set),
		}
	}
	d, found := set.Find(code)
	if !found {
		return AttributeFilter{}, &SpecError{
			Spec:    spec,
			Message: fmt.Sprintf("unknown attribute %q for category %d", code, set.CategoryID),
			Hints:   descriptorHints(set),
		}
	}

	f := AttributeFilter{Descriptor: d}
	switch d.Type {
	case "bool":
		b, err := parseBoolFilter(value)
		if err != nil {
			return AttributeFilter{}, &SpecError{Spec: spec, Message: err.Error(), Hints: []string{"true", "false", "da", "ne", "1", "0"}}
		}
		f.IsBool = true
		if b {
			f.Values = []string{"true"}
		} else {
			f.Values = []string{"false"}
		}
	case "number":
		vals, isRange, err := normaliseNumberValues(d, value)
		if err != nil {
			return AttributeFilter{}, &SpecError{Spec: spec, Message: err.Error(), Hints: []string{d.ValidValues()}}
		}
		f.Values = vals
		f.IsRange = isRange
	default:
		vals, err := normaliseEnumValues(d, value)
		if err != nil {
			return AttributeFilter{}, &SpecError{Spec: spec, Message: err.Error(), Hints: d.Values}
		}
		f.Values = vals
	}
	return f, nil
}

func splitSpec(spec string) (code, value string, ok bool) {
	spec = strings.TrimSpace(spec)
	for _, sep := range []string{":", "="} {
		if i := strings.Index(spec, sep); i > 0 {
			code = strings.TrimSpace(spec[:i])
			value = strings.TrimSpace(spec[i+1:])
			if code != "" && value != "" {
				return code, value, true
			}
		}
	}
	return "", "", false
}

func descriptorHints(set AttributeSet) []string {
	hints := make([]string, 0, len(set.Descriptors))
	for _, d := range set.Descriptors {
		hints = append(hints, d.Code)
	}
	return hints
}

func parseBoolFilter(v string) (bool, error) {
	switch NormaliseText(v) {
	case "true", "1", "da", "yes", "y":
		return true, nil
	case "false", "0", "ne", "no", "n":
		return false, nil
	}
	return false, fmt.Errorf("expected a boolean, got %q", v)
}

func normaliseEnumValues(d AttributeDescriptor, raw string) ([]string, error) {
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		want := NormaliseText(p)
		matched := ""
		for _, opt := range d.Values {
			if NormaliseText(opt) == want {
				matched = opt
				break
			}
		}
		if matched == "" {
			return nil, fmt.Errorf("unknown value %q for %s", p, d.Code)
		}
		out = append(out, matched)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("empty value for %s", d.Code)
	}
	return out, nil
}

func normaliseNumberValues(d AttributeDescriptor, raw string) ([]string, bool, error) {
	raw = strings.TrimSpace(raw)
	// Accept 2008-2013, 2008..2013, 2008:2013, 2008- , -2013.
	sep := ""
	switch {
	case strings.Contains(raw, ".."):
		sep = ".."
	case strings.Contains(raw, "-") && !strings.HasPrefix(raw, "-"):
		sep = "-"
	case strings.Contains(raw, ":"):
		sep = ":"
	}
	if sep != "" {
		parts := strings.SplitN(raw, sep, 2)
		from, to := strings.TrimSpace(parts[0]), strings.TrimSpace(parts[1])
		if from == "" && to == "" {
			return nil, true, fmt.Errorf("empty range")
		}
		if from != "" {
			if _, ok := parseNumber(from); !ok {
				return nil, true, fmt.Errorf("invalid range start %q", from)
			}
		}
		if to != "" {
			if _, ok := parseNumber(to); !ok {
				return nil, true, fmt.Errorf("invalid range end %q", to)
			}
		}
		return []string{from + "-" + to}, true, nil
	}
	if _, ok := parseNumber(raw); !ok {
		return nil, false, fmt.Errorf("expected a number or range, got %q", raw)
	}
	return []string{raw}, false, nil
}
