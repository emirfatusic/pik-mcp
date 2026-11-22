package domain

import (
	"fmt"
	"math"
	"regexp"
	"sort"
	"strings"
	"time"
)

// HPToKW converts metric horsepower (KS/PS) to kilowatts (kW), rounded to the
// nearest integer.
func HPToKW(hp int) int {
	return int(math.Round(float64(hp) * 0.73549875))
}

// ResolvePowerBounds merges explicit kW bounds with optional HP (KS) bounds.
// Explicit kW bounds take precedence when both are provided.
func ResolvePowerBounds(minKW, maxKW, minHP, maxHP *int) (*int, *int) {
	if minKW == nil && minHP != nil {
		v := HPToKW(*minHP)
		minKW = &v
	}
	if maxKW == nil && maxHP != nil {
		v := HPToKW(*maxHP)
		maxKW = &v
	}
	return minKW, maxKW
}

// CanonicalFuel normalises common Bosnian and English fuel names to OLX values.
func CanonicalFuel(s string) string {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "petrol", "gasoline", "benzin":
		return "Benzin"
	case "diesel", "dizel":
		return "Dizel"
	case "gas", "lpg", "plin":
		return "Plin"
	case "hybrid", "hibrid":
		return "Hibrid"
	case "mild hibrid", "mild hybrid", "mild-hibrid", "mild-hybrid", "mhev":
		return "Mild Hibrid"
	case "plug in hibrid", "plug-in hibrid", "plug in hybrid", "plug-in hybrid", "phev":
		return "Plug in Hibrid"
	case "electric", "elektro", "ev":
		return "Elektro"
	}
	return strings.TrimSpace(s)
}

// CanonicalFuelList normalises a comma- or pipe-separated list of fuel names.
func CanonicalFuelList(s string) string {
	parts := splitFuelValues(s)
	if len(parts) == 0 {
		return ""
	}
	out := make([]string, len(parts))
	for i, p := range parts {
		out[i] = CanonicalFuel(p)
	}
	return strings.Join(out, ",")
}

func splitFuelValues(s string) []string {
	raw := strings.FieldsFunc(s, func(r rune) bool {
		return r == ',' || r == '|'
	})
	var out []string
	for _, r := range raw {
		if t := strings.TrimSpace(r); t != "" {
			out = append(out, t)
		}
	}
	return out
}

// MatchAnyFuel reports whether adFuel matches any comma/pipe-separated fuel
// specifier in filterFuel (after canonicalising aliases).
func MatchAnyFuel(adFuel, filterFuel string) bool {
	if adFuel == "" || filterFuel == "" {
		return true
	}
	for _, want := range splitFuelValues(filterFuel) {
		if sameText(adFuel, CanonicalFuel(want)) || sameText(adFuel, want) {
			return true
		}
	}
	return false
}

// GeoPoint is a resolved --near location.
type GeoPoint struct {
	Lat  float64
	Lon  float64
	Name string
}

// ListingFilters are the post-processing filters the search API cannot (or
// should not) be trusted to apply. Zero values mean "no filter".
type ListingFilters struct {
	Availability AvailabilityMode
	Fuel         string
	Transmission string
	MinYear      *int
	MaxYear      *int
	MinKM        *int
	MaxKM        *int
	MinPower     *int
	MaxPower     *int

	MinRAMGB  *int
	MaxRAMGB  *int
	MinSSDGB  *int
	CPU       string
	MinCPUGen *int
	RAMType   string

	SellerType     string
	MinPhotos      int
	HasPrice       bool
	HasDescription bool
	OnlyDiscounted bool
	MinDiscount    float64
	ExcludeNoise   bool
	ExcludeForeign bool
	StrictCity     bool
	TargetCities   []string
	OtherCities    []string
	DescContains   []string
	DescExcludes   []string
	TitleContains  []string
	ExcludeTitle   []string
	Require        []string
	Delivery       bool

	Near         *GeoPoint
	RadiusKM     float64
	CreatedSince *time.Time
	UpdatedSince *time.Time

	AttrChecks []AttributeFilter
}

