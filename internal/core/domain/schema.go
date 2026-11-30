package domain

import (
	"fmt"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// SchemaVersion is the version of every machine-readable document the CLI
// and the MCP server emit. Bump only with a documented breaking change.
const SchemaVersion = 1

// PriceInfo is the stable price object shared by search rows and details.
type PriceInfo struct {
	Amount         float64  `json:"amount"`
	Currency       string   `json:"currency"`
	AmountEUR      float64  `json:"amount_eur"`
	Regular        *float64 `json:"regular"`
	Discounted     *float64 `json:"discounted"`
	DiscountEndsAt *string  `json:"discount_ends_at"`
	HasDiscount    bool     `json:"has_discount"`
	Display        string   `json:"display,omitempty"`
	PriceMax       *float64 `json:"price_max,omitempty"`
	SearchAmount   *float64 `json:"search_amount,omitempty"`
	ByAgreement    bool     `json:"by_agreement,omitempty"`
	Confirmed      *bool    `json:"confirmed,omitempty"`
	PriceUpdatedAt *string  `json:"price_updated_at,omitempty"`
	// PriceUpdatedAtSource is "price_history" or "created_at_fallback".
	PriceUpdatedAtSource string `json:"price_updated_at_source,omitempty"`
	FetchedAt      *string  `json:"fetched_at,omitempty"`
	Warning        string   `json:"warning,omitempty"`
}

// CityInfo is the stable city object.
type CityInfo struct {
	ID       int      `json:"id"`
	Name     string   `json:"name"`
	CantonID int      `json:"canton_id"`
	Canton   string   `json:"canton,omitempty"`
	Lat      *float64 `json:"lat"`
	Lon      *float64 `json:"lon"`
}

// SellerInfo is the stable seller object.
type SellerInfo struct {
	Type            string  `json:"type"`
	Username        string  `json:"username,omitempty"`
	ID              int     `json:"id,omitempty"`
	PhoneVerified   *bool   `json:"phone_verified,omitempty"`
	AvgResponseTime *int    `json:"avg_response_time,omitempty"`
	DeliveryEnabled *bool   `json:"delivery_enabled,omitempty"`
	Medals          []Medal `json:"medals,omitempty"`
}

// SearchItem is schema v1 for one search row.
type SearchItem struct {
	SchemaVersion   int        `json:"schema_version"`
	ID              int        `json:"id"`
	URL             string     `json:"url"`
	Title           string     `json:"title"`
	Price           PriceInfo  `json:"price"`
	Category        *Ref       `json:"category,omitempty"`
	Brand           *Ref       `json:"brand,omitempty"`
	Model           *Ref       `json:"model,omitempty"`
	Year            *int       `json:"year"`
	KM              *int       `json:"km"`
	Fuel            *string    `json:"fuel"`
	EngineCC        *float64   `json:"engine_cc"`
	PowerKW         *int       `json:"power_kw"`
	Transmission    *string    `json:"transmission"`
	Body            *string    `json:"body"`
	Doors           *string    `json:"doors"`
	RegisteredUntil *string    `json:"registered_until"`
	Registered      *bool      `json:"registered,omitempty"`
	CustomsCleared  *bool      `json:"customs_cleared"`
	City            *CityInfo  `json:"city"`
	DistanceKM      *float64   `json:"distance_km"`
	AreaM2          *float64   `json:"area_m2,omitempty"`
	BalconyAreaM2   *float64   `json:"balcony_area_m2,omitempty"`
	PricePerM2      *float64   `json:"price_per_m2,omitempty"`
	Tech            *TechSpecs `json:"tech,omitempty"`
	Available       bool       `json:"available"`
	IsSponsored     bool       `json:"is_sponsored,omitempty"`
	Status          string     `json:"status"`
	ListingType     string     `json:"listing_type"`
	State           string     `json:"state"`
	Seller          SellerInfo `json:"seller"`
	MainImageURL    string     `json:"main_image_url,omitempty"`
	Images          []string   `json:"images"`
	PhotoCount      int        `json:"photo_count"`
	CreatedAt          *string              `json:"created_at"`
	UpdatedAt          *string              `json:"updated_at"`
	BumpedAt           *string              `json:"bumped_at,omitempty"`
	RefreshedAt        *string              `json:"refreshed_at,omitempty"`
	LastSeenAt         *string              `json:"last_seen_at,omitempty"`
	FetchedAt          *string              `json:"fetched_at,omitempty"`
	FromCache          *bool                `json:"from_cache,omitempty"`
	DetailsFetched     *bool                `json:"details_fetched,omitempty"`
	VerifiedActive     *bool                `json:"verified_active,omitempty"`
	AvailabilitySource string               `json:"availability_source,omitempty"`
	DuplicateOf        *int                 `json:"duplicate_of"`
	SimilarityScore    *float64             `json:"similarity_score,omitempty"`
	Delivery           *bool                `json:"delivery,omitempty"`
	FieldFacts         map[string]FieldFact `json:"field_facts,omitempty"`
	Warnings           []string             `json:"warnings,omitempty"`
	DescriptionSnippet string               `json:"description_snippet,omitempty"`
	Detail             *DetailDoc           `json:"detail"`
}

// SearchDocument is the one-document output of `search --json`.
type SearchDocument struct {
	SchemaVersion       int            `json:"schema_version"`
	FetchedAt           string         `json:"fetched_at,omitempty"`
	FromCache           *bool          `json:"from_cache,omitempty"`
	Source              string         `json:"source,omitempty"`
	AuthoritativeSource string         `json:"authoritative_source,omitempty"`
	Items               []SearchItem   `json:"items"`
	Meta                PageStats      `json:"meta"`
	Filters             []FilterReport `json:"filters,omitempty"`
	Facets              []Facet        `json:"facets,omitempty"`
	Warnings            []string       `json:"warnings,omitempty"`
}

// ShowDocument is the envelope output of `show --envelope --json`.
type ShowDocument struct {
	SchemaVersion int          `json:"schema_version"`
	Items         []*DetailDoc `json:"items"`
}

// PriceHistory is the discount state object of a detail.
//
// Deprecated: despite its name it holds only the current discount state (the
// same values as the price block). The listing's price history is
// price_changes. Kept unchanged for schema-v1 compatibility; to be removed in
// a later release.
type PriceHistory struct {
	Regular     *float64 `json:"regular"`
	Discounted  *float64 `json:"discounted"`
	EndsAt      *string  `json:"ends_at"`
	HasDiscount bool     `json:"has_discount"`
}

// PriceChangeEntry is one historical price change recorded by PIK on a
// listing. PIK records the price that was replaced at ChangedAt; Price keeps
// that value for compatibility and FromPrice/ToPrice spell the change out.
type PriceChangeEntry struct {
	Price           float64  `json:"price"`
	AmountEUR       float64  `json:"amount_eur"`
	ChangedAt       *string  `json:"changed_at,omitempty"`
	FromPrice       float64  `json:"from_price"`
	ToPrice         *float64 `json:"to_price"`
	FromByAgreement bool     `json:"from_by_agreement,omitempty"`
	ToByAgreement   bool     `json:"to_by_agreement,omitempty"`
	PossibleTypo    bool     `json:"possible_typo,omitempty"`
}

// priceTypoRatio flags a change whose prices differ by this factor or more as
// a likely typo (an extra or missing zero).
const priceTypoRatio = 5.0

// BuildPriceChanges turns PIK's price_history (newest first, each entry the
// price before the change) into chronological from/to entries. The newest
// change ends at the current price.
func BuildPriceChanges(changes []PriceChange, current PriceInfo) []PriceChangeEntry {
	sorted := append([]PriceChange(nil), changes...)
	sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].CreatedAt < sorted[j].CreatedAt })
	out := make([]PriceChangeEntry, 0, len(sorted))
	for i, ch := range sorted {
		to := current.Amount
		toAgreement := current.ByAgreement || current.Amount <= 0
		if i+1 < len(sorted) {
			to = sorted[i+1].Price
			toAgreement = to <= 0
		}
		toV := to
		e := PriceChangeEntry{
			Price:           ch.Price,
			AmountEUR:       round2(KMToEUR(ch.Price)),
			ChangedAt:       timeString(ch.CreatedAt),
			FromPrice:       ch.Price,
			ToPrice:         &toV,
			FromByAgreement: ch.Price <= 0,
			ToByAgreement:   toAgreement,
		}
		if ch.Price > 0 && to > 0 && math.Max(ch.Price, to)/math.Min(ch.Price, to) >= priceTypoRatio {
			e.PossibleTypo = true
		}
		out = append(out, e)
	}
	return out
}

