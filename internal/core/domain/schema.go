package domain

import (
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
	Status          string     `json:"status"`
	ListingType     string     `json:"listing_type"`
	State           string     `json:"state"`
	Seller          SellerInfo `json:"seller"`
	Images          []string   `json:"images"`
	PhotoCount      int        `json:"photo_count"`
	CreatedAt       *string    `json:"created_at"`
	UpdatedAt       *string    `json:"updated_at"`
	BumpedAt        *string    `json:"bumped_at,omitempty"`
	DuplicateOf     *int       `json:"duplicate_of"`
	SimilarityScore *float64   `json:"similarity_score,omitempty"`
	Delivery        *bool      `json:"delivery,omitempty"`
	Detail          *DetailDoc `json:"detail"`
}

// SearchDocument is the one-document output of `search --json`.
type SearchDocument struct {
	SchemaVersion int            `json:"schema_version"`
	Items         []SearchItem   `json:"items"`
	Meta          PageStats      `json:"meta"`
	Filters       []FilterReport `json:"filters,omitempty"`
	Facets        []Facet        `json:"facets,omitempty"`
}

// ShowDocument is the envelope output of `show --envelope --json`.
type ShowDocument struct {
	SchemaVersion int          `json:"schema_version"`
	Items         []*DetailDoc `json:"items"`
}

// PriceHistory is the discount history object of a detail.
type PriceHistory struct {
	Regular     *float64 `json:"regular"`
	Discounted  *float64 `json:"discounted"`
	EndsAt      *string  `json:"ends_at"`
	HasDiscount bool     `json:"has_discount"`
}

// DetailDoc is schema v1 for a listing detail (also embedded in search rows).
type DetailDoc struct {
	SchemaVersion    int            `json:"schema_version"`
	ID               int            `json:"id"`
	URL              string         `json:"url"`
	Title            string         `json:"title"`
	Slug             string         `json:"slug,omitempty"`
	Description      string         `json:"description"`
	ShortDescription string         `json:"short_description,omitempty"`
	Views            int            `json:"views"`
	Attributes       map[string]any `json:"attributes"`
	Price            PriceInfo      `json:"price"`
	PriceHistory     PriceHistory   `json:"price_history"`
	Seller           SellerInfo     `json:"seller"`
	City             *CityInfo      `json:"city"`
	Cities           []CityInfo     `json:"cities,omitempty"`
	Images           []string       `json:"images"`
	PhotoCount       int            `json:"photo_count"`
	CreatedAt        *string        `json:"created_at"`
	UpdatedAt        *string        `json:"updated_at"`
	Date             *string        `json:"date"`
	Available        bool           `json:"available"`
	Status           string         `json:"status"`
	ListingType      string         `json:"listing_type"`
	State            string         `json:"state"`
	Shipping         string         `json:"shipping,omitempty"`
	FreeDelivery     bool           `json:"free_delivery,omitempty"`
	DistanceKM       *float64       `json:"distance_km,omitempty"`
	Category         *Ref           `json:"category,omitempty"`
	Brand            *Ref           `json:"brand,omitempty"`
	Model            *Ref           `json:"model,omitempty"`
}

// Detail flags in the API carry no availability signal when they are absent;
// helper keeps JSON honest about that.
func boolPtr(v bool) *bool { return &v }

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

// PriceFromAd builds the price object of a search card.
func PriceFromAd(a Ad) PriceInfo {
	p := PriceInfo{Amount: a.Price, Currency: CurrencyKM, AmountEUR: round2(KMToEUR(a.Price))}
	if a.HasDiscount {
		p.HasDiscount = true
		p.Regular = a.OriginalPrice
		v := a.Price
		p.Discounted = &v
	}
	return p
}

// PriceFromDetail builds the price object of a detail.
func PriceFromDetail(d ListingDetail) PriceInfo {
	p := PriceInfo{Amount: d.Price, Currency: CurrencyKM, AmountEUR: round2(KMToEUR(d.Price))}
	if d.RegularPrice != nil {
		p.Regular = d.RegularPrice
		if d.HasListingDiscount || d.Price != *d.RegularPrice {
			p.HasDiscount = true
			v := d.Price
			p.Discounted = &v
		}
	}
	p.DiscountEndsAt = discountEndsAtString(d.ListingDiscountEndsAt)
	if d.HasListingDiscount && p.Regular == nil && d.ListingDiscountPrice != nil {
		p.HasDiscount = true
	}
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
		SchemaVersion: SchemaVersion,
		ID:            a.ID,
		URL:           a.URL(),
		Title:         a.Title,
		Price:         PriceFromAd(a),
		Year:          a.Year,
		KM:            a.KM,
		Fuel:          stringPtr(a.Fuel),
		EngineCC:      a.EngineCC,
		PowerKW:       a.PowerKW,
		Available:     a.IsAvailable(),
		Status:        a.Status,
		ListingType:   a.ListingKind(),
		State:         a.State,
		Images:        a.Images,
		PhotoCount:    len(a.Images),
		CreatedAt:     timeString(a.Date),
		BumpedAt:      timeString(a.Date),
		DuplicateOf:   a.DuplicateOf,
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

	if d != nil {
		item.Detail = NewDetailDoc(*d)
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
		item.Price = PriceFromDetail(*d)
		if item.Price.Amount > 0 && item.AreaM2 != nil && *item.AreaM2 > 0 {
			v := round2(item.Price.Amount / *item.AreaM2)
			item.PricePerM2 = &v
		}
		if d.Status != "" {
			item.Status = d.Status
		}
		item.Available = IsEffectivelyAvailable(techCatID, d.Available, item.Status)
		if d.ListingType != "" {
			item.ListingType = d.ListingType
		}
		if d.State != "" {
			item.State = d.State
		}
		if len(d.Images) > 0 {
			item.Images = d.Images
			item.PhotoCount = len(d.Images)
		}
		item.CreatedAt = timeString(d.CreatedAt)
		if item.CreatedAt == nil {
			item.CreatedAt = timeString(d.Additional.CreatedAt)
		}
		item.UpdatedAt = timeString(d.Additional.UpdatedAt)
		if d.Date > 0 {
			item.BumpedAt = timeString(d.Date)
		}
		item.Delivery = boolPtr(d.HasDelivery())
		item.Seller = SellerInfo{
			Type:            normaliseSellerType(d.User.Type),
			Username:        d.User.Username,
			ID:              d.User.ID,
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
		Price:            PriceFromDetail(d),
		PriceHistory:     PriceHistoryFromDetail(d),
		Seller: SellerInfo{
			Type:            normaliseSellerType(d.User.Type),
			Username:        d.User.Username,
			ID:              d.User.ID,
			AvgResponseTime: intPtrIfPositive(d.User.AvgResponseTime),
			DeliveryEnabled: boolPtr(d.User.DeliveryEnabled),
			Medals:          d.User.Medals,
		},
		Images:       d.Images,
		PhotoCount:   len(d.Images),
		CreatedAt:    timeString(d.CreatedAt),
		UpdatedAt:    timeString(d.Additional.UpdatedAt),
		Date:         timeString(d.Date),
		Available:    d.IsAvailable(),
		Status:       d.Status,
		ListingType:  d.ListingType,
		State:        d.State,
		Shipping:     d.Shipping,
		FreeDelivery: d.FreeDelivery,
		DistanceKM:   d.DistanceKM,
	}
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
