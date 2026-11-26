package domain

import "time"

// ShopInfo describes business/shop metadata returned on PIK shop profiles.
type ShopInfo struct {
	Package      string `json:"package,omitempty"`
	Registered   *bool  `json:"registered,omitempty"`
	BusinessName string `json:"business_name,omitempty"`
	BusinessVAT  string `json:"business_vat,omitempty"`
	Web          string `json:"web,omitempty"`
	Description  string `json:"description,omitempty"`
	WorkingHours string `json:"working_hours,omitempty"`
	EndsAt       string `json:"ends_at,omitempty"`
}

// UserFeedbackSummary summarizes positive, negative, and neutral seller ratings.
type UserFeedbackSummary struct {
	Positive int `json:"positive"`
	Negative int `json:"negative"`
	Neutral  int `json:"neutral,omitempty"`
	Total    int `json:"total"`
}

// UserLocation holds optional public location metadata on a user/shop profile.
type UserLocation struct {
	CityID   int     `json:"city_id,omitempty"`
	CityName string  `json:"city_name,omitempty"`
	CantonID int     `json:"canton_id,omitempty"`
	Address  string  `json:"address,omitempty"`
	Lat      float64 `json:"lat,omitempty"`
	Lon      float64 `json:"lon,omitempty"`
}

// UserProfile is a PIK user or shop profile returned by GET /me or GET /users/:username.
type UserProfile struct {
	ID              int                  `json:"id"`
	Username        string               `json:"username"`
	Email           string               `json:"email,omitempty"`
	FirstName       string               `json:"first_name,omitempty"`
	LastName        string               `json:"last_name,omitempty"`
	Type            string               `json:"type,omitempty"`
	Phone           string               `json:"phone,omitempty"`
	CityID          int                  `json:"city_id,omitempty"`
	CantonID        int                  `json:"canton_id,omitempty"`
	Address         string               `json:"address,omitempty"`
	Verified        *bool                `json:"verified,omitempty"`
	PhoneVerified   *bool                `json:"phone_verified,omitempty"`
	EmailVerified   *bool                `json:"email_verified,omitempty"`
	Credit          *float64             `json:"credit,omitempty"`
	Avatar          string               `json:"avatar,omitempty"`
	CreatedAt       string               `json:"created_at,omitempty"`
	PublicURL       string               `json:"url,omitempty"`
	AvgResponseTime *float64             `json:"avg_response_time,omitempty"`
	Medals          []string             `json:"medals,omitempty"`
	Feedbacks       *UserFeedbackSummary `json:"feedbacks,omitempty"`
	Location        *UserLocation        `json:"location,omitempty"`
	Shop            *ShopInfo            `json:"shop,omitempty"`
}

// AuthSource describes where the active PIK credential originated.
type AuthSource string

const (
	AuthSourceNone     AuthSource = "none"
	AuthSourceMemory   AuthSource = "memory"
	AuthSourceEnvToken AuthSource = "env:PIK_TOKEN"
	AuthSourceFile     AuthSource = "auth.json"
	AuthSourceEnvCreds AuthSource = "env:PIK_USERNAME"
	AuthSourceLegacy   AuthSource = "env:PIK_CLIENT_ID"
)

// AuthStatus summarizes the active credential state and optional live /me verification.
type AuthStatus struct {
	Authenticated bool         `json:"authenticated"`
	Source        AuthSource   `json:"source"`
	ActiveProfile string       `json:"active_profile,omitempty"`
	Username      string       `json:"username,omitempty"`
	ConfigPath    string       `json:"config_path,omitempty"`
	SavedAt       *time.Time   `json:"saved_at,omitempty"`
	Profile       *UserProfile `json:"profile,omitempty"`
	Error         string       `json:"error,omitempty"`
}

// AuthProfileInfo summarizes one stored authentication profile on disk.
type AuthProfileInfo struct {
	Name       string     `json:"name"`
	Active     bool       `json:"active"`
	Username   string     `json:"username,omitempty"`
	ConfigPath string     `json:"config_path"`
	SavedAt    *time.Time `json:"saved_at,omitempty"`
}
