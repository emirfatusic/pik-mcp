package domain

import (
	"fmt"
	"reflect"
	"sort"
	"strings"
)

// FieldKind selects which document a field projection applies to.
type FieldKind int

const (
	// FieldKindSearch projects SearchItem rows.
	FieldKindSearch FieldKind = iota
	// FieldKindDetail projects DetailDoc documents.
	FieldKindDetail
)

// fieldCatalog lists the top-level field names of one document kind and the
// subset that are objects (accepting dotted sub-paths).
type fieldCatalog struct {
	names   map[string]bool
	objects map[string]bool
}

var (
	searchFieldCatalog = buildFieldCatalog(reflect.TypeOf(SearchItem{}),
		[]string{"age", "description", "short_description", "shipping", "free_delivery"},
		[]string{"attributes"})
	detailFieldCatalog = buildFieldCatalog(reflect.TypeOf(DetailDoc{}),
		[]string{"age"}, nil)
)

func buildFieldCatalog(t reflect.Type, virtual, virtualObjects []string) fieldCatalog {
	c := fieldCatalog{names: map[string]bool{}, objects: map[string]bool{}}
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		name := strings.Split(f.Tag.Get("json"), ",")[0]
		if name == "" || name == "-" {
			continue
		}
		c.names[name] = true
		ft := f.Type
		for ft.Kind() == reflect.Pointer {
			ft = ft.Elem()
		}
		if ft.Kind() == reflect.Struct || ft.Kind() == reflect.Map {
			c.objects[name] = true
		}
	}
	for _, v := range virtual {
		c.names[v] = true
	}
	for _, v := range virtualObjects {
		c.names[v] = true
		c.objects[v] = true
	}
	return c
}

func (c fieldCatalog) known(f string) bool {
	if c.names[f] {
		return true
	}
	if head, _, ok := strings.Cut(f, "."); ok {
		return c.objects[head]
	}
	return false
}

func (c fieldCatalog) sortedNames() []string {
	out := make([]string, 0, len(c.names))
	for n := range c.names {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}

// ResolveFields parses raw field specs (comma-separated entries allowed),
// resolves aliases and validates names against the document kind. It returns
// the canonical fields to project plus human-readable warnings for every alias
// rewrite and every unknown name (which is dropped). An alias is not applied
// when the raw name is already a real field of the kind (DetailDoc has its own
// "date").
func ResolveFields(raw []string, kind FieldKind) ([]string, []string) {
	cat := searchFieldCatalog
	if kind == FieldKindDetail {
		cat = detailFieldCatalog
	}
	var fields, warnings []string
	var unknown []string
	for _, entry := range raw {
		for _, part := range strings.Split(entry, ",") {
			name := strings.ToLower(strings.TrimSpace(part))
			if name == "" {
				continue
			}
			resolved := name
			if !cat.known(name) {
				if alias, ok := fieldAliases[name]; ok {
					resolved = alias
				}
			}
			if !cat.known(resolved) {
				unknown = append(unknown, name)
				continue
			}
			if resolved != name {
				warnings = append(warnings, fmt.Sprintf("field %q resolved to %q", name, resolved))
			}
			fields = append(fields, resolved)
		}
	}
	if len(fields) == 0 && len(unknown) > 0 {
		// Never fall back to the full document when every name was unknown.
		fields = []string{"id"}
	}
	for _, u := range unknown {
		warnings = append(warnings, fmt.Sprintf("unknown field %q ignored; valid fields: %s (dotted paths allowed under objects such as price., seller., city., attributes.)",
			u, strings.Join(cat.sortedNames(), ", ")))
	}
	return fields, warnings
}

// FieldsNeedDetails reports whether any projected field is only available
// after fetching the listing detail (search cards do not carry it).
func FieldsNeedDetails(fields []string) bool {
	for _, f := range fields {
		switch f {
		case "attributes", "detail", "description", "short_description",
			"delivery", "shipping", "free_delivery",
			"updated_at", "views",
			"power_kw", "transmission", "body", "engine_cc", "created_at",
			"seller.username", "seller.avg_response_time", "seller.delivery_enabled", "seller.medals":
			return true
		}
		if strings.HasPrefix(f, "attributes.") || strings.HasPrefix(f, "detail.") {
			return true
		}
	}
	return false
}

// FieldsUseDetailPayload reports whether a projection reads from the embedded
// detail object (so hydrated rows must keep it).
func FieldsUseDetailPayload(fields []string) bool {
	for _, f := range fields {
		switch f {
		case "detail", "attributes", "description", "short_description", "shipping", "free_delivery":
			return true
		}
		if strings.HasPrefix(f, "attributes.") || strings.HasPrefix(f, "detail.") {
			return true
		}
	}
	return false
}