// DetailDoc is schema v1 for a listing detail (also embedded in search rows).
type DetailDoc struct {
	SchemaVersion    int                  `json:"schema_version"`
	ID               int                  `json:"id"`
	URL              string               `json:"url"`
	Title            string               `json:"title"`
	Slug             string               `json:"slug,omitempty"`
	Description      string               `json:"description"`
	ShortDescription string               `json:"short_description,omitempty"`
	Views            int                  `json:"views"`
	Attributes       map[string]any       `json:"attributes"`
	Price            PriceInfo            `json:"price"`
	PriceHistory     PriceHistory         `json:"price_history"` // Deprecated: discount state only; see PriceChanges.
	PriceChanges     []PriceChangeEntry   `json:"price_changes"`
	Seller           SellerInfo           `json:"seller"`
	City             *CityInfo            `json:"city"`
	Cities           []CityInfo           `json:"cities,omitempty"`
	MainImageURL     string               `json:"main_image_url,omitempty"`
	Images           []string             `json:"images"`
	PhotoCount       int                  `json:"photo_count"`
	CreatedAt        *string              `json:"created_at"`
	UpdatedAt        *string              `json:"updated_at"`
	Date             *string              `json:"date"`
	BumpedAt         *string              `json:"bumped_at,omitempty"`
	RefreshedAt      *string              `json:"refreshed_at,omitempty"`
	LastSeenAt       *string              `json:"last_seen_at,omitempty"`
	FetchedAt        *string              `json:"fetched_at,omitempty"`
	FromCache        *bool                `json:"from_cache,omitempty"`
	Available        bool                 `json:"available"`
	VerifiedActive   bool                 `json:"verified_active"`
	Source           string               `json:"source,omitempty"`
	Status           string               `json:"status"`
	ListingType      string               `json:"listing_type"`
	State            string               `json:"state"`
	Shipping         string               `json:"shipping,omitempty"`
	FreeDelivery     bool                 `json:"free_delivery,omitempty"`
	DistanceKM       *float64             `json:"distance_km,omitempty"`
	Category         *Ref                 `json:"category,omitempty"`
	Brand            *Ref                 `json:"brand,omitempty"`
	Model            *Ref                 `json:"model,omitempty"`
	FieldFacts       map[string]FieldFact `json:"field_facts,omitempty"`
	Warnings         []string             `json:"warnings,omitempty"`
	Flags            []DataFlag           `json:"flags,omitempty"`
}

