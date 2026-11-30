package domain

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

var fieldAliases = map[string]string{
	"cc": "engine_cc", "engine": "engine_cc",
	"kw": "power_kw", "power": "power_kw",
	"dist": "distance_km", "distance": "distance_km",
	"reg": "registered_until", "registered": "registered_until",
	"avail": "available", "availability": "available",
	"date": "created_at", "created": "created_at",
	"renewed_at": "bumped_at", "renewed": "bumped_at", "bumped": "bumped_at",
	"refreshed": "refreshed_at", "refreshed_at": "refreshed_at",
	"last_seen": "last_seen_at", "last_seen_at": "last_seen_at",
	"fetched_at": "fetched_at", "verified_active": "verified_active", "details_fetched": "details_fetched",
	"link": "url", "photos": "photo_count", "photo_count": "photo_count",
	"sponsored":       "is_sponsored",
	"seller_type":     "seller.type",
	"seller_username": "seller.username",
	"seller_verified": "seller.phone_verified",
	"brand_name":      "brand", "model_name": "model",
	"engine_cc": "engine_cc", "power_kw": "power_kw",
	"score": "similarity_score",
	"desc":  "description", "snippet": "description",
	"area": "area_m2", "kvadrata": "area_m2", "m2": "area_m2",
	"balcony": "balcony_area_m2", "balcony_area": "balcony_area_m2",
	"pm2": "price_per_m2", "price_m2": "price_per_m2", "km_m2": "price_per_m2",
	"cpu": "tech.cpu", "cpu_vendor": "tech.cpu_vendor", "cpu_tier": "tech.cpu_tier",
	"cpu_model": "tech.cpu_model", "cpu_gen": "tech.cpu_gen",
	"ram": "tech.ram_gb", "ram_gb": "tech.ram_gb", "ram_type": "tech.ram_type",
	"ssd": "tech.ssd_gb", "ssd_gb": "tech.ssd_gb", "storage_type": "tech.storage_type",
	"display_inch": "tech.display_inch", "resolution": "tech.resolution",
}

// NormaliseField resolves user-friendly field aliases to canonical schema-v1 names.
func NormaliseField(f string) string {
	f = strings.ToLower(strings.TrimSpace(f))
	if alias, ok := fieldAliases[f]; ok {
		return alias
	}
	return f
}

// SplitFields parses a comma-separated field list into normalised field names.
func SplitFields(s string) []string {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	var out []string
	for _, f := range strings.Split(s, ",") {
		if f = strings.TrimSpace(f); f != "" {
			out = append(out, NormaliseField(f))
		}
	}
	return out
}

// SplitFieldsSlice parses a slice of field specs (allowing comma-separated
// entries) into normalised field names.
func SplitFieldsSlice(vals []string) []string {
	var out []string
	for _, v := range vals {
		out = append(out, SplitFields(v)...)
	}
	return out
}

// HasFieldName reports whether target appears in fields.
func HasFieldName(fields []string, target string) bool {
	for _, f := range fields {
		if f == target {
			return true
		}
	}
	return false
}

// ProjectItems projects a slice of SearchItem to the requested fields.
func ProjectItems(items []SearchItem, fields []string) ([]map[string]any, error) {
	out := make([]map[string]any, 0, len(items))
	for _, item := range items {
		m, err := Project(item, fields)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, nil
}

// Project marshals v to JSON and returns a map keeping only fields (including
// dotted paths like price.amount or attributes.gorivo). When fields is empty,
// the full decoded map is returned.
func Project(v any, fields []string) (map[string]any, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, err
	}
	if len(fields) == 0 {
		return m, nil
	}
	projected := make(map[string]any, len(fields))
	for _, f := range fields {
		parts := strings.Split(f, ".")
		if val, ok := LookupField(m, parts); ok {
			setMap(projected, parts, val)
		} else {
			// A requested field is always present, as null when unknown for
			// this listing, so callers can tell "missing value" from "dropped".
			setMap(projected, parts, nil)
		}
	}
	return projected, nil
}

