package domain

import "fmt"

// Ad is a single OLX.ba listing.
type Ad struct {
	ID           int     `json:"id"`
	Title        string  `json:"title"`
	CategoryID   int     `json:"category_id"`
	CityID       int     `json:"city_id"`
	Price        float64 `json:"price"`
	DisplayPrice string  `json:"display_price"`
	// State is the item condition: "new" or "used".
	State  string   `json:"state"`
	Date   int64    `json:"date"` // unix timestamp
	Image  string   `json:"image"`
	Images []string `json:"images"`
}

// URL returns the public article URL for the ad.
func (a Ad) URL() string {
	return fmt.Sprintf("https://olx.ba/artikal/%d", a.ID)
}
