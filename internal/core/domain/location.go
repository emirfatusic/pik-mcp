package domain

// Country represents a country with its cantons.
type Country struct {
	ID      int      `json:"id"`
	Name    string   `json:"name"`
	Code    string   `json:"code"`
	Cantons []Canton `json:"cantons"`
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

// Coordinates represents geographical coordinates.
type Coordinates struct {
	Lat string `json:"lat"`
	Lon string `json:"lon"`
}