// FilterResult is the outcome of applying ListingFilters.
type FilterResult struct {
	Ads     []Ad
	Removed int
	// Verified lists fields that were actually checked on every kept row.
	Verified map[string]bool
}

// ApplyFilters applies the client-side filters. details may be nil when no
// detail-dependent filter was requested. It also computes distance_km when
// Near is set, and copies detail-derived decision fields onto the ad.
func ApplyFilters(ads []Ad, details map[int]*ListingDetail, f ListingFilters) FilterResult {
	out := make([]Ad, 0, len(ads))
	verified := map[string]bool{}
	for i := range ads {
		ad := ads[i]
		d := details[ad.ID]
		if d != nil {
			mergeDetail(&ad, d)
		}
		if !keepAd(&ad, d, f, verified) {
			continue
		}
		out = append(out, ad)
	}
	return FilterResult{Ads: out, Removed: len(ads) - len(out), Verified: verified}
}

// ApplyPreDetailFilters runs card-level filters before detail hydration so
// listings excluded by price, availability, title, or noise never trigger
// redundant detail requests.
func ApplyPreDetailFilters(ads []Ad, f ListingFilters) FilterResult {
	// Clear detail-only fields on a copy so keepAd only evaluates card checks.
	pre := f
	pre.HasDescription = false
	pre.DescContains = nil
	pre.DescExcludes = nil
	pre.Require = nil
	pre.Delivery = false
	pre.UpdatedSince = nil
	pre.AttrChecks = nil
	return ApplyFilters(ads, nil, pre)
}