// Detail flags in the API carry no availability signal when they are absent;
// helper keeps JSON honest about that.
func boolPtr(v bool) *bool { return &v }

func firstImageURL(images []string, fallback string) string {
	for _, u := range images {
		if trimmed := strings.TrimSpace(u); trimmed != "" {
			return trimmed
		}
	}
	return strings.TrimSpace(fallback)
}

func timeString(unix int64) *string {
	if unix <= 0 {
		return nil
	}
	s := time.Unix(unix, 0).UTC().Format(time.RFC3339)
	return &s
}

func cityInfoFrom(c *City) *CityInfo {
	if c == nil {
		return nil
	}
	lat, lon, hasCoords := c.Location.Float()
	if c.ID == 0 && c.Name == "" && c.CantonID == 0 && !hasCoords {
		return nil
	}
	ci := &CityInfo{ID: c.ID, Name: c.Name, CantonID: c.CantonID}
	if hasCoords {
		ci.Lat, ci.Lon = &lat, &lon
	}
	return ci
}

// NewCityInfo builds a CityInfo from a resolver-supplied city.
func NewCityInfo(c City, cantonName string) *CityInfo {
	ci := cityInfoFrom(&c)
	if ci != nil {
		ci.Canton = cantonName
	}
	return ci
}

var (
	reDisplayRange     = regexp.MustCompile(`\d\s*[-–]\s*\d`)
	reDisplayNumeric   = regexp.MustCompile(`[\d.,]+`)
	reThousandsDotOnly = regexp.MustCompile(`^\d{1,3}(?:\.\d{3})+$`)
)

func isByAgreementDisplay(display string) bool {
	s := strings.ToLower(strings.TrimSpace(display))
	return strings.Contains(s, "dogovor") || strings.Contains(s, "na upit") || strings.Contains(s, "po zelji")
}

