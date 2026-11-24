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

// IsInactiveStatus reports whether an OLX listing status is non-empty and
// not "active" (e.g. inactive, finished, expired, hidden, sold, reserved,
// deleted, or draft).
func IsInactiveStatus(status string) bool {
	s := strings.ToLower(strings.TrimSpace(status))
	return s != "" && s != "active"
}

// IsEffectivelyAvailable reports whether a listing is active/available.
// OLX frequently emits available=false alongside status="active" (even on
// normal active listings across categories, not just real estate), so when
// status is present it is authoritative: "active" returns true and any other
// non-empty status returns false. When status is empty, it falls back to the
// raw available boolean.
func IsEffectivelyAvailable(_ int, available bool, status string) bool {
	s := strings.TrimSpace(status)
	if s != "" {
		return strings.EqualFold(s, "active")
	}
	return available
}

var titleAreaRe = regexp.MustCompile(`(?i)\b(\d+(?:[.,]\d+)?)\s*(?:m2|m²|kvm|kvadrata|kv\.?\s*m)\b`)

// m2StorageTitleRe strips M.2 storage tokens (e.g. "256 M2 SSD", "512GB M2",
// "M.2 NVMe") before area matching without touching real-estate "80 m2" titles.
var m2StorageTitleRe = regexp.MustCompile(`(?i)(?:\b(?:ssd|nvme|sata|pcie|disk|slot|\d+\s*(?:gb|tb))\s+m\.?2\b|\bm\.?2\s+(?:ssd|nvme|sata|pcie|disk|2280|2242|2230)\b)`)

// shouldExtractAreaM2 restricts m² extraction to real-estate categories and
// uncategorized test fixtures (categoryID == 0).
func shouldExtractAreaM2(categoryID int) bool {
	return categoryID == 0 || IsRealEstateCategory(categoryID)
}

func effectiveCategoryID(ad Ad, detail *ListingDetail) int {
	if ad.CategoryID != 0 {
		return ad.CategoryID
	}
	if detail != nil {
		if detail.CategoryID != 0 {
			return detail.CategoryID
		}
		if detail.Category.ID != 0 {
			return detail.Category.ID
		}
	}
	return 0
}

// ExtractTitleAreaM2 parses an explicit area in square metres from a title,
// ignoring M.2 storage specs (e.g. "256 M2 SSD").
func ExtractTitleAreaM2(title string) *float64 {
	cleaned := m2StorageTitleRe.ReplaceAllString(title, " ")
	m := titleAreaRe.FindStringSubmatch(cleaned)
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
	if !shouldExtractAreaM2(effectiveCategoryID(ad, detail)) {
		return nil, false
	}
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

// ExtractBalconyAreaM2 returns the declared balcony/terrace area in m² when
// present on the hydrated detail or enriched Ad.
func ExtractBalconyAreaM2(ad Ad, detail *ListingDetail) *float64 {
	if !shouldExtractAreaM2(effectiveCategoryID(ad, detail)) {
		return nil
	}
	if detail != nil {
		attrs := detail.TriStateAttributes()
		if v, ok := attrs["kvadratura-balkona"]; ok {
			if b := floatFromAny(v); b != nil && *b > 0 {
				return b
			}
		}
	}
	if ad.BalconyAreaM2 != nil && *ad.BalconyAreaM2 > 0 {
		return ad.BalconyAreaM2
	}
	return nil
}

// HasLargeTerraceInArea reports whether the declared balcony/terrace area is
// disproportionately large relative to total reported kvadrata (>=35% and >=15m²),
// indicating the terrace is included inside kvadrata and skews per-m² pricing.
func HasLargeTerraceInArea(area, balcony float64) bool {
	return balcony >= 15 && area > balcony && area-balcony >= 15 && balcony/area >= 0.35
}

// EffectiveDealAreaM2 returns the area in m² to benchmark in unit-price deals.
// When a large terrace is folded into kvadrata (e.g. a 140m² penthouse with a
// 78m² terrace), it benchmarks against indoor living area (area - balcony) so
// terrace-inflated listings are not misclassified as below-market deals.
func EffectiveDealAreaM2(ad Ad, detail *ListingDetail) (area *float64, mismatch bool, terraceAdjusted bool, balcony *float64) {
	area, mismatch = ExtractAreaM2(ad, detail)
	balcony = ExtractBalconyAreaM2(ad, detail)
	if area != nil && balcony != nil && HasLargeTerraceInArea(*area, *balcony) {
		indoor := round2(*area - *balcony)
		return &indoor, mismatch, true, balcony
	}
	return area, mismatch, false, balcony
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

func listingStringAttr(detail *ListingDetail, code string) string {
	if detail == nil {
		return ""
	}
	attrs := detail.TriStateAttributes()
	if v, ok := attrs[code]; ok {
		if s := stringFromAny(v); s != nil {
			return strings.TrimSpace(*s)
		}
	}
	return ""
}

// ListingCondition extracts the structured "stanje" attribute from a detail.
func ListingCondition(detail *ListingDetail) string {
	return listingStringAttr(detail, "stanje")
}

// ListingAddress extracts the structured "adresa" attribute from a detail.
func ListingAddress(detail *ListingDetail) string {
	return listingStringAttr(detail, "adresa")
}

// ListingRooms extracts the structured "broj-soba" attribute from a detail.
func ListingRooms(detail *ListingDetail) string {
	return listingStringAttr(detail, "broj-soba")
}

// ListingFloor extracts the structured "sprat" attribute from a detail.
func ListingFloor(detail *ListingDetail) string {
	return listingStringAttr(detail, "sprat")
}

// ListingFurnished extracts the structured "namjesten" attribute from a detail.
func ListingFurnished(detail *ListingDetail) string {
	return listingStringAttr(detail, "namjesten")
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
