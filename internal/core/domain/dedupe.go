package domain

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
)

// DedupeOptions configures optional duplicate matching rules.
type DedupeOptions struct {
	// CrossSeller also groups listings from different sellers (e.g. multiple
	// real-estate agencies) in the same category and city with matching area
	// and price within 3%.
	CrossSeller bool
}

// DedupeResult is the outcome of duplicate grouping.
type DedupeResult struct {
	Ads    []Ad
	Groups int
	Hidden int
}

// Dedupe groups ads that look like the same vehicle and marks every
// non-canonical ad with DuplicateOf. Unless showAll is true, only canonical
// rows are returned.
//
// Heuristics (in order):
//   - same brand, same year and mileage within 1%, and title token similarity
//     >= 0.5;
//   - same seller and title similarity >= 0.8;
//   - shared image URL and title similarity >= 0.5.
func Dedupe(ads []Ad, showAll bool) DedupeResult {
	return DedupeWithOptions(ads, showAll, DedupeOptions{})
}

// DedupeWithOptions groups duplicate ads using the standard heuristics plus
// any enabled DedupeOptions.
func DedupeWithOptions(ads []Ad, showAll bool, opts DedupeOptions) DedupeResult {
	canonical := make(map[int]int) // ad index -> canonical index
	groups := 0
	for i := 0; i < len(ads); i++ {
		if _, done := canonical[i]; done {
			continue
		}
		// The canonical row of a group is the cheapest, then the one with
		// the most photos. Start with i and collect matches.
		group := []int{i}
		for j := i + 1; j < len(ads); j++ {
			if _, done := canonical[j]; done {
				continue
			}
			if !sameListing(ads[i], ads[j], opts) {
				continue
			}
			group = append(group, j)
		}
		if len(group) < 2 {
			continue
		}
		groups++
		best := group[0]
		for _, idx := range group[1:] {
			if betterCanonical(ads[idx], ads[best]) {
				best = idx
			}
		}
		for _, idx := range group {
			canonical[idx] = best
			if idx == best {
				continue
			}
			id := ads[best].ID
			ads[idx].DuplicateOf = &id
		}
	}
	if showAll {
		return DedupeResult{Ads: ads, Groups: groups}
	}
	out := make([]Ad, 0, len(ads)-groups)
	hidden := 0
	for _, ad := range ads {
		if ad.DuplicateOf != nil {
			hidden++
			continue
		}
		out = append(out, ad)
	}
	return DedupeResult{Ads: out, Groups: groups, Hidden: hidden}
}

func betterCanonical(a, b Ad) bool {
	if a.Price != b.Price {
		return a.Price < b.Price
	}
	if len(a.Images) != len(b.Images) {
		return len(a.Images) > len(b.Images)
	}
	return len(a.Title) > len(b.Title)
}

func sameListing(a, b Ad, opts DedupeOptions) bool {
	if sameVehicle(a, b) {
		return true
	}
	if opts.CrossSeller && sameRealEstateCrossSeller(a, b) {
		return true
	}
	return false
}

func sameRealEstateCrossSeller(a, b Ad) bool {
	if a.CategoryID == 0 || a.CategoryID != b.CategoryID {
		return false
	}
	if !IsRealEstateCategory(a.CategoryID) {
		return false
	}
	if a.CityID == 0 || a.CityID != b.CityID {
		return false
	}
	areaA, _ := ExtractAreaM2(a, nil)
	areaB, _ := ExtractAreaM2(b, nil)
	if areaA == nil || areaB == nil || *areaA <= 0 || *areaB <= 0 {
		return false
	}
	if math.Abs(*areaA-*areaB) > 1.5 {
		return false
	}
	if a.Price <= 0 || b.Price <= 0 {
		return false
	}
	maxPrice := math.Max(a.Price, b.Price)
	if math.Abs(a.Price-b.Price)/maxPrice > 0.03 {
		return false
	}
	if a.Address != "" && b.Address != "" && addressesConflict(a.Address, b.Address, a.CityName, b.CityName) {
		return false
	}
	if a.Floor != "" && b.Floor != "" && normaliseFloor(a.Floor) != normaliseFloor(b.Floor) {
		return false
	}
	if a.Rooms != "" && b.Rooms != "" && NormaliseText(a.Rooms) != NormaliseText(b.Rooms) {
		return false
	}
	if a.Furnished != "" && b.Furnished != "" && NormaliseText(a.Furnished) != NormaliseText(b.Furnished) {
		return false
	}
	if a.Condition != "" && b.Condition != "" && NormaliseText(a.Condition) != NormaliseText(b.Condition) {
		return false
	}
	if rA, rB := effectiveRoomBucket(a), effectiveRoomBucket(b); rA != "" && rB != "" && rA != rB {
		return false
	}
	return true
}