func isEURDisplay(display string) bool {
	s := strings.ToLower(strings.TrimSpace(display))
	return strings.Contains(s, "€") || strings.Contains(s, "eur")
}

func parseDisplayPriceAmount(display string) (float64, bool) {
	s := strings.TrimSpace(display)
	if s == "" || isByAgreementDisplay(s) || reDisplayRange.MatchString(s) {
		return 0, false
	}
	m := reDisplayNumeric.FindString(s)
	if m == "" {
		return 0, false
	}
	cleaned := m
	switch {
	case strings.Contains(cleaned, ",") && strings.Contains(cleaned, "."):
		// European/Bosnian format e.g. 1.250,50
		cleaned = strings.ReplaceAll(cleaned, ".", "")
		cleaned = strings.ReplaceAll(cleaned, ",", ".")
	case strings.Contains(cleaned, ","):
		// Decimal comma e.g. 350,50
		cleaned = strings.ReplaceAll(cleaned, ",", ".")
	case reThousandsDotOnly.MatchString(cleaned):
		// Thousands dot e.g. 1.250 or 18.500
		cleaned = strings.ReplaceAll(cleaned, ".", "")
	}
	v, err := strconv.ParseFloat(cleaned, 64)
	if err != nil || v <= 0 {
		return 0, false
	}
	if isEURDisplay(s) {
		v = EURToKM(v)
	}
	return v, true
}

func finalisePriceInfo(p *PriceInfo, display string, byAgreement bool, priceMax float64) {
	p.Display = strings.TrimSpace(display)
	p.ByAgreement = byAgreement || isByAgreementDisplay(p.Display)
	if priceMax > p.Amount && priceMax > 0 {
		v := priceMax
		p.PriceMax = &v
	}
	if p.Display != "" && !p.ByAgreement {
		if parsed, ok := parseDisplayPriceAmount(p.Display); ok && p.Amount > 0 {
			tol := 0.5
			if isEURDisplay(p.Display) {
				tol = 2.0
			}
			if math.Abs(parsed-p.Amount) > tol {
				p.Warning = fmt.Sprintf("numeric price (%.2f KM) differs from display_price (%q)", p.Amount, p.Display)
				p.Confirmed = boolPtr(false)
				return
			}
		}
	}
	if p.ByAgreement || p.Amount <= 0 {
		p.Confirmed = boolPtr(false)
		if p.Warning == "" {
			if p.ByAgreement {
				p.Warning = "price is by agreement / unconfirmed"
			} else {
				p.Warning = "positive price not confirmed"
			}
		}
		return
	}
	if p.PriceMax != nil {
		p.Confirmed = boolPtr(false)
		p.Warning = fmt.Sprintf("price is a range (%.2f - %.2f KM)", p.Amount, *p.PriceMax)
		return
	}
	p.Confirmed = boolPtr(true)
}

// PriceFromAd builds the price object of a search card.
func PriceFromAd(a Ad) PriceInfo {
	amount := a.Price
	if amount <= 0 && a.DiscountedPrice != nil && *a.DiscountedPrice > 0 {
		amount = *a.DiscountedPrice
	}
	p := PriceInfo{Amount: amount, Currency: CurrencyKM, AmountEUR: round2(KMToEUR(amount))}
	if a.HasDiscount {
		p.HasDiscount = true
		p.Regular = a.OriginalPrice
		v := amount
		p.Discounted = &v
	}
	byAgreement := amount <= 0 || (!a.ShowPrice && a.DisplayPrice != "" && isByAgreementDisplay(a.DisplayPrice))
	finalisePriceInfo(&p, a.DisplayPrice, byAgreement, a.PriceMax)
	return p
}

