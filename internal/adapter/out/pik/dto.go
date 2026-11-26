package pik

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/mustafaGlobal/pik-mcp/internal/core/domain"
)

// Wire shapes of the PIK JSON API. Transport concerns stay in the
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
	Address         string           `json:"address"`
	Verified        *bool            `json:"verified"`
	PhoneVerified   *bool            `json:"phone_verified"`
	EmailVerified   *bool            `json:"email_verified"`
	Credit          *float64         `json:"credit"`
	Credits         *float64         `json:"credits"`
	PikCredit       *float64         `json:"olx_credit"`
	Balance         *float64         `json:"balance"`
	Avatar          string           `json:"avatar"`
	CreatedAt       flexTimestamp    `json:"created_at"`
	AvgResponseTime *float64         `json:"avg_response_time"`
	Medals          json.RawMessage  `json:"medals"`
	Feedbacks       json.RawMessage  `json:"feedbacks"`
	Location        *userLocationWire `json:"location"`
	Shop            *shopInfoWire    `json:"shop"`
}

type shopInfoWire struct {
	Package      string          `json:"package"`
	Registered   *bool           `json:"registered"`
	BusinessName string          `json:"business_name"`
	BusinessVAT  string          `json:"business_vat"`
	Web          string          `json:"web"`
	Description  string          `json:"description"`
	WorkingHours json.RawMessage `json:"working_hours"`
	EndsAt       flexTimestamp   `json:"ends_at"`
}

type userLocationWire struct {
	CityID   int             `json:"city_id"`
	CityName string          `json:"city_name"`
	Name     string          `json:"name"`
	CantonID int             `json:"canton_id"`
	Address  string          `json:"address"`
	Lat      json.RawMessage `json:"lat"`
	Lon      json.RawMessage `json:"lon"`
}

func (u userProfileWire) toDomain() domain.UserProfile {
	credit := u.Credit
	if credit == nil {
		credit = u.PikCredit
	}
	if credit == nil {
		credit = u.Credits
	}
	if credit == nil {
		credit = u.Balance
	}
	prof := domain.UserProfile{
		ID:              u.ID,
		Username:        u.Username,
		Email:           u.Email,
		FirstName:       u.FirstName,
		LastName:        u.LastName,
		Type:            u.Type,
		Phone:           u.Phone,
		CityID:          u.CityID,
		CantonID:        u.CantonID,
		Address:         u.Address,
		Verified:        u.Verified,
		PhoneVerified:   u.PhoneVerified,
		EmailVerified:   u.EmailVerified,
		Credit:          credit,
		Avatar:          u.Avatar,
		CreatedAt:       string(u.CreatedAt),
		AvgResponseTime: u.AvgResponseTime,
		Medals:          decodeMedals(u.Medals),
		Feedbacks:       decodeFeedbackSummary(u.Feedbacks),
	}
	if strings.TrimSpace(u.Username) != "" {
		prof.PublicURL = "https://olx.ba/profil/" + strings.TrimSpace(u.Username)
	}
	if u.Location != nil {
		loc := &domain.UserLocation{
			CityID:   u.Location.CityID,
			CityName: strings.TrimSpace(u.Location.CityName),
			CantonID: u.Location.CantonID,
			Address:  strings.TrimSpace(u.Location.Address),
			Lat:      parseFlexFloat(u.Location.Lat),
			Lon:      parseFlexFloat(u.Location.Lon),
		}
		if loc.CityName == "" {
			loc.CityName = strings.TrimSpace(u.Location.Name)
		}
		if loc.CityID > 0 || loc.CityName != "" || loc.CantonID > 0 || loc.Address != "" || loc.Lat != 0 || loc.Lon != 0 {
			prof.Location = loc
		}
	}
	if u.Shop != nil {
		shop := &domain.ShopInfo{
			Package:      strings.TrimSpace(u.Shop.Package),
			Registered:   u.Shop.Registered,
			BusinessName: strings.TrimSpace(u.Shop.BusinessName),
			BusinessVAT:  strings.TrimSpace(u.Shop.BusinessVAT),
			Web:          strings.TrimSpace(u.Shop.Web),
			Description:  strings.TrimSpace(u.Shop.Description),
			WorkingHours: decodeWorkingHours(u.Shop.WorkingHours),
			EndsAt:       string(u.Shop.EndsAt),
		}
		if shop.Package != "" || shop.Registered != nil || shop.BusinessName != "" || shop.BusinessVAT != "" ||
			shop.Web != "" || shop.Description != "" || shop.WorkingHours != "" || shop.EndsAt != "" {
			prof.Shop = shop
		}
	}
	return prof
}

func decodeMedals(raw json.RawMessage) []string {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil
	}
	var strs []string
	if json.Unmarshal(trimmed, &strs) == nil {
		out := make([]string, 0, len(strs))
		for _, s := range strs {
			if s = strings.TrimSpace(s); s != "" {
				out = append(out, s)
			}
		}
		return out
	}
	var objs []struct {
		Slug  string `json:"slug"`
		Name  string `json:"name"`
		Title string `json:"title"`
		Code  string `json:"code"`
	}
	if json.Unmarshal(trimmed, &objs) == nil {
		out := make([]string, 0, len(objs))
		for _, o := range objs {
			label := strings.TrimSpace(o.Slug)
			if label == "" {
				label = strings.TrimSpace(o.Name)
			}
			if label == "" {
				label = strings.TrimSpace(o.Title)
			}
			if label == "" {
				label = strings.TrimSpace(o.Code)
			}
			if label != "" {
				out = append(out, label)
			}
		}
		return out
	}
	return nil
}

func decodeFeedbackSummary(raw json.RawMessage) *domain.UserFeedbackSummary {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil
	}
	var obj struct {
		Positive int `json:"positive"`
		Negative int `json:"negative"`
		Neutral  int `json:"neutral"`
		Total    int `json:"total"`
	}
	if json.Unmarshal(trimmed, &obj) != nil {
		return nil
	}
	if obj.Total == 0 {
		obj.Total = obj.Positive + obj.Negative + obj.Neutral
	}
	if obj.Positive == 0 && obj.Negative == 0 && obj.Neutral == 0 && obj.Total == 0 {
		return nil
	}
	return &domain.UserFeedbackSummary{
		Positive: obj.Positive,
		Negative: obj.Negative,
		Neutral:  obj.Neutral,
		Total:    obj.Total,
	}
}

func decodeWorkingHours(raw json.RawMessage) string {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return ""
	}
	var s string
	if json.Unmarshal(trimmed, &s) == nil {
		return strings.TrimSpace(s)
	}
	return string(trimmed)
}

func parseFlexFloat(raw json.RawMessage) float64 {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return 0
	}
	var f float64
	if json.Unmarshal(trimmed, &f) == nil {
		return f
	}
	var s string
	if json.Unmarshal(trimmed, &s) == nil {
		if parsed, err := strconv.ParseFloat(strings.TrimSpace(s), 64); err == nil {
			return parsed
		}
	}
	return 0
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