func keepAd(ad *Ad, d *ListingDetail, f ListingFilters, verified map[string]bool) bool {
	switch f.Availability {
	case AvailabilityAvailable:
		if IsInactiveStatus(ad.Status) {
			return false
		}
		if !IsRealEstateCategory(ad.CategoryID) && ad.AvailabilityKnown() && !ad.Available {
			return false
		}
		verified["available"] = true
	case AvailabilitySold:
		if IsRealEstateCategory(ad.CategoryID) {
			if !IsInactiveStatus(ad.Status) && !(ad.Status == "" && ad.AvailabilityKnown() && !ad.Available) {
				return false
			}
		} else if !IsInactiveStatus(ad.Status) && (!ad.AvailabilityKnown() || ad.Available) {
			return false
		}
		verified["available"] = true
	}

	if f.HasPrice {
		verified["has_price"] = true
		if ad.Price <= 0 {
			return false
		}
	}

	if f.Fuel != "" && ad.Fuel != "" {
		verified["fuel"] = true
		if !MatchAnyFuel(ad.Fuel, f.Fuel) {
			return false
		}
	}
	if f.Transmission != "" && ad.Transmission != "" {
		verified["transmission"] = true
		if !sameText(ad.Transmission, f.Transmission) {
			return false
		}
	}
	if f.MinYear != nil && ad.Year != nil {
		verified["year"] = true
		if *ad.Year < *f.MinYear {
			return false
		}
	}
	if f.MaxYear != nil && ad.Year != nil {
		verified["year"] = true
		if *ad.Year > *f.MaxYear {
			return false
		}
	}
	if f.MinKM != nil && ad.KM != nil {
		verified["km"] = true
		if *ad.KM < *f.MinKM {
			return false
		}
	}
	if f.MaxKM != nil && ad.KM != nil {
		verified["km"] = true
		if *ad.KM > *f.MaxKM {
			return false
		}
	}
	if f.MinPower != nil && ad.PowerKW != nil {
		verified["power"] = true
		if *ad.PowerKW < *f.MinPower {
			return false
		}
	}
	if f.MaxPower != nil && ad.PowerKW != nil {
		verified["power"] = true
		if *ad.PowerKW > *f.MaxPower {
			return false
		}
	}

	if f.MinRAMGB != nil || f.MaxRAMGB != nil || f.MinSSDGB != nil || f.CPU != "" || f.MinCPUGen != nil || f.RAMType != "" {
		tech := ad.Tech
		if tech == nil {
			tech = ExtractTechSpecs(*ad, d)
			if tech != nil {
				ad.Tech = tech
			}
		}
		if f.MinRAMGB != nil {
			verified["ram"] = true
			if tech == nil || tech.RAMGB == nil || *tech.RAMGB < *f.MinRAMGB {
				return false
			}
		}
		if f.MaxRAMGB != nil {
			verified["ram"] = true
			if tech == nil || tech.RAMGB == nil || *tech.RAMGB > *f.MaxRAMGB {
				return false
			}
		}
		if f.MinSSDGB != nil {
			verified["ssd"] = true
			if tech == nil || tech.SSDGB == nil || *tech.SSDGB < *f.MinSSDGB {
				return false
			}
		}
		if f.CPU != "" {
			verified["cpu"] = true
			if !MatchCPUFilter(tech, f.CPU) {
				return false
			}
		}
		if f.MinCPUGen != nil {
			verified["cpu_gen"] = true
			if !MatchMinCPUGen(tech, *f.MinCPUGen) {
				return false
			}
		}
		if f.RAMType != "" {
			verified["ram_type"] = true
			if !MatchRAMType(tech, f.RAMType) {
				return false
			}
		}
	}

	if f.SellerType != "" {
		verified["seller_type"] = true
		if !sameText(ad.SellerType(), f.SellerType) {
			return false
		}
	}
	if f.MinPhotos > 0 {
		verified["photos"] = true
		if len(ad.Images) < f.MinPhotos {
			return false
		}
	}
	if f.OnlyDiscounted {
		verified["discount"] = true
		if ad.DiscountPercent() <= 0 {
			return false
		}
	}
	if f.MinDiscount > 0 {
		verified["min_discount"] = true
		if ad.DiscountPercent() < f.MinDiscount {
			return false
		}
	}
	if f.ExcludeNoise {
		verified["exclude_noise"] = true
		if IsNoiseTitle(ad.Title) {
			return false
		}
		if ad.CategoryID == 39 && isLaptopCategoryNoiseTitle(ad.Title) {
			return false
		}
		if ad.CategoryID == 18 && ad.Year != nil && *ad.Year > time.Now().Year() {
			return false
		}
		if d != nil && hasDetailNoise(ad.CategoryID, d) {
			return false
		}
	}
	if f.ExcludeForeign {
		verified["exclude_foreign"] = true
		if IsForeignVehicle(*ad, d) {
			return false
		}
	}
	if f.StrictCity {
		verified["strict_city"] = true
		if MatchesWrongCity(*ad, d, f.TargetCities, f.OtherCities) {
			return false
		}
	}

	desc := ""
	if d != nil {
		desc = d.DescriptionText()
	}
	if f.HasDescription {
		verified["description"] = true
		if strings.TrimSpace(desc) == "" {
			return false
		}
	}
	haystack := NormaliseText(desc)
	for _, s := range f.DescContains {
		verified["desc_contains"] = true
		if !matchTextPattern(haystack, s) {
			return false
		}
	}
	for _, s := range f.DescExcludes {
		verified["desc_excludes"] = true
		if matchTextPattern(haystack, s) {
			return false
		}
	}
	title := NormaliseText(ad.Title)
	for _, s := range f.TitleContains {
		verified["title_contains"] = true
		if !matchTextPattern(title, s) {
			return false
		}
	}
	for _, s := range f.ExcludeTitle {
		verified["exclude_title"] = true
		if matchTextPattern(title, s) {
			return false
		}
	}
	if f.Delivery {
		verified["delivery"] = true
		if d == nil || !d.HasDelivery() {
			return false
		}
	}
	for _, want := range f.Require {
		verified["equipment"] = true
		if d == nil || !d.HasEquipment(want) {
			return false
		}
	}
	for _, chk := range f.AttrChecks {
		verified[chk.Descriptor.Code] = true
		if !chk.MatchDetail(d) {
			return false
		}
	}
	if f.CreatedSince != nil {
		verified["created"] = true
		if ad.Date < f.CreatedSince.Unix() {
			return false
		}
	}
	if f.UpdatedSince != nil {
		verified["updated"] = true
		if d == nil || d.Additional.UpdatedAt < f.UpdatedSince.Unix() {
			return false
		}
	}

	if f.Near != nil {
		verified["distance"] = true
		lat, lon, ok := adCityCoords(*ad)
		if !ok {
			return false
		}
		dist := HaversineKM(f.Near.Lat, f.Near.Lon, lat, lon)
		ad.DistanceKM = &dist
		if f.RadiusKM > 0 && dist > f.RadiusKM {
			return false
		}
	}
	return true
}