// PriceFromDetail builds the price object of a detail.
func PriceFromDetail(d ListingDetail) PriceInfo {
	amount := d.Price
	regular := d.RegularPrice
	hasDiscount := d.HasDiscount || d.HasListingDiscount || d.HasEcommerceDiscount
	if amount <= 0 && d.ListingDiscountPrice != nil && *d.ListingDiscountPrice > 0 {
		amount = *d.ListingDiscountPrice
	}
	if d.HasListingDiscount && d.ListingDiscountPrice != nil && *d.ListingDiscountPrice > 0 && *d.ListingDiscountPrice < amount && regular == nil {
		orig := amount
		regular = &orig
		amount = *d.ListingDiscountPrice
		hasDiscount = true
	}
	p := PriceInfo{
		Amount:         amount,
		Currency:       CurrencyKM,
		AmountEUR:      round2(KMToEUR(amount)),
	}
	if ts, src := d.PriceUpdatedAtSource(); ts > 0 {
		p.PriceUpdatedAt = timeString(ts)
		p.PriceUpdatedAtSource = src
	}
	if regular != nil {
		p.Regular = regular
		if d.HasListingDiscount || d.HasEcommerceDiscount || amount != *regular {
			p.HasDiscount = true
			v := amount
			p.Discounted = &v
		}
	}
	p.DiscountEndsAt = discountEndsAtString(d.ListingDiscountEndsAt)
	if hasDiscount && p.Regular == nil && d.ListingDiscountPrice != nil {
		p.HasDiscount = true
		v := *d.ListingDiscountPrice
		p.Discounted = &v
	}
	byAgreement := d.PriceByAgreement || amount <= 0
	finalisePriceInfo(&p, d.DisplayPrice, byAgreement, 0)
	return p
}

// PriceHistoryFromDetail builds the detail's discount history.
func PriceHistoryFromDetail(d ListingDetail) PriceHistory {
	p := PriceFromDetail(d)
	return PriceHistory{
		Regular:     p.Regular,
		Discounted:  p.Discounted,
		EndsAt:      p.DiscountEndsAt,
		HasDiscount: p.HasDiscount,
	}
}

func round2(f float64) float64 {
	return float64(int64(f*100+0.5)) / 100
}

