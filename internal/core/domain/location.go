package domain

import (
	"math"
	"strconv"
	"strings"
)

// Country represents a country with its cantons.
type Country struct {
	ID      int      `json:"id"`
	Name    string   `json:"name"`
	Code    string   `json:"code"`
	Cantons []Canton `json:"cantons,omitempty"`
}

// Canton represents a canton (region) within a country.
type Canton struct {
	ID       int         `json:"id"`
	Name     string      `json:"name"`
	Location Coordinates `json:"location"`
	Cities   []City      `json:"cities,omitempty"`
}

// City represents a city within a canton.
type City struct {
	ID       int         `json:"id"`
	Name     string      `json:"name"`
	Location Coordinates `json:"location"`
	CantonID int         `json:"canton_id"`
}

// CompactCity is a coordinate-free city summary for context-efficient MCP output.
type CompactCity struct {
	ID       int    `json:"id"`
	Name     string `json:"name"`
	CantonID int    `json:"canton_id,omitempty"`
}

// Compact returns the coordinate-free summary of a city.
func (c City) Compact() CompactCity {
	return CompactCity{ID: c.ID, Name: c.Name, CantonID: c.CantonID}
}

// CityDetail represents the detailed city record returned by GET /cities/:id.
type CityDetail struct {
	ID        int    `json:"id"`
	Name      string `json:"name"`
	ZipCode   *int   `json:"zip_code,omitempty"`
	Lat       string `json:"lat,omitempty"`
	Lon       string `json:"lon,omitempty"`
	ParentID  *int   `json:"parent_id,omitempty"`
	CountryID int    `json:"country_id,omitempty"`
	CantonID  int    `json:"canton_id,omitempty"`
	StateID   int    `json:"state_id,omitempty"`
}

// ToCity converts a CityDetail into the standard City shape.
func (c CityDetail) ToCity() City {
	return City{
		ID:       c.ID,
		Name:     c.Name,
		CantonID: c.CantonID,
		Location: Coordinates{Lat: c.Lat, Lon: c.Lon},
	}
}

// Coordinates represents geographical coordinates as returned by the API.
type Coordinates struct {
	Lat string `json:"lat"`
	Lon string `json:"lon"`
}

// Float returns parsed coordinates. ok is false when either is missing or
// unparseable.
func (c Coordinates) Float() (lat, lon float64, ok bool) {
	lat, err1 := strconv.ParseFloat(strings.TrimSpace(c.Lat), 64)
	lon, err2 := strconv.ParseFloat(strings.TrimSpace(c.Lon), 64)
	if err1 != nil || err2 != nil {
		return 0, 0, false
	}
	return lat, lon, true
}

// Coordinates returns the city's point.
func (c City) Coordinates() Coordinates { return c.Location }

// DistanceKM returns the great-circle distance from the city to a point.
func (c City) DistanceKM(lat, lon float64) (float64, bool) {
	clat, clon, ok := c.Location.Float()
	if !ok {
		return 0, false
	}
	return HaversineKM(lat, lon, clat, clon), true
}

// HaversineKM computes the great-circle distance between two points.
func HaversineKM(lat1, lon1, lat2, lon2 float64) float64 {
	const earthRadiusKM = 6371.0088
	toRad := func(d float64) float64 { return d * math.Pi / 180 }
	dLat := toRad(lat2 - lat1)
	dLon := toRad(lon2 - lon1)
	a := math.Sin(dLat/2)*math.Sin(dLat/2) +
		math.Cos(toRad(lat1))*math.Cos(toRad(lat2))*math.Sin(dLon/2)*math.Sin(dLon/2)
	return earthRadiusKM * 2 * math.Atan2(math.Sqrt(a), math.Sqrt(1-a))
}