// LookupField resolves a dotted field path inside a decoded SearchItem or DetailDoc map.
func LookupField(m map[string]any, parts []string) (any, bool) {
	if val, ok := lookupMap(m, parts); ok {
		return val, true
	}
	if len(parts) == 2 && parts[0] == "tech" && parts[1] == "cpu" {
		for _, k := range []string{"cpu_model", "cpu_tier", "cpu_vendor"} {
			if val, ok := lookupMap(m, []string{"tech", k}); ok {
				if s, okStr := val.(string); !okStr || s != "" {
					return val, true
				}
			}
		}
		return nil, false
	}
	if len(parts) >= 2 && parts[0] == "attributes" {
		return lookupMap(m, append([]string{"detail"}, parts...))
	}
	if len(parts) == 1 {
		switch parts[0] {
		case "description", "short_description", "shipping", "free_delivery", "attributes":
			return lookupMap(m, append([]string{"detail"}, parts...))
		case "age":
			if raw, ok := m["created_at"]; ok {
				if s, okStr := raw.(string); okStr {
					if age, okAge := RelativeAge(s, time.Now()); okAge {
						return age, true
					}
				}
				return nil, true
			}
			return nil, false
		}
	}
	return nil, false
}

func lookupMap(m map[string]any, path []string) (any, bool) {
	var cur any = m
	for _, p := range path {
		mm, ok := cur.(map[string]any)
		if !ok {
			return nil, false
		}
		cur, ok = mm[p]
		if !ok {
			return nil, false
		}
	}
	return cur, true
}

func setMap(m map[string]any, path []string, val any) {
	if len(path) == 1 {
		m[path[0]] = val
		return
	}
	next, _ := m[path[0]].(map[string]any)
	if next == nil {
		next = map[string]any{}
		m[path[0]] = next
	}
	setMap(next, path[1:], val)
}

// SlimData converts v through JSON and strips null/empty fields, per-item
// schema_version, and (unless keepImages is true) image URL arrays.
// Top-level schema_version (depth 0) is preserved for document envelopes.
func SlimData(v any, keepImages bool) (any, error) {
	return slimAtDepth(v, 0, keepImages)
}

// SlimItemData converts a standalone item (such as a single JSONL line)
// through JSON and strips null/empty fields, schema_version, and (unless
// keepImages is true) image URL arrays.
func SlimItemData(v any, keepImages bool) (any, error) {
	return slimAtDepth(v, 1, keepImages)
}

// roundTripJSON normalises v to plain JSON values (maps, slices, float64).
func roundTripJSON(v any) (any, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, fmt.Errorf("encoding JSON: %w", err)
	}
	var decoded any
	if err := json.Unmarshal(raw, &decoded); err != nil {
		return nil, fmt.Errorf("encoding JSON: %w", err)
	}
	return decoded, nil
}

func slimAtDepth(v any, depth int, keepImages bool) (any, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, fmt.Errorf("encoding JSON: %w", err)
	}
	var decoded any
	if err := json.Unmarshal(raw, &decoded); err != nil {
		return nil, fmt.Errorf("encoding JSON: %w", err)
	}
	return SlimValue(decoded, depth, keepImages), nil
}

// SlimValue recursively strips null values, empty containers, nested
// schema_version keys, and image arrays (unless keepImages is true).
func SlimValue(v any, depth int, keepImages bool) any {
	return slimValue(v, depth, keepImages, "", nil)
}

// SlimItemKeep slims one item (a search row or a detail document) like
// SlimValue at the given depth, but never strips keys whose dotted path from
// the item root appears in keep — requested fields survive even when null or
// empty.
func SlimItemKeep(v any, depth int, keepImages bool, keep []string) any {
	set := make(map[string]bool, len(keep))
	for _, k := range keep {
		set[k] = true
	}
	return slimValue(v, depth, keepImages, "", set)
}