// NewSearchItem merges a search card with an optional hydrated detail.
func NewSearchItem(a Ad, d *ListingDetail) SearchItem {
	item := SearchItem{
		SchemaVersion:      SchemaVersion,
		ID:                 a.ID,
		URL:                a.URL(),
		Title:              a.Title,
		Price:              PriceFromAd(a),
		Year:               a.Year,
		KM:                 a.KM,
		Fuel:               stringPtr(a.Fuel),
		EngineCC:           a.EngineCC,
		PowerKW:            a.PowerKW,
		Available:          a.IsAvailable(),
		IsSponsored:        a.Sponsored > 0,
		Status:             a.Status,
		ListingType:        a.ListingKind(),
		State:              a.State,
		MainImageURL:       firstImageURL(a.Images, a.Image),
		Images:             a.Images,
		PhotoCount:         len(a.Images),
		CreatedAt:          timeString(a.CreatedAt),
		BumpedAt:           timeString(a.Date),
		RefreshedAt:        timeString(a.Date),
		DetailsFetched:     boolPtr(false),
		VerifiedActive:     boolPtr(false),
		AvailabilitySource: "search_index",
		DuplicateOf:        a.DuplicateOf,
	}
	if item.Price.Warning != "" {
		item.Warnings = append(item.Warnings, item.Price.Warning)
	}
	if a.CategoryID != 0 || a.CategoryName != "" {
		item.Category = &Ref{ID: a.CategoryID, Name: a.CategoryName}
	}
	if a.BrandID != 0 || a.BrandName != "" {
		item.Brand = &Ref{ID: a.BrandID, Name: a.BrandName}
	}
	if a.ModelID != 0 || a.ModelName != "" {
		item.Model = &Ref{ID: a.ModelID, Name: a.ModelName}
	}
	if a.Transmission != "" {
		item.Transmission = stringPtr(a.Transmission)
	}
	if a.Body != "" {
		item.Body = stringPtr(a.Body)
	}
	if a.Doors != "" {
		item.Doors = stringPtr(a.Doors)
	}
	if a.RegisteredUntil != "" {
		item.RegisteredUntil = stringPtr(a.RegisteredUntil)
	}
	if a.Registered != nil {
		item.Registered = a.Registered
	}
	if a.CityName != "" || a.CityID != 0 || a.CantonName != "" || a.CantonID != 0 {
		lat, lon, ok := cityCoords(a)
		item.City = &CityInfo{ID: a.CityID, Name: a.CityName, CantonID: a.CantonID, Canton: a.CantonName}
		if ok {
			item.City.Lat, item.City.Lon = &lat, &lon
		}
	}
	item.DistanceKM = a.DistanceKM
	if area, _ := ExtractAreaM2(a, d); area != nil {
		item.AreaM2 = area
	}
	if bal := ExtractBalconyAreaM2(a, d); bal != nil {
		item.BalconyAreaM2 = bal
	}
	if pm2 := PricePerM2(a, d); pm2 != nil {
		item.PricePerM2 = pm2
	}
	techCatID := a.CategoryID
	if techCatID == 0 && d != nil {
		techCatID = d.CategoryID
		if techCatID == 0 {
			techCatID = d.Category.ID
		}
	}
	if IsTechCategory(techCatID) {
		if d != nil {
			item.Tech = ExtractTechSpecs(a, d)
		} else if a.Tech != nil {
			item.Tech = a.Tech
		} else {
			item.Tech = ExtractTechSpecs(a, nil)
		}
	}
	item.Seller = SellerInfo{Type: a.SellerType(), Username: a.SellerUsername, ID: a.UserID}

	if d == nil {
		item.FieldFacts = ExtractFieldFacts(a, nil)
		if a.ShortDescription != "" {
			item.DescriptionSnippet = DescriptionSnippet(a.ShortDescription, 280)
		}
	}

	if d != nil {
		item.Detail = NewDetailDoc(*d)
		if desc := d.Additional.Description; strings.TrimSpace(desc) != "" {
			item.DescriptionSnippet = DescriptionSnippet(desc, 280)
		} else if strings.TrimSpace(d.ShortDescription) != "" {
			item.DescriptionSnippet = DescriptionSnippet(d.ShortDescription, 280)
		} else if a.ShortDescription != "" {
			item.DescriptionSnippet = DescriptionSnippet(a.ShortDescription, 280)
		}
		item.DetailsFetched = boolPtr(true)
		item.AvailabilitySource = "detail"
		item.FieldFacts = item.Detail.FieldFacts
		origTitle := a.Title
		if a.SearchTitle != "" {
			origTitle = a.SearchTitle
		}
		if d.Title != "" {
			if origTitle != "" && origTitle != d.Title {
				item.Warnings = append(item.Warnings, fmt.Sprintf("title changed between search (%q) and detail (%q)", origTitle, d.Title))
			}
			item.Title = d.Title
		}
		if (d.Category.ID != 0 || d.Category.Name != "") && (item.Category == nil || item.Category.Name == "") {
			c := d.Category
			item.Category = &c
		}
		if (d.Model.ID != 0 || d.Model.Name != "") && (item.Model == nil || item.Model.ID == 0 || item.Model.Name == "") {
			m := d.Model
			item.Model = &m
		}
		attrs := d.TriStateAttributes()
		if v, ok := attrs["godiste"]; ok {
			item.Year = intFromAny(v)
		}
		if v, ok := attrs["kilometra-a"]; ok {
			item.KM = intFromAny(v)
		}
		if v, ok := attrs["gorivo"]; ok {
			item.Fuel = stringFromAny(v)
		}
		if v, ok := attrs["kubikaza"]; ok {
			if f := floatFromAny(v); f != nil {
				n := NormalizeEngineCC(*f)
				item.EngineCC = &n
			}
		}
		if v, ok := attrs["kilovata-kw"]; ok {
			item.PowerKW = intFromAny(v)
		}
		if item.PowerKW == nil {
			if v, ok := attrs["konjskih-snaga"]; ok {
				if hp := intFromAny(v); hp != nil && *hp > 0 {
					kw := HPToKW(*hp)
					item.PowerKW = &kw
				}
			}
		}
		if v, ok := attrs["transmisija"]; ok {
			item.Transmission = stringFromAny(v)
		}
		if v, ok := attrs["tip"]; ok {
			item.Body = stringFromAny(v)
		}
		if v, ok := attrs["broj-vrata"]; ok {
			item.Doors = stringFromAny(v)
		}
		if v, ok := attrs["registrovan-do"]; ok {
			item.RegisteredUntil = stringFromAny(v)
		}
		if v, ok := attrs["registrovan"]; ok {
			if b, ok := v.(bool); ok {
				item.Registered = boolPtr(b)
			}
		}
		if v, ok := attrs["ocarinjen"]; ok {
			if b, ok := v.(bool); ok {
				item.CustomsCleared = boolPtr(b)
			}
		}
		searchPrice := item.Price.Amount
		if a.SearchPrice != nil && *a.SearchPrice > 0 {
			searchPrice = *a.SearchPrice
		}
		item.Price = PriceFromDetail(*d)
		if searchPrice > 0 && item.Price.Amount > 0 && math.Abs(searchPrice-item.Price.Amount) > 0.01 {
			sp := searchPrice
			item.Price.SearchAmount = &sp
			msg := fmt.Sprintf("price changed between search (%.2f KM) and detail (%.2f KM); using detail price", searchPrice, item.Price.Amount)
			item.Price.Warning = msg
			item.Warnings = append(item.Warnings, msg)
			item.Detail.Warnings = append(item.Detail.Warnings, msg)
		} else if item.Price.Warning != "" {
			item.Warnings = append(item.Warnings, item.Price.Warning)
		}
		if item.Price.Amount > 0 && item.AreaM2 != nil && *item.AreaM2 > 0 {
			v := round2(item.Price.Amount / *item.AreaM2)
			item.PricePerM2 = &v
		}
		origStatus := a.Status
		if a.SearchStatus != "" {
			origStatus = a.SearchStatus
		}
		if d.Status != "" {
			if origStatus != "" && !strings.EqualFold(origStatus, d.Status) {
				item.Warnings = append(item.Warnings, fmt.Sprintf("status changed between search (%s) and detail (%s)", origStatus, d.Status))
			}
			item.Status = d.Status
		}
		item.Available = IsEffectivelyAvailable(techCatID, d.Available, item.Status)
		item.VerifiedActive = boolPtr(item.Available)
		if d.ListingType != "" {
			item.ListingType = d.ListingType
		}
		if d.State != "" {
			item.State = d.State
		}
		if len(d.Images) > 0 {
			item.Images = d.Images
			item.PhotoCount = len(d.Images)
			item.MainImageURL = firstImageURL(d.Images, item.MainImageURL)
		}
		item.CreatedAt = timeString(d.CreatedAt)
		if item.CreatedAt == nil {
			item.CreatedAt = timeString(d.Additional.CreatedAt)
		}
		item.UpdatedAt = timeString(d.Additional.UpdatedAt)
		if d.Date > 0 {
			item.BumpedAt = timeString(d.Date)
			item.RefreshedAt = timeString(d.Date)
		}
		item.Delivery = boolPtr(d.HasDelivery())
		item.Seller = SellerInfo{
			Type:            normaliseSellerType(d.User.Type),
			Username:        d.User.Username,
			ID:              d.User.ID,
			PhoneVerified:   boolPtr(d.User.PhoneVerified),
			AvgResponseTime: intPtrIfPositive(d.User.AvgResponseTime),
			DeliveryEnabled: boolPtr(d.User.DeliveryEnabled),
			Medals:          d.User.Medals,
		}
		if city := d.MainCity(); city != nil {
			if ci := cityInfoFrom(city); ci != nil {
				if item.City != nil {
					if ci.Name == "" && (ci.ID == 0 || ci.ID == item.City.ID) {
						ci.Name = item.City.Name
					}
					if ci.Canton == "" && item.City.Canton != "" && (ci.CantonID == 0 || ci.CantonID == item.City.CantonID) {
						ci.Canton = item.City.Canton
						if ci.CantonID == 0 {
							ci.CantonID = item.City.CantonID
						}
					}
				}
				item.City = ci
			}
		}
	}
	return item
}