var addressStopWords = map[string]bool{
	"bb": true, "ul": true, "ulica": true, "br": true, "broj": true,
	"bih": true, "grad": true, "bosna": true, "hercegovina": true, "naselje": true,
}

func addressTokens(addr string, cityNames ...string) []string {
	citySet := make(map[string]bool)
	for _, c := range cityNames {
		for _, tok := range strings.Fields(NormaliseText(c)) {
			citySet[tok] = true
		}
	}
	norm := NormaliseText(addr)
	norm = strings.NewReplacer(",", " ", ".", " ", "-", " ", "/", " ", "(", " ", ")", " ").Replace(norm)
	var out []string
	for _, tok := range strings.Fields(norm) {
		if len([]rune(tok)) < 2 || addressStopWords[tok] || citySet[tok] {
			continue
		}
		if _, err := strconv.Atoi(tok); err == nil {
			continue
		}
		out = append(out, tok)
	}
	return out
}

func addressesConflict(a, b, cityA, cityB string) bool {
	ta := addressTokens(a, cityA, cityB)
	tb := addressTokens(b, cityA, cityB)
	if len(ta) == 0 || len(tb) == 0 {
		return false
	}
	setA := make(map[string]bool, len(ta))
	for _, tok := range ta {
		setA[tok] = true
	}
	for _, tok := range tb {
		if setA[tok] {
			return false
		}
	}
	return true
}

func normaliseFloor(s string) string {
	return strings.TrimRight(strings.TrimSpace(NormaliseText(s)), ".")
}

var roomBucketWords = []string{
	"garsonjera", "jednosoban", "jednoiposoban", "dvosoban", "dvoiposoban",
	"trosoban", "cetverosoban", "cetvorosoban", "petosoban",
}

func effectiveRoomBucket(ad Ad) string {
	if ad.Rooms != "" {
		if b := titleRoomBucket(ad.Rooms); b != "" {
			return b
		}
		return NormaliseText(ad.Rooms)
	}
	return titleRoomBucket(ad.Title)
}

func titleRoomBucket(title string) string {
	norm := NormaliseText(title)
	for _, tok := range strings.Fields(strings.NewReplacer(",", " ", ".", " ", "-", " ", "/", " ").Replace(norm)) {
		for _, rw := range roomBucketWords {
			if tok == rw {
				if rw == "cetvorosoban" {
					return "cetverosoban"
				}
				return rw
			}
		}
	}
	return ""
}

func sameVehicle(a, b Ad) bool {
	if a.ID == b.ID {
		return true
	}
	// Two ads that disagree on the model year are not the same car, even
	// when a seller reused the same title/photos.
	if a.Year != nil && b.Year != nil && *a.Year != *b.Year {
		return false
	}
	titleSim := titleSimilarity(a.Title, b.Title)
	sameBrand := a.BrandID != 0 && a.BrandID == b.BrandID
	yearKM := sameYearKM(a, b)

	if sameBrand && yearKM && titleSim >= 0.5 {
		return true
	}
	if a.UserID != 0 && a.UserID == b.UserID && titleSim >= 0.8 {
		return true
	}
	if sharesImage(a, b) && titleSim >= 0.5 {
		return true
	}
	return false
}

func sameYearKM(a, b Ad) bool {
	if a.Year == nil || b.Year == nil || a.KM == nil || b.KM == nil {
		return false
	}
	if *a.Year != *b.Year {
		return false
	}
	diff := float64(abs(*a.KM - *b.KM))
	base := float64(max(*a.KM, *b.KM))
	if base == 0 {
		return *a.KM == *b.KM
	}
	return diff/base <= 0.01
}

func abs(i int) int {
	if i < 0 {
		return -i
	}
	return i
}

func sharesImage(a, b Ad) bool {
	if len(a.Images) == 0 || len(b.Images) == 0 {
		return false
	}
	seen := make(map[string]struct{}, len(a.Images))
	for _, img := range a.Images {
		seen[img] = struct{}{}
	}
	for _, img := range b.Images {
		if _, ok := seen[img]; ok {
			return true
		}
	}
	return false
}

var titleStopWords = map[string]bool{
	"od": true, "do": true, "za": true, "sa": true, "bez": true, "god": true,
	"godina": true, "godine": true, "km": true, "kilometara": true, "eur": true,
	"kmh": true, "prvi": true, "drugi": true, "treci": true, "vlasnik": true,
	"vlasnika": true, "registrovan": true, "registrovana": true, "prodaja": true,
	"prodajem": true, "hitno": true, "novo": true, "nov": true, "stanje": true,
}