func slimValue(v any, depth int, keepImages bool, path string, keep map[string]bool) any {
	switch x := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, val := range x {
			childPath := k
			if path != "" {
				childPath = path + "." + k
			}
			kept := keep[childPath]
			if depth > 0 && k == "schema_version" && !kept {
				continue
			}
			if k == "images" && !keepImages && !kept {
				continue
			}
			sv := slimValue(val, depth+1, keepImages, childPath, keep)
			if kept {
				out[k] = sv
				continue
			}
			if sv == nil {
				continue
			}
			if m, ok := sv.(map[string]any); ok && len(m) == 0 {
				continue
			}
			if arr, ok := sv.([]any); ok && len(arr) == 0 && depth > 0 {
				continue
			}
			out[k] = sv
		}
		return out
	case []any:
		out := make([]any, 0, len(x))
		for _, elem := range x {
			out = append(out, slimValue(elem, depth+1, keepImages, "", nil))
		}
		return out
	default:
		return v
	}
}

// ShapeSearchDocument applies field projection and/or compact slimming to a SearchDocument.
// When neither fields nor compact is requested, doc is returned unchanged.
func ShapeSearchDocument(doc SearchDocument, fields []string, compact bool) (any, error) {
	if doc.Items == nil {
		doc.Items = []SearchItem{}
	}
	if len(fields) > 0 {
		projected, err := ProjectItems(doc.Items, fields)
		if err != nil {
			return nil, err
		}
		var itemsAny any = projected
		if compact {
			keepImages := HasFieldName(fields, "images")
			slimmed := make([]any, 0, len(projected))
			for _, item := range projected {
				decoded, err := roundTripJSON(item)
				if err != nil {
					return nil, err
				}
				slimmed = append(slimmed, SlimItemKeep(decoded, 1, keepImages, fields))
			}
			itemsAny = slimmed
		}
		out := map[string]any{
			"schema_version": doc.SchemaVersion,
			"items":          itemsAny,
			"meta":           doc.Meta,
		}
		if doc.FetchedAt != "" {
			out["fetched_at"] = doc.FetchedAt
		}
		if doc.FromCache != nil {
			out["from_cache"] = *doc.FromCache
		}
		if doc.Source != "" {
			out["source"] = doc.Source
		}
		if doc.AuthoritativeSource != "" {
			out["authoritative_source"] = doc.AuthoritativeSource
		}
		if len(doc.Warnings) > 0 {
			out["warnings"] = doc.Warnings
		}
		if len(doc.Filters) > 0 {
			out["filters"] = doc.Filters
		}
		if len(doc.Facets) > 0 {
			out["facets"] = doc.Facets
		}
		return out, nil
	}
	if compact {
		return SlimData(doc, false)
	}
	return doc, nil
}

// CompactDetailDoc applies field projection and/or compact trimming (dropping
// seller medals, redundant single-entry cities, slug, and null/empty fields) to
// a DetailDoc. When full is true and fields is empty, d is returned unchanged.
func CompactDetailDoc(d *DetailDoc, fields []string, full bool) (any, error) {
	return CompactDetailDocWithImages(d, fields, full, true)
}

// CompactDetailDocWithImages behaves like CompactDetailDoc while allowing
// callers to explicitly strip or retain the images array in compact mode.
func CompactDetailDocWithImages(d *DetailDoc, fields []string, full bool, includeImages bool) (any, error) {
	if d == nil {
		return nil, nil
	}
	if len(fields) > 0 {
		m, err := Project(d, fields)
		if err != nil {
			return nil, err
		}
		if !full {
			keepImages := includeImages && HasFieldName(fields, "images")
			if HasFieldName(fields, "images") {
				keepImages = true
			}
			decoded, err := roundTripJSON(m)
			if err != nil {
				return nil, err
			}
			return SlimItemKeep(decoded, 0, keepImages, fields), nil
		}
		return m, nil
	}
	if full {
		return *d, nil
	}
	cp := *d
	cp.Slug = ""
	cp.Seller.Medals = nil
	if len(cp.Cities) <= 1 {
		cp.Cities = nil
	}
	decoded, err := roundTripJSON(cp)
	if err != nil {
		return nil, err
	}
	// price_changes is always present ([] when the price never changed) so
	// "no history" is distinguishable from "history not returned".
	return SlimItemKeep(decoded, 0, includeImages, []string{"price_changes"}), nil
}