// NewDetailDoc converts a wire detail into schema v1.
func NewDetailDoc(d ListingDetail) *DetailDoc {
	catID := d.CategoryID
	if catID == 0 {
		catID = d.Category.ID
	}
	price := PriceFromDetail(d)
	doc := &DetailDoc{
		SchemaVersion:    SchemaVersion,
		ID:               d.ID,
		URL:              d.URL(),
		Title:            d.Title,
		Slug:             d.Slug,
		Description:      d.DescriptionText(),
		ShortDescription: StripHTML(d.ShortDescription),
		Views:            d.Views,
		Attributes:       d.TriStateAttributes(),
		Price:            price,
		PriceHistory:     PriceHistoryFromDetail(d),
		Seller: SellerInfo{
			Type:            normaliseSellerType(d.User.Type),
			Username:        d.User.Username,
			ID:              d.User.ID,
			PhoneVerified:   boolPtr(d.User.PhoneVerified),
			AvgResponseTime: intPtrIfPositive(d.User.AvgResponseTime),
			DeliveryEnabled: boolPtr(d.User.DeliveryEnabled),
			Medals:          d.User.Medals,
		},
		MainImageURL:   firstImageURL(d.Images, ""),
		Images:         d.Images,
		PhotoCount:     len(d.Images),
		CreatedAt:      timeString(d.CreatedAt),
		UpdatedAt:      timeString(d.Additional.UpdatedAt),
		Date:           timeString(d.Date),
		BumpedAt:       timeString(d.Date),
		RefreshedAt:    timeString(d.Date),
		Available:      d.IsAvailable(),
		VerifiedActive: d.IsAvailable(),
		Source:         "detail",
		Status:         d.Status,
		ListingType:    d.ListingType,
		State:          d.State,
		Shipping:       d.Shipping,
		FreeDelivery:   d.FreeDelivery,
		DistanceKM:     d.DistanceKM,
		FieldFacts:     ExtractFieldFacts(Ad{ID: d.ID, Title: d.Title, CategoryID: catID, State: d.State}, &d),
	}
	if price.Warning != "" {
		doc.Warnings = append(doc.Warnings, price.Warning)
	}
	doc.PriceChanges = BuildPriceChanges(d.PriceChanges, price)
	doc.Flags = DataQualityFlags(d)
	if doc.CreatedAt == nil {
		doc.CreatedAt = timeString(d.Additional.CreatedAt)
	}
	city := d.MainCity()
	doc.City = cityInfoFrom(city)
	for _, c := range d.Cities {
		if ci := cityInfoFrom(&c); ci != nil {
			doc.Cities = append(doc.Cities, *ci)
		}
	}
	if d.Category.ID != 0 || d.Category.Name != "" {
		doc.Category = &d.Category
	}
	if d.Brand.ID != 0 || d.Brand.Name != "" {
		doc.Brand = &d.Brand
	}
	if d.Model.ID != 0 || d.Model.Name != "" {
		doc.Model = &d.Model
	}
	return doc
}

