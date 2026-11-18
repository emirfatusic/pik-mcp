package domain

import "time"

// UserProfile is the authenticated OLX.ba account returned by GET /me.
type UserProfile struct {
	ID            int      `json:"id"`
	Username      string   `json:"username"`
	Email         string   `json:"email,omitempty"`
	FirstName     string   `json:"first_name,omitempty"`
	LastName      string   `json:"last_name,omitempty"`
	Type          string   `json:"type,omitempty"`
	Phone         string   `json:"phone,omitempty"`
	CityID        int      `json:"city_id,omitempty"`
	CantonID      int      `json:"canton_id,omitempty"`
	Address       string   `json:"address,omitempty"`
	Verified      *bool    `json:"verified,omitempty"`
	PhoneVerified *bool    `json:"phone_verified,omitempty"`
	EmailVerified *bool    `json:"email_verified,omitempty"`
	Credit        *float64 `json:"credit,omitempty"`
	Avatar        string   `json:"avatar,omitempty"`
	CreatedAt     string   `json:"created_at,omitempty"`
}

// AuthSource describes where the active OLX credential originated.
type AuthSource string

const (
	AuthSourceNone     AuthSource = "none"
	AuthSourceMemory   AuthSource = "memory"
	AuthSourceEnvToken AuthSource = "env:OLX_TOKEN"
	AuthSourceFile     AuthSource = "auth.json"
	AuthSourceEnvCreds AuthSource = "env:OLX_USERNAME"
	AuthSourceLegacy   AuthSource = "env:OLX_CLIENT_ID"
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
