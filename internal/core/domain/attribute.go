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

	// Optional numeric bounds for merging multiple bounds on the same attribute
	// and enforcing strict inequalities (< / >) client-side.
	Min       *float64
	Max       *float64
	StrictMin bool
	StrictMax bool
}

// NeedsClientCheck reports whether this filter cannot be fully enforced by the
// OLX search API alone (for example strict < / >, unfilterable attributes, or
// free-text string attributes).
func (f AttributeFilter) NeedsClientCheck() bool {
	return f.StrictMin || f.StrictMax || !f.Descriptor.Filterable || (f.Descriptor.Type == "string" && len(f.Descriptor.Values) == 0)
}

// MatchDetail checks whether a hydrated listing detail satisfies this attribute
// filter. Returns true if it passes.
func (f AttributeFilter) MatchDetail(d *ListingDetail) bool {
	if d == nil {
		return false
	}
	attrs := d.TriStateAttributes()
	raw, ok := attrs[f.Descriptor.Code]
	if !ok || raw == nil {
		return false
	}
	switch f.Descriptor.Type {
	case "bool":
		b, ok := raw.(bool)
		want := len(f.Values) > 0 && f.Values[0] == "true"
		if !ok {
			return false
		}
		return b == want
	case "number":
		num := floatFromAny(raw)
		if num == nil {
			return false
		}
		if f.Min != nil {
			if f.StrictMin && !(*num > *f.Min) {
				return false
			}
			if !f.StrictMin && !(*num >= *f.Min) {
				return false
			}
		}
		if f.Max != nil {
			if f.StrictMax && !(*num < *f.Max) {
				return false
			}
			if !f.StrictMax && !(*num <= *f.Max) {
				return false
			}
		}
		if f.Min == nil && f.Max == nil && len(f.Values) > 0 {
			want, ok := parseNumber(f.Values[0])
			if ok && *num != want {
				return false
			}
		}
		return true
	case "string":
		got := NormaliseText(fmt.Sprint(raw))
		for _, v := range f.Values {
			if strings.Contains(got, NormaliseText(v)) {
				return true
			}
		}
		return false
	default:
		got := NormaliseText(fmt.Sprint(raw))
		for _, v := range f.Values {
			if got == NormaliseText(v) {
				return true
			}
		}
		return false
	}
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
// the accepted codes/values; nothing is silently ignored. Repeated filters for
// the same attribute are merged (OR values for enums/strings, intersecting
// bounds for numbers).
func ResolveAttributeSpecs(set AttributeSet, specs []string) ([]AttributeFilter, error) {
	var out []AttributeFilter
	for _, spec := range SplitAttributeSpecs(specs) {
		f, err := ResolveAttributeSpec(set, spec)
		if err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return MergeAttributeFilters(out), nil
}

// MergeAttributeFilters combines repeated filters for the same attribute ID:
// enum/string filters union their values (server OR), and numeric filters
// intersect their bounds (e.g. >=256 and <=512 become 256-512).
func MergeAttributeFilters(filters []AttributeFilter) []AttributeFilter {
	if len(filters) <= 1 {
		return filters
	}
	out := make([]AttributeFilter, 0, len(filters))
	byID := make(map[int]int, len(filters))
	for _, f := range filters {
		idx, exists := byID[f.Descriptor.ID]
		if !exists {
			byID[f.Descriptor.ID] = len(out)
			out = append(out, f)
			continue
		}
		cur := &out[idx]
		switch {
		case f.Descriptor.Type == "number" && (cur.IsRange || f.IsRange || cur.Min != nil || cur.Max != nil || f.Min != nil || f.Max != nil):
			if f.Min != nil {
				if cur.Min == nil || *f.Min > *cur.Min {
					v := *f.Min
					cur.Min = &v
					cur.StrictMin = f.StrictMin
				} else if *f.Min == *cur.Min {
					cur.StrictMin = cur.StrictMin || f.StrictMin
				}
			}
			if f.Max != nil {
				if cur.Max == nil || *f.Max < *cur.Max {
					v := *f.Max
					cur.Max = &v
					cur.StrictMax = f.StrictMax
				} else if *f.Max == *cur.Max {
					cur.StrictMax = cur.StrictMax || f.StrictMax
				}
			}
			cur.IsRange = true
			from, to := "", ""
			if cur.Min != nil {
				from = formatNum(*cur.Min)
			}
			if cur.Max != nil {
				to = formatNum(*cur.Max)
			}
			cur.Values = []string{from + "-" + to}
		case !f.IsBool && f.Descriptor.Type != "number":
			seen := make(map[string]bool, len(cur.Values))
			for _, v := range cur.Values {
				seen[v] = true
			}
			for _, v := range f.Values {
				if !seen[v] {
					seen[v] = true
					cur.Values = append(cur.Values, v)
				}
			}
		default:
			out = append(out, f)
		}
	}
	return out
}

// ResolveAttributeSpec validates one attribute filter such as CODE:VALUE,
// CODE=VALUE, CODE>=NUM, CODE<=NUM, CODE>NUM or CODE<NUM.
func ResolveAttributeSpec(set AttributeSet, spec string) (AttributeFilter, error) {
	code, op, value, ok := splitSpec(spec)
	if !ok {
		return AttributeFilter{}, &SpecError{
			Spec:    spec,
			Message: "expected CODE:VALUE or CODE>=VALUE (for example gorivo:benzin or godiste:2008-2013)",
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

	if d.Type != "number" && (op == ">=" || op == "<=" || op == ">" || op == "<") {
		return AttributeFilter{}, &SpecError{
			Spec:    spec,
			Message: fmt.Sprintf("operator %s is only valid for numeric attributes (%s is %s)", op, d.Code, d.Type),
			Hints:   []string{d.ValidValues()},
		}
	}

	f := AttributeFilter{Descriptor: d}
	switch {
	case d.Type == "bool":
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
	case d.Type == "number":
		parsed, err := normaliseNumberValues(op, value)
		if err != nil {
			return AttributeFilter{}, &SpecError{Spec: spec, Message: err.Error(), Hints: []string{d.ValidValues()}}
		}
		f.Values = parsed.values
		f.IsRange = parsed.isRange
		f.Min = parsed.min
		f.Max = parsed.max
		f.StrictMin = parsed.strictMin
		f.StrictMax = parsed.strictMax
	case d.Type == "string" && len(d.Values) == 0:
		vals, err := normaliseStringValues(d, value)
		if err != nil {
			return AttributeFilter{}, &SpecError{Spec: spec, Message: err.Error()}
		}
		f.Values = vals
	default:
		vals, err := normaliseEnumValues(d, value)
		if err != nil {
			return AttributeFilter{}, &SpecError{Spec: spec, Message: err.Error(), Hints: d.Values}
		}
		f.Values = vals
	}
	return f, nil
}

func splitSpec(spec string) (code, op, value string, ok bool) {
	spec = strings.TrimSpace(spec)
	bestIdx := -1
	bestSep := ""
	// Prefer the earliest separator in the string; at the same position check
	// two-character operators (>=, <=) before single-character ones (>, <, =).
	for _, sep := range []string{">=", "<=", ":", "=", ">", "<"} {
		i := strings.Index(spec, sep)
		if i <= 0 {
			continue
		}
		if bestIdx == -1 || i < bestIdx || (i == bestIdx && len(sep) > len(bestSep)) {
			bestIdx = i
			bestSep = sep
		}
	}
	if bestIdx <= 0 {
		return "", "", "", false
	}
	code = strings.TrimSpace(spec[:bestIdx])
	value = strings.TrimSpace(spec[bestIdx+len(bestSep):])
	if code == "" || value == "" {
		return "", "", "", false
	}
	return code, bestSep, value, true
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

func splitMultiValues(raw string) []string {
	return strings.FieldsFunc(raw, func(r rune) bool { return r == ',' || r == '|' })
}

func normaliseStringValues(d AttributeDescriptor, raw string) ([]string, error) {
	parts := splitMultiValues(raw)
	out := make([]string, 0, len(parts))
	seen := make(map[string]bool, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p == "" || seen[p] {
			continue
		}
		seen[p] = true
		out = append(out, p)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("empty value for %s", d.Code)
	}
	return out, nil
}

func normaliseEnumValues(d AttributeDescriptor, raw string) ([]string, error) {
	parts := splitMultiValues(raw)
	out := make([]string, 0, len(parts))
	seen := make(map[string]bool, len(parts))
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
		if !seen[matched] {
			seen[matched] = true
			out = append(out, matched)
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("empty value for %s", d.Code)
	}
	return out, nil
}

type parsedNumberFilter struct {
	values    []string
	isRange   bool
	min       *float64
	max       *float64
	strictMin bool
	strictMax bool
}

func normaliseNumberValues(op, raw string) (parsedNumberFilter, error) {
	raw = strings.TrimSpace(raw)
	// Allow comparison operators after `:` as well (e.g. ssd-kapacitet-gb:>=256).
	if op == ":" || op == "=" || op == "" {
		for _, prefix := range []string{">=", "<=", ">", "<", "="} {
			if strings.HasPrefix(raw, prefix) {
				op = prefix
				raw = strings.TrimSpace(raw[len(prefix):])
				break
			}
		}
	}
	if op == ">=" || op == ">" || op == "<=" || op == "<" {
		num, ok := parseNumber(raw)
		if !ok {
			return parsedNumberFilter{}, fmt.Errorf("expected a number after %s, got %q", op, raw)
		}
		res := parsedNumberFilter{isRange: true}
		if op == ">=" || op == ">" {
			res.min = &num
			res.strictMin = op == ">"
			res.values = []string{formatNum(num) + "-"}
		} else {
			res.max = &num
			res.strictMax = op == "<"
			res.values = []string{"-" + formatNum(num)}
		}
		return res, nil
	}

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
			return parsedNumberFilter{}, fmt.Errorf("empty range")
		}
		var res parsedNumberFilter
		res.isRange = true
		if from != "" {
			v, ok := parseNumber(from)
			if !ok {
				return parsedNumberFilter{}, fmt.Errorf("invalid range start %q", from)
			}
			res.min = &v
		}
		if to != "" {
			v, ok := parseNumber(to)
			if !ok {
				return parsedNumberFilter{}, fmt.Errorf("invalid range end %q", to)
			}
			res.max = &v
		}
		res.values = []string{from + "-" + to}
		return res, nil
	}
	v, ok := parseNumber(raw)
	if !ok {
		return parsedNumberFilter{}, fmt.Errorf("expected a number or range, got %q", raw)
	}
	num := formatNum(v)
	return parsedNumberFilter{values: []string{num + "-" + num}, isRange: true, min: &v, max: &v}, nil
}