// StampFetch records when the item was fetched from PIK (or cache) onto the item
// and any embedded DetailDoc.
func (item *SearchItem) StampFetch(fetchedAt time.Time, fromCache bool) {
	if item == nil || fetchedAt.IsZero() {
		return
	}
	ts := fetchedAt.UTC().Format(time.RFC3339)
	item.FetchedAt = &ts
	item.LastSeenAt = &ts
	item.Price.FetchedAt = &ts
	item.FromCache = boolPtr(fromCache)
	if item.Detail != nil {
		item.Detail.StampFetch(fetchedAt, fromCache)
	}
}

// StampFetch records when the detail was fetched from PIK (or cache).
func (doc *DetailDoc) StampFetch(fetchedAt time.Time, fromCache bool) {
	if doc == nil || fetchedAt.IsZero() {
		return
	}
	ts := fetchedAt.UTC().Format(time.RFC3339)
	doc.FetchedAt = &ts
	doc.LastSeenAt = &ts
	doc.Price.FetchedAt = &ts
	doc.FromCache = boolPtr(fromCache)
}

func cityCoords(a Ad) (lat, lon float64, ok bool) {
	if a.CityLat == 0 && a.CityLon == 0 {
		return 0, 0, false
	}
	return a.CityLat, a.CityLon, true
}

func normaliseSellerType(t string) string {
	if t == "shop" {
		return SellerShop
	}
	return SellerPrivate
}

func stringPtr(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func intPtrIfPositive(i int) *int {
	if i <= 0 {
		return nil
	}
	return &i
}

func intFromAny(v any) *int {
	switch n := v.(type) {
	case float64:
		i := int(n)
		return &i
	case int:
		return &n
	case string:
		return parseIntAny(n)
	}
	return nil
}

func floatFromAny(v any) *float64 {
	switch n := v.(type) {
	case float64:
		return &n
	case int:
		f := float64(n)
		return &f
	case string:
		return parseFloatAny(n)
	}
	return nil
}

func stringFromAny(v any) *string {
	if s, ok := v.(string); ok && s != "" {
		return &s
	}
	return nil
}