func adCityCoords(ad Ad) (float64, float64, bool) {
	if ad.CityLat != 0 || ad.CityLon != 0 {
		return ad.CityLat, ad.CityLon, true
	}
	return 0, 0, false
}

func isExplicitTrue(v any) bool {
	switch t := v.(type) {
	case bool:
		return t
	case string:
		s := strings.TrimSpace(t)
		// Checkbox attributes are booleans, but some "equipment" fields
		// (notably klima) are enums. A non-empty enum value is an explicit
		// declaration that the car has the equipment, not a missing value.
		return s != "" && !strings.EqualFold(s, "false") && s != "0"
	case float64:
		return t == 1
	case int:
		return t == 1
	}
	return false
}

// mergeDetail copies decision fields from a hydrated detail onto a card.
func mergeDetail(ad *Ad, d *ListingDetail) {
	attrs := d.TriStateAttributes()
	if v, ok := attrs["godiste"]; ok {
		if i := intFromAny(v); i != nil {
			ad.Year = i
		}
	}
	if v, ok := attrs["kilometra-a"]; ok {
		if i := intFromAny(v); i != nil {
			ad.KM = i
		}
	}
	if v, ok := attrs["gorivo"]; ok {
		if s := stringFromAny(v); s != nil {
			ad.Fuel = strings.ToLower(*s)
		}
	}
	if v, ok := attrs["kubikaza"]; ok {
		if f := floatFromAny(v); f != nil {
			n := NormalizeEngineCC(*f)
			ad.EngineCC = &n
		}
	}
	if v, ok := attrs["kilovata-kw"]; ok {
		ad.PowerKW = intFromAny(v)
	}
	if ad.PowerKW == nil {
		if v, ok := attrs["konjskih-snaga"]; ok {
			if hp := intFromAny(v); hp != nil && *hp > 0 {
				kw := HPToKW(*hp)
				ad.PowerKW = &kw
			}
		}
	}
	if v, ok := attrs["transmisija"]; ok {
		if s := stringFromAny(v); s != nil {
			ad.Transmission = *s
		}
	}
	if v, ok := attrs["tip"]; ok {
		if s := stringFromAny(v); s != nil {
			ad.Body = *s
		}
	}
	if v, ok := attrs["broj-vrata"]; ok {
		if s := stringFromAny(v); s != nil {
			ad.Doors = *s
		}
	}
	if v, ok := attrs["registrovan-do"]; ok {
		if s := stringFromAny(v); s != nil {
			ad.RegisteredUntil = *s
		}
	}
	if v, ok := attrs["registrovan"]; ok {
		if b, ok := v.(bool); ok {
			ad.Registered = &b
		}
	}
	if d.User.Username != "" {
		ad.SellerUsername = d.User.Username
	}
	if d.Brand.ID != 0 && ad.BrandID == 0 {
		ad.BrandID = d.Brand.ID
	}
	if d.Brand.Name != "" {
		ad.BrandName = d.Brand.Name
	}
	if d.ModelID != 0 {
		ad.ModelID = d.ModelID
	} else if d.Model.ID != 0 {
		ad.ModelID = d.Model.ID
	}
	if d.Model.Name != "" {
		ad.ModelName = d.Model.Name
	}
	if ad.CategoryID == 0 {
		if d.CategoryID != 0 {
			ad.CategoryID = d.CategoryID
		} else if d.Category.ID != 0 {
			ad.CategoryID = d.Category.ID
		}
	}
	if d.Status != "" {
		ad.Status = d.Status
	}
	ad.Available = d.IsAvailable()
	if len(d.Images) > 0 {
		ad.Images = d.Images
	}
	if area, mismatch := ExtractAreaM2(*ad, d); area != nil {
		ad.AreaM2 = area
		ad.AreaMismatch = mismatch
	}
	if pm2 := PricePerM2(*ad, d); pm2 != nil {
		ad.PricePerM2 = pm2
	}
	techCatID := ad.CategoryID
	if techCatID == 0 && d != nil {
		techCatID = d.Category.ID
	}
	if IsTechCategory(techCatID) {
		ad.Tech = ExtractTechSpecs(*ad, d)
	}
}

