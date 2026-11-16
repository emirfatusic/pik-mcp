package domain

import (
	"math"
	"regexp"
	"strings"
)

// realEstateCategoryIDs covers OLX.ba category 2 ("Nekretnine") and all of
// its subcategories where OLX often sets available=false on active listings.
var realEstateCategoryIDs = map[int]bool{
	2:    true, // Nekretnine
	23:   true, // Stanovi i apartmani
	24:   true, // Kuće
	25:   true, // Poslovni prostori
	26:   true, // Vikendice
	28:   true, // Sobe
	29:   true, // Zemljišta
	30:   true, // Garaže
	270:  true, // Ostale nekretnine
	1193: true, // Montažni objekti
	2668: true, // Stan na dan
	2672: true, // Skladišta i hale
}

// IsRealEstateCategory reports whether categoryID belongs to OLX real estate.
func IsRealEstateCategory(categoryID int) bool {
	return realEstateCategoryIDs[categoryID]
}

// IsInactiveStatus reports whether an OLX listing status marks it as no
// longer active (sold, reserved, expired, deleted, or inactive).
func IsInactiveStatus(status string) bool {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "sold", "reserved", "inactive", "expired", "deleted":
		return true
	default:
		return false
	}
}

// IsEffectivelyAvailable reports whether a listing is active/available,
// treating active real-estate ads where OLX emits available=false and
// status="active" as available.
func IsEffectivelyAvailable(categoryID int, available bool, status string) bool {
	if IsInactiveStatus(status) {
		return false
	}
	if available {
		return true
	}
	return IsRealEstateCategory(categoryID) && strings.EqualFold(strings.TrimSpace(status), "active")
}

var titleAreaRe = regexp.MustCompile(`(?i)\b(\d+(?:[.,]\d+)?)\s*(?:m2|m²|kvm|kvadrata|kv\.?\s*m)\b`)

// ExtractTitleAreaM2 parses an explicit area in square metres from a title.
func ExtractTitleAreaM2(title string) *float64 {
	m := titleAreaRe.FindStringSubmatch(title)
	if len(m) < 2 {
		return nil
	}
	v, ok := parseNumber(strings.ReplaceAll(m[1], ",", "."))
	if !ok || v <= 0 {
		return nil
	}
	return &v
}

// ExtractAreaM2 returns the listing area in m² (preferring detail attribute
// "kvadrata", falling back to the title) and reports whether the attribute
// looks like a 10x decimal-omitted typo compared to the title (e.g. 3082 vs 308).
func ExtractAreaM2(ad Ad, detail *ListingDetail) (*float64, bool) {
	titleArea := ExtractTitleAreaM2(ad.Title)
	if detail != nil {
		attrs := detail.TriStateAttributes()
		if v, ok := attrs["kvadrata"]; ok {
			if attrArea := floatFromAny(v); attrArea != nil && *attrArea > 0 {
				if titleArea != nil && *titleArea >= 20 && *attrArea >= 100 {
					ratio := *attrArea / *titleArea
					if ratio >= 9.5 && ratio <= 10.5 && math.Abs(*attrArea/10-*titleArea) <= 1.5 {
						return titleArea, true
					}
				}
				return attrArea, false
			}
		}
	}
	if ad.AreaM2 != nil && *ad.AreaM2 > 0 {
		return ad.AreaM2, ad.AreaMismatch
	}
	return titleArea, false
}

// PricePerM2 computes price per square metre when both price and area exist.
func PricePerM2(ad Ad, detail *ListingDetail) *float64 {
	if ad.Price <= 0 {
		return nil
	}
	area, _ := ExtractAreaM2(ad, detail)
	if area == nil || *area <= 0 {
		return nil
	}
	v := round2(ad.Price / *area)
	return &v
}

// ListingCondition extracts the structured "stanje" attribute from a detail.
func ListingCondition(detail *ListingDetail) string {
	if detail == nil {
		return ""
	}
	attrs := detail.TriStateAttributes()
	if v, ok := attrs["stanje"]; ok {
		if s := stringFromAny(v); s != nil {
			return strings.TrimSpace(*s)
		}
	}
	return ""
}

// ListingAddress extracts the structured "adresa" attribute from a detail.
func ListingAddress(detail *ListingDetail) string {
	if detail == nil {
		return ""
	}
	attrs := detail.TriStateAttributes()
	if v, ok := attrs["adresa"]; ok {
		if s := stringFromAny(v); s != nil {
			return strings.TrimSpace(*s)
		}
	}
	return ""
}

// ambiguousCityTokens are valid OLX city/municipality names that also appear as
// common Bosnian words or neighborhood names inside other cities (e.g. Centar
// Tuzla vs Sarajevo Centar, Kiseljak kod Tuzle, Panonsko jezero).
var ambiguousCityTokens = map[string]bool{
	"centar":     true,
	"stari grad": true,
	"novi grad":  true,
	"kiseljak":   true,
	"jezero":     true,
	"most":       true,
	"pale":       true,
	"rudo":       true,
	"trnovo":     true,
}

// MatchesWrongCity reports whether a listing's title or address explicitly
// names a known city other than targetCityNames.
func MatchesWrongCity(ad Ad, detail *ListingDetail, targetCityNames, otherCityNames []string) bool {
	if len(otherCityNames) == 0 {
		return false
	}
	targetSet := make(map[string]bool, len(targetCityNames))
	for _, t := range targetCityNames {
		if n := NormaliseText(t); n != "" {
			targetSet[n] = true
		}
	}
	haystack := ad.Title
	if adr := ListingAddress(detail); adr != "" {
		haystack += " " + adr
	}
	tokens := meaningfulTokens(haystack)
	if len(tokens) == 0 {
		return false
	}
	tokenSet := make(map[string]bool, len(tokens))
	for _, tok := range tokens {
		tokenSet[tok] = true
	}
	normHaystack := NormaliseText(haystack)
	for _, other := range otherCityNames {
		norm := NormaliseText(other)
		if norm == "" || targetSet[norm] || ambiguousCityTokens[norm] || len([]rune(norm)) <= 4 {
			continue
		}
		if strings.Contains(norm, " ") {
			if strings.Contains(normHaystack, norm) {
				return true
			}
			continue
		}
		if tokenSet[norm] {
			return true
		}
	}
	return false
}
