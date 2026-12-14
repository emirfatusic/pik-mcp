package domain

import (
	"fmt"
	"strconv"
	"strings"
)

// SpecialLabel is one of the small attribute labels the search API already
// returns for a card (fuel, mileage, year, ...).
type SpecialLabel struct {
	Value any     `json:"value"`
	Label string  `json:"label"`
	Unit  *string `json:"unit"`
}

// Ad is a single PIK listing. The first block mirrors the wire shape of
// the search API; the derived fields below are filled by Enrich so the rest
// of the program never has to parse labels again.
type Ad struct {
	ID               int     `json:"id"`
	Type             string  `json:"type"`
	Title            string  `json:"title"`
	ShortDescription string  `json:"short_description,omitempty"`
	CategoryID       int     `json:"category_id"`
	BrandID      int     `json:"brand_id"`
	CityID       int     `json:"city_id"`
	Price        float64 `json:"price"`
	DisplayPrice string  `json:"display_price"`

	HasDiscount         bool     `json:"has_discount"`
	OriginalPrice       *float64 `json:"original_price"`
	DiscountedPrice     *float64 `json:"discounted_price_float"`
	DiscountedPriceText string   `json:"discounted_price"`
	PriceMax            float64  `json:"price_max"`
	ShowPrice           bool     `json:"show_price"`

	Date        int64          `json:"date"`                 // unix timestamp the card was bumped/refreshed
	CreatedAt   int64          `json:"created_at,omitempty"` // optional unix timestamp when PIK or fixtures supply it
	Image       string         `json:"image"`
	Images      []string       `json:"images"`
	Sponsored   int            `json:"sponsored"`
	Available   bool           `json:"available"`
	Visible     bool           `json:"visible"`
	UserType    string         `json:"user_type"`
	UserID      int            `json:"user_id"`
	State       string         `json:"state"`
	Status      string         `json:"status"`
	ListingType string         `json:"listing_type"`
	Labels      []any          `json:"labels"`
	Special     []SpecialLabel `json:"special_labels"`

	// Derived fields (not part of the wire format).
	Year            *int     `json:"-"`
	KM              *int     `json:"-"`
	Fuel            string   `json:"-"`
	EngineCC        *float64 `json:"-"`
	PowerKW         *int     `json:"-"`
	Transmission    string   `json:"-"`
	Body            string   `json:"-"`
	Doors           string   `json:"-"`
	RegisteredUntil string   `json:"-"`
	Registered      *bool    `json:"-"`
	SellerUsername  string   `json:"-"`
	CategoryName    string   `json:"-"`
	BrandName       string   `json:"-"`
	ModelID         int      `json:"-"`
	ModelName       string   `json:"-"`
	CityName        string   `json:"-"`
	CantonID        int      `json:"-"`
	CantonName      string   `json:"-"`
	CityLat         float64  `json:"-"`
	CityLon         float64  `json:"-"`
	DistanceKM      *float64 `json:"-"`
	AreaM2          *float64   `json:"-"`
	PricePerM2      *float64   `json:"-"`
	AreaMismatch    bool       `json:"-"`
	BalconyAreaM2   *float64   `json:"-"`
	Address         string     `json:"-"`
	Rooms           string     `json:"-"`
	Floor           string     `json:"-"`
	Furnished       string     `json:"-"`
	Condition       string     `json:"-"`
	Tech            *TechSpecs `json:"-"`
	DuplicateOf     *int       `json:"-"`
	SearchPrice     *float64   `json:"-"`
	SearchTitle     string     `json:"-"`
	SearchStatus    string     `json:"-"`
}

// URL returns the public article URL for the ad.
func (a Ad) URL() string {
	return fmt.Sprintf("https://olx.ba/artikal/%d", a.ID)
}

// DiscountPercent returns the percentage discount (0-100) when the ad has an
// active discount and a positive regular price, or 0 otherwise.
func (a Ad) DiscountPercent() float64 {
	if !a.HasDiscount || a.OriginalPrice == nil || *a.OriginalPrice <= 0 || a.Price <= 0 {
		return 0
	}
	if a.Price >= *a.OriginalPrice {
		return 0
	}
	return (1 - a.Price / *a.OriginalPrice) * 100
}

// ListingKind returns the wire listing type, defaulting to sell.
func (a Ad) ListingKind() string {
	if a.ListingType == "" {
		return ListingTypeSell
	}
	return a.ListingType
}

// SellerType normalises the API's user_type to shop|private.
func (a Ad) SellerType() string {
	if a.UserType == "shop" {
		return SellerShop
	}
	return SellerPrivate
}

// AvailabilityKnown reports whether this card carries a trustworthy
// availability signal. Hand-built ads in tests leave it empty.
func (a Ad) AvailabilityKnown() bool {
	return a.Status != "" || a.Available
}