// SortAds sorts in place by the requested field. Unknown values sort last.
func SortAds(ads []Ad, field, order string) {
	less := func(a, b Ad) bool { return false }
	switch field {
	case SortByPrice:
		less = func(a, b Ad) bool { return a.Price < b.Price }
	case SortByPricePerM2, "pm2":
		less = func(a, b Ad) bool {
			if a.PricePerM2 == nil || b.PricePerM2 == nil {
				return a.PricePerM2 != nil && b.PricePerM2 == nil
			}
			return *a.PricePerM2 < *b.PricePerM2
		}
	case SortByYear:
		less = func(a, b Ad) bool {
			if a.Year == nil || b.Year == nil {
				return a.Year != nil && b.Year == nil
			}
			return *a.Year < *b.Year
		}
	case SortByKM, "kilometra-a":
		less = func(a, b Ad) bool {
			if a.KM == nil || b.KM == nil {
				return a.KM != nil && b.KM == nil
			}
			return *a.KM < *b.KM
		}
	case SortByDistance:
		less = func(a, b Ad) bool {
			if a.DistanceKM == nil || b.DistanceKM == nil {
				return a.DistanceKM != nil && b.DistanceKM == nil
			}
			return *a.DistanceKM < *b.DistanceKM
		}
	case SortByCreatedAt, SortByRenewedAt, "created":
		less = func(a, b Ad) bool { return a.Date < b.Date }
	case SortByDiscount:
		less = func(a, b Ad) bool { return a.DiscountPercent() < b.DiscountPercent() }
	default:
		return
	}
	if order == SortOrderDesc {
		sort.SliceStable(ads, func(i, j int) bool { return less(ads[j], ads[i]) })
		return
	}
	sort.SliceStable(ads, func(i, j int) bool { return less(ads[i], ads[j]) })
}

func sameText(a, b string) bool { return NormaliseText(a) == NormaliseText(b) }

// ValidateTextPattern validates a plain substring, word:<term>, or /regex/ / re:regex pattern.
func ValidateTextPattern(pattern string) error {
	raw, isRegex := extractRegexPattern(pattern)
	if !isRegex {
		return nil
	}
	if raw == "" {
		return fmt.Errorf("empty regex or word pattern %q", pattern)
	}
	if _, err := regexp.Compile("(?i)" + foldDiacritics(raw)); err != nil {
		return fmt.Errorf("invalid regex %q: %w", pattern, err)
	}
	return nil
}

