package domain

import (
	"fmt"
	"strconv"
	"strings"
)

// Model represents a product model (e.g., car model).
type Model struct {
	ID     int     `json:"id"`
	Name   string  `json:"name"`
	Slug   string  `json:"slug"`
	Models []Model `json:"models,omitempty"` // nested sub-models (e.g. "Q Series" contains Q1, Q2, Q3)
}

// MatchModels returns models (including nested sub-models) matching name case-
// and diacritic-insensitively. Exact normalized matches take precedence over
// substring matches.
func MatchModels(models []Model, name string) []Model {
	want := NormaliseText(name)
	if want == "" {
		return nil
	}
	var exact, partial []Model
	var walk func([]Model)
	walk = func(list []Model) {
		for _, m := range list {
			norm := NormaliseText(m.Name)
			switch {
			case norm == want:
				exact = append(exact, m)
			case strings.Contains(norm, want):
				partial = append(partial, m)
			}
			if len(m.Models) > 0 {
				walk(m.Models)
			}
		}
	}
	walk(models)
	if len(exact) > 0 {
		return exact
	}
	return partial
}

// ResolveModelExclusions resolves model exclusion inputs (IDs or names) against
// a model catalog. When models is empty, values are preserved for ModelID,
// ModelName, and title-fallback matching.
func ResolveModelExclusions(models []Model, values []string) ([]int, []string, error) {
	raw := SplitCommaValues(values)
	if len(raw) == 0 {
		return nil, nil, nil
	}
	if len(models) == 0 {
		return nil, DedupeStrings(raw), nil
	}
	var ids []int
	var names []string
	for _, p := range raw {
		matches := MatchModels(models, p)
		if len(matches) > 0 {
			names = append(names, p)
			for _, m := range matches {
				ids = append(ids, m.ID)
				if m.Name != "" {
					names = append(names, m.Name)
				}
			}
			continue
		}
		if id, err := strconv.Atoi(p); err == nil {
			ids = append(ids, id)
			continue
		}
		return nil, nil, fmt.Errorf("unknown model %q", p)
	}
	return DedupeInts(ids), DedupeStrings(names), nil
}