// IsAvailable reports whether the ad is effectively available, treating
// status="active" as available regardless of PIK's raw Available flag and
// returning false whenever Status is non-empty and not "active" (e.g.
// inactive, finished, expired, hidden, sold, reserved).
func (a Ad) IsAvailable() bool {
	return IsEffectivelyAvailable(a.CategoryID, a.Available, a.Status)
}

// Enrich derives the decision fields the search card already carries inside
// special_labels/labels: year, mileage and fuel.
func (a *Ad) Enrich() {
	for _, l := range a.Special {
		switch normaliseLabel(l.Label) {
		case "godiste", "godina":
			if a.Year == nil {
				a.Year = parseIntAny(l.Value)
			}
		case "kilometraza", "km":
			if a.KM == nil {
				a.KM = parseIntAny(l.Value)
			}
		case "gorivo", "fuel":
			if a.Fuel == "" {
				a.Fuel = strings.ToLower(fmt.Sprint(l.Value))
			}
		case "snaga", "snaga motora", "kw":
			if a.PowerKW == nil && shouldExtractVehiclePowerKW(a.CategoryID) {
				a.PowerKW = parseIntAny(l.Value)
			}
		case "kubikaza", "cc":
			if a.EngineCC == nil {
				if f := parseFloatAny(l.Value); f != nil {
					v := NormalizeEngineCC(*f)
					a.EngineCC = &v
				}
			}
		}
	}

	// Older cards only have the compact labels array, e.g.
	// ["Dizel", 240000].
	for _, l := range a.Labels {
		v, ok := l.(string)
		if !ok {
			continue
		}
		switch strings.ToLower(v) {
		case "dizel", "benzin", "plin", "hibrid", "elektro":
			if a.Fuel == "" {
				a.Fuel = strings.ToLower(v)
			}
		}
	}
	if a.Fuel == "" {
		for _, l := range a.Labels {
			if s, ok := l.(string); ok {
				switch strings.ToLower(s) {
				case "dizel", "benzin", "plin", "hibrid", "elektro":
					a.Fuel = strings.ToLower(s)
				}
			}
		}
	}
	if a.AreaM2 == nil && shouldExtractAreaM2(a.CategoryID) {
		if area := ExtractTitleAreaM2(a.Title); area != nil {
			a.AreaM2 = area
		}
	}
	if a.PricePerM2 == nil && a.AreaM2 != nil && *a.AreaM2 > 0 && a.Price > 0 {
		v := round2(a.Price / *a.AreaM2)
		a.PricePerM2 = &v
	}
	if a.Tech == nil && IsTechCategory(a.CategoryID) {
		a.Tech = ExtractTechSpecs(*a, nil)
	}
}

// vehicleCategoryIDs covers PIK category 1 ("Vozila") and its vehicle
// subcategories where "Snaga" / "KW" special labels represent engine power.
var vehicleCategoryIDs = map[int]bool{
	1:    true, // Vozila
	18:   true, // Automobili
	20:   true, // Teretna vozila
	21:   true, // Motocikli
	22:   true, // Bicikli
	426:  true, // Nautika
	883:  true, // Kamperi
	884:  true, // Prikolice
	1040: true, // Autobusi i minibusi
	2127: true, // Motorne sanke
	2457: true, // ATV / UTV / Quad
}

// IsVehicleCategory reports whether categoryID belongs to PIK vehicles.
func IsVehicleCategory(categoryID int) bool {
	return vehicleCategoryIDs[categoryID]
}

// shouldExtractVehiclePowerKW restricts "Snaga" / "KW" special-label extraction
// to vehicle categories and uncategorized test fixtures (categoryID == 0), so
// non-vehicle listings like PC power supplies ("Snaga: 850" W) are not treated
// as 850 kW vehicles.
func shouldExtractVehiclePowerKW(categoryID int) bool {
	return categoryID == 0 || IsVehicleCategory(categoryID)
}

func normaliseLabel(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	r := strings.NewReplacer("š", "s", "đ", "d", "č", "c", "ć", "c", "ž", "z")
	return r.Replace(s)
}

func parseIntAny(v any) *int {
	switch n := v.(type) {
	case int:
		return &n
	case int64:
		i := int(n)
		return &i
	case float64:
		i := int(n)
		return &i
	case string:
		s := strings.NewReplacer(".", "", ",", "", " ", "").Replace(n)
		if i, err := strconv.Atoi(s); err == nil {
			return &i
		}
	}
	return nil
}

func parseFloatAny(v any) *float64 {
	switch n := v.(type) {
	case float64:
		return &n
	case int:
		f := float64(n)
		return &f
	case string:
		s := strings.ReplaceAll(n, ",", ".")
		if f, err := strconv.ParseFloat(s, 64); err == nil {
			return &f
		}
	}
	return nil
}

// NormalizeEngineCC converts the API's litres (1.9) to the schema's cubic
// centimetres (1900). Values already in cc pass through.
func NormalizeEngineCC(v float64) float64 {
	if v > 0 && v < 100 {
		return v * 1000
	}
	return v
}
