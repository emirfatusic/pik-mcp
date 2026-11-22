package olx

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/mustafaGlobal/pik-mcp/internal/core/domain"
)

// Wire shapes of the OLX.ba JSON API. Transport concerns stay in the
// adapter; the core only sees domain types.

type adListResponse struct {
	Data []domain.Ad `json:"data"`
	Meta struct {
		Total       int `json:"total"`
		LastPage    int `json:"last_page"`
		CurrentPage int `json:"current_page"`
		PerPage     int `json:"per_page"`
	} `json:"meta"`
}

type categoryListResponse struct {
	Data []domain.Category `json:"data"`
}

type categorySuggestResponse struct {
	Data []domain.CategorySuggestion `json:"data"`
}

type categoryDetailResponse struct {
	Data domain.CategoryDetail `json:"data"`
}

type rawDataResponse struct {
	Data json.RawMessage `json:"data"`
}

type attributeListResponse struct {
	Data []domain.CategoryAttribute `json:"data"`
}

type locationListResponse struct {
	Data []domain.Country `json:"data"`
}

type cityListResponse struct {
	Data []domain.City `json:"data"`
}

type brandListResponse struct {
	Data []domain.Brand   `json:"data"`
	Meta domain.BrandMeta `json:"meta"`
}

type modelListResponse struct {
	Data []domain.Model `json:"data"`
}

type loginRequest struct {
	Username   string `json:"username"`
	Password   string `json:"password"`
	DeviceName string `json:"device_name"`
}

type userProfileWire struct {
	ID            int      `json:"id"`
	Username      string   `json:"username"`
	Email         string   `json:"email"`
	FirstName     string   `json:"first_name"`
	LastName      string   `json:"last_name"`
	Type          string   `json:"type"`
	Phone         string   `json:"phone"`
	CityID        int      `json:"city_id"`
	CantonID      int      `json:"canton_id"`
	Address       string   `json:"address"`
	Verified      *bool    `json:"verified"`
	PhoneVerified *bool    `json:"phone_verified"`
	EmailVerified *bool    `json:"email_verified"`
	Credit        *float64 `json:"credit"`
	Credits       *float64 `json:"credits"`
	OLXCredit     *float64 `json:"olx_credit"`
	Balance       *float64 `json:"balance"`
	Avatar        string        `json:"avatar"`
	CreatedAt     flexTimestamp `json:"created_at"`
}

func (u userProfileWire) toDomain() domain.UserProfile {
	credit := u.Credit
	if credit == nil {
		credit = u.OLXCredit
	}
	if credit == nil {
		credit = u.Credits
	}
	if credit == nil {
		credit = u.Balance
	}
	return domain.UserProfile{
		ID:            u.ID,
		Username:      u.Username,
		Email:         u.Email,
		FirstName:     u.FirstName,
		LastName:      u.LastName,
		Type:          u.Type,
		Phone:         u.Phone,
		CityID:        u.CityID,
		CantonID:      u.CantonID,
		Address:       u.Address,
		Verified:      u.Verified,
		PhoneVerified: u.PhoneVerified,
		EmailVerified: u.EmailVerified,
		Credit:        credit,
		Avatar:        u.Avatar,
		CreatedAt:     string(u.CreatedAt),
	}
}

// flexTimestamp decodes either a JSON string timestamp, null, or a numeric
// Unix timestamp (seconds or milliseconds) into an RFC3339 string.
type flexTimestamp string

func (t *flexTimestamp) UnmarshalJSON(data []byte) error {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		*t = ""
		return nil
	}
	if trimmed[0] == '"' {
		var s string
		if err := json.Unmarshal(trimmed, &s); err != nil {
			return err
		}
		*t = flexTimestamp(strings.TrimSpace(s))
		return nil
	}
	n, err := strconv.ParseInt(string(trimmed), 10, 64)
	if err != nil {
		f, ferr := strconv.ParseFloat(string(trimmed), 64)
		if ferr != nil {
			*t = flexTimestamp(string(trimmed))
			return nil
		}
		n = int64(f)
	}
	if n <= 0 {
		*t = ""
		return nil
	}
	if n >= 1_000_000_000_000 {
		n /= 1000
	}
	*t = flexTimestamp(time.Unix(n, 0).UTC().Format(time.RFC3339))
	return nil
}

type loginResponse struct {
	Token       string           `json:"token"`
	AccessToken string           `json:"access_token"`
	User        *userProfileWire `json:"user"`
}

func decodeUserProfile(body []byte) (domain.UserProfile, error) {
	trimmed := bytes.TrimSpace(body)
	var envelope struct {
		User *userProfileWire `json:"user"`
		Data *userProfileWire `json:"data"`
	}
	if err := json.Unmarshal(trimmed, &envelope); err == nil {
		if envelope.User != nil {
			return envelope.User.toDomain(), nil
		}
		if envelope.Data != nil {
			return envelope.Data.toDomain(), nil
		}
	}
	var direct userProfileWire
	if err := json.Unmarshal(trimmed, &direct); err != nil {
		return domain.UserProfile{}, fmt.Errorf("error decoding user profile JSON: %w", err)
	}
	return direct.toDomain(), nil
}
