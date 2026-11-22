package domain

import (
	"fmt"
	"strconv"
	"strings"
)

// Brand represents a brand (e.g., car brand).
type Brand struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
	Slug string `json:"slug"`
}

// BrandMeta accompanies the brand list and tells the caller whether
// brand/model selection is required for the category.
type BrandMeta struct {
	BrandRequired bool `json:"brand_required"`
	ModelRequired bool `json:"model_required"`
	HasModels     bool `json:"has_models"`
}

// MatchBrands returns brands matching name case- and diacritic-insensitively.
// Exact normalized matches take precedence over substring matches.
func MatchBrands(brands []Brand, name string) []Brand {
	want := NormaliseText(name)
	if want == "" {
		return nil
	}
	var exact, partial []Brand
	for _, b := range brands {
		norm := NormaliseText(b.Name)
		switch {
		case norm == want:
			exact = append(exact, b)
		case strings.Contains(norm, want):
			partial = append(partial, b)
		}
	}
	if len(exact) > 0 {
		return exact
	}
	return partial
}

// ResolveBrandExclusions resolves brand exclusion inputs (IDs or names) against
// a category's brand catalog. When brands is empty, names are preserved for
// BrandName and title-fallback matching.
func ResolveBrandExclusions(brands []Brand, categoryID int, values []string) ([]int, []string, error) {
	raw := SplitCommaValues(values)
	if len(raw) == 0 {
		return nil, nil, nil
	}
	byID := make(map[int]Brand, len(brands))
	for _, b := range brands {
		byID[b.ID] = b
	}
	var ids []int
	var names []string
	for _, p := range raw {
		if id, err := strconv.Atoi(p); err == nil {
			ids = append(ids, id)
			if b, ok := byID[id]; ok && b.Name != "" {
				names = append(names, b.Name)
			}
			continue
		}
		names = append(names, p)
		if len(brands) == 0 {
			continue
		}
		matches := MatchBrands(brands, p)
		if len(matches) == 0 {
			return nil, nil, fmt.Errorf("unknown brand %q in category %d", p, categoryID)
		}
		for _, m := range matches {
			ids = append(ids, m.ID)
			if m.Name != "" {
				names = append(names, m.Name)
			}
		}
	}
	return DedupeInts(ids), DedupeStrings(names), nil
}