func matchTextPattern(normalisedText, pattern string) bool {
	if raw, isRegex := extractRegexPattern(pattern); isRegex {
		re, err := regexp.Compile("(?i)" + foldDiacritics(raw))
		if err != nil {
			return false
		}
		return re.MatchString(normalisedText)
	}
	return strings.Contains(normalisedText, NormaliseText(pattern))
}

func extractRegexPattern(pattern string) (string, bool) {
	if len(pattern) >= 2 && strings.HasPrefix(pattern, "/") && strings.HasSuffix(pattern, "/") {
		return pattern[1 : len(pattern)-1], true
	}
	if strings.HasPrefix(pattern, "re:") {
		return strings.TrimPrefix(pattern, "re:"), true
	}
	if strings.HasPrefix(pattern, "word:") {
		word := NormaliseText(strings.TrimPrefix(pattern, "word:"))
		if word == "" {
			return "", true
		}
		return `\b` + regexp.QuoteMeta(word) + `\b`, true
	}
	return pattern, false
}

var diacriticReplacer = strings.NewReplacer(
	"č", "c", "ć", "c", "ž", "z", "š", "s", "đ", "d",
	"Č", "C", "Ć", "C", "Ž", "Z", "Š", "S", "Đ", "D",
)

func foldDiacritics(s string) string {
	return diacriticReplacer.Replace(s)
}

var noiseTitleTerms = []string{
	"replika", "kopija", "klon",
	"za dijelove", "u dijelove", "za djelove", "u djelove",
	"neispravn", "pokvaren", "razbijen", "polomljen",
	"ostecen", "ne radi", "crkao", "crko",
	"kupujem", "trazim stan", "trazim kucu",
	"rezervisano", "reserved", "prodato", "prodano",
	"stranac", "strane tablice", "neocarinjen", "nije ocarinjen",
	"bez papira", "havarisan", "karambol", "udaren",
}

var foreignVehicleTerms = []string{
	"stranac", "strane tablice", "stranim tablicama",
	"neocarinjen", "nije ocarinjen", "potrebno uradit carinu", "potrebno uraditi carinu",
	"uraditi carinu", "uradit carinu", "bez papira", "bez carine",
	"njemackim tablicama", "svicarskim tablicama", "austrijskim tablicama", "slovenskim tablicama",
}

var vehicleDetailNoiseTerms = []string{
	"za dijelove", "u dijelovima", "za djelove", "u djelovima",
	"samo za dijelove", "havarisan", "karambol", "udaren",
	"stranac", "strane tablice", "neocarinjen", "nije ocarinjen", "bez papira",
}

// generalDetailNoiseTerms catches broken/parts-only descriptions on hydrated
// non-vehicle listings (e.g. electronics/laptops) while avoiding terms that
// collide with common seller boilerplate (e.g. "ne radimo zamjene").
var generalDetailNoiseTerms = []string{
	"za dijelove", "u dijelovima", "u dijelove", "za djelove", "u djelovima", "u djelove",
	"samo za dijelove", "neispravn", "pokvaren",
	"ne pali", "ne moze da se upali", "nisam uspio da ga upalim", "ne mogu da ga upalim",
	"pukao ekran", "slomljen ekran", "napukao ekran", "razbijen ekran",
}

var (
	laptopDockWordRe      = regexp.MustCompile(`\bdock(?:ing)?\b`)
	laptopSpecIndicatorRe = regexp.MustCompile(`\b(?:laptop|notebook|i[3579]|ryzen|ram|ssd|nvme|hdd|\d{1,2}gb)\b`)
	laptopDockBundleRe    = regexp.MustCompile(`(?:\+|sa|uz|with)[\s-]+dock`)
)

// isLaptopCategoryNoiseTitle filters out standalone docking stations and
// Android tablets frequently miscategorized under Laptops (category 39).
func isLaptopCategoryNoiseTitle(title string) bool {
	norm := NormaliseText(title)
	if strings.Contains(norm, NormaliseText("android tablet")) && !strings.Contains(norm, "laptop") {
		return true
	}
	if laptopDockWordRe.MatchString(norm) && !laptopDockBundleRe.MatchString(norm) && !laptopSpecIndicatorRe.MatchString(norm) {
		return true
	}
	return false
}