func titleTokens(s string) []string {
	n := NormaliseText(s)
	n = strings.NewReplacer("(", " ", ")", " ", "/", " ", ",", " ", ".", " ", "-", " ").Replace(n)
	var out []string
	for _, f := range strings.Fields(n) {
		if len([]rune(f)) < 2 || titleStopWords[f] {
			continue
		}
		if _, err := strconv.Atoi(f); err == nil {
			continue
		}
		out = append(out, f)
	}
	sort.Strings(out)
	return out
}

func titleSimilarity(a, b string) float64 {
	ta, tb := titleTokens(a), titleTokens(b)
	if len(ta) == 0 || len(tb) == 0 {
		return 0
	}
	set := make(map[string]struct{}, len(ta))
	for _, t := range ta {
		set[t] = struct{}{}
	}
	inter := 0
	seen := map[string]bool{}
	for _, t := range tb {
		if _, ok := set[t]; ok && !seen[t] {
			inter++
			seen[t] = true
		}
	}
	union := len(ta) + len(tb) - inter
	if union == 0 {
		return 0
	}
	return float64(inter) / float64(union)
}

// FacetValue is one bucket of a facet.
type FacetValue struct {
	Value string `json:"value"`
	Count int    `json:"count"`
}

// Facet is a named group of counts.
type Facet struct {
	Name   string       `json:"name"`
	Values []FacetValue `json:"values"`
}

// ValidateFacetFields normalises, deduplicates, and validates facet field names.
// Entries may be comma-separated. Unknown fields return an error so callers do
// not silently produce "unknown" buckets.
func ValidateFacetFields(raw []string) ([]string, error) {
	allowed := map[string]bool{
		"brand": true, "fuel": true, "gorivo": true, "year": true, "godiste": true,
		"city": true, "grad": true, "seller": true, "user_type": true,
		"state": true, "stanje": true, "km": true, "kilometraza": true, "price": true,
	}
	var out []string
	seen := make(map[string]bool)
	for _, entry := range raw {
		for _, part := range strings.Split(entry, ",") {
			field := strings.ToLower(strings.TrimSpace(part))
			if field == "" {
				continue
			}
			if !allowed[field] {
				return nil, fmt.Errorf("unknown facet field %q (use brand, fuel, year, city, seller, state, km or price)", strings.TrimSpace(part))
			}
			if !seen[field] {
				seen[field] = true
				out = append(out, field)
			}
		}
	}
	return out, nil
}

// Facets aggregates the given fields: brand, fuel, year, city, seller, state, km, price.
func Facets(ads []Ad, fields []string) []Facet {
	var out []Facet
	for _, field := range fields {
		counts := map[string]int{}
		for _, ad := range ads {
			v := facetValue(ad, field)
			if v == "" {
				v = "unknown"
			}
			counts[v]++
		}
		f := Facet{Name: field}
		for v, c := range counts {
			f.Values = append(f.Values, FacetValue{Value: v, Count: c})
		}
		sort.Slice(f.Values, func(i, j int) bool {
			if f.Values[i].Count != f.Values[j].Count {
				return f.Values[i].Count > f.Values[j].Count
			}
			return f.Values[i].Value < f.Values[j].Value
		})
		out = append(out, f)
	}
	return out
}

func facetValue(ad Ad, field string) string {
	switch field {
	case "brand":
		if ad.BrandName != "" {
			return ad.BrandName
		}
		if ad.BrandID != 0 {
			return "#" + strconv.Itoa(ad.BrandID)
		}
	case "fuel", "gorivo":
		return ad.Fuel
	case "year", "godiste":
		if ad.Year != nil {
			return strconv.Itoa(*ad.Year)
		}
	case "city", "grad":
		return ad.CityName
	case "seller", "user_type":
		return ad.SellerType()
	case "state", "stanje":
		return ad.State
	case "km", "kilometraza":
		if ad.KM != nil {
			switch {
			case *ad.KM < 50000:
				return "<50.000"
			case *ad.KM < 100000:
				return "50.000-99.999"
			case *ad.KM < 150000:
				return "100.000-149.999"
			case *ad.KM < 200000:
				return "150.000-199.999"
			default:
				return "200.000+"
			}
		}
	case "price":
		switch {
		case ad.Price < 3000:
			return "<3.000"
		case ad.Price < 5000:
			return "3.000-4.999"
		case ad.Price < 10000:
			return "5.000-9.999"
		case ad.Price < 20000:
			return "10.000-19.999"
		default:
			return "20.000+"
		}
	}
	return ""
}