// IsNoiseTitle reports whether a listing title matches common replica, broken,
// foreign-plate, or parts-only noise terms (ignoring negated phrases like "nije udaren").
func IsNoiseTitle(title string) bool {
	norm := NormaliseText(title)
	for _, term := range noiseTitleTerms {
		if containsUnnegated(norm, NormaliseText(term)) {
			return true
		}
	}
	return false
}

// IsForeignVehicle reports whether a vehicle ad or its hydrated detail indicates
// an un-customs-cleared or foreign-plate listing ("stranac").
func IsForeignVehicle(ad Ad, d *ListingDetail) bool {
	if ad.CategoryID != 0 && ad.CategoryID != 18 && ad.CategoryID != 20 && ad.CategoryID != 1040 {
		return false
	}
	normTitle := NormaliseText(ad.Title)
	for _, term := range foreignVehicleTerms {
		if containsUnnegated(normTitle, NormaliseText(term)) {
			return true
		}
	}
	if d == nil {
		return false
	}
	attrs := d.TriStateAttributes()
	if b, ok := attrs["strane-tablice"].(bool); ok && b {
		return true
	}
	normDesc := NormaliseText(d.DescriptionText())
	for _, term := range foreignVehicleTerms {
		if containsUnnegated(normDesc, NormaliseText(term)) {
			return true
		}
	}
	return false
}

func hasDetailNoise(catID int, d *ListingDetail) bool {
	if d == nil {
		return false
	}
	if catID == 0 {
		catID = d.CategoryID
	}
	normDesc := NormaliseText(d.DescriptionText())
	if catID != 18 && catID != 20 && catID != 1040 {
		for _, term := range generalDetailNoiseTerms {
			if containsUnnegated(normDesc, NormaliseText(term)) {
				return true
			}
		}
		return false
	}
	attrs := d.TriStateAttributes()
	if b, ok := attrs["udaren"].(bool); ok && b {
		return true
	}
	if b, ok := attrs["strane-tablice"].(bool); ok && b {
		return true
	}
	for _, term := range vehicleDetailNoiseTerms {
		if containsUnnegated(normDesc, NormaliseText(term)) {
			return true
		}
	}
	return false
}

func containsUnnegated(normText, normTerm string) bool {
	if normTerm == "" {
		return false
	}
	negations := []string{"nije-", "nisu-", "nema-", "bez-", "nije ", "nisu ", "nema ", "bez "}
	offset := 0
	for {
		idx := strings.Index(normText[offset:], normTerm)
		if idx < 0 {
			return false
		}
		pos := offset + idx
		// Ensure term starts at a token boundary when checking negation.
		if pos == 0 || normText[pos-1] == '-' || normText[pos-1] == ' ' || normText[pos-1] == '\n' || normText[pos-1] == ',' || normText[pos-1] == '.' {
			prefix := normText[:pos]
			negated := false
			for _, neg := range negations {
				if strings.HasSuffix(prefix, neg) {
					// Do not treat "nije" as negating phrases that naturally mean broken/foreign (e.g. "nije ocarinjen").
					if !strings.HasPrefix(normTerm, "nije-") && !strings.HasPrefix(normTerm, "bez-") && !strings.HasPrefix(normTerm, "ne-") &&
						!strings.HasPrefix(normTerm, "nije ") && !strings.HasPrefix(normTerm, "bez ") && !strings.HasPrefix(normTerm, "ne ") {
						negated = true
						break
					}
				}
			}
			if !negated {
				return true
			}
		} else {
			prev := normText[pos-1]
			if prev < 'a' || prev > 'z' {
				return true
			}
		}
		offset = pos + len(normTerm)
	}
}
