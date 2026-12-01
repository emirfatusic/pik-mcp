package pik

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/mustafaGlobal/pik-mcp/internal/core/domain"
	"github.com/mustafaGlobal/pik-mcp/internal/core/port"
)

const maxOrderLookupPages = 20

type deliveryOrderDTO struct {
	ID             int     `json:"id"`
	CustomCode     string  `json:"custom_code"`
	TrackingNumber string  `json:"tracking_number"`
	TrackingURL    *string `json:"tracking_url"`
	ExternalID     int64   `json:"external_id"`
	ExternalIDText string  `json:"external_id_text"`
	Status         struct {
		ID          int    `json:"id"`
		Title       string `json:"title"`
		Description string `json:"description"`
	} `json:"status"`
	StatusUpdates []struct {
		Status      int    `json:"status"`
		Title       string `json:"title"`
		Description string `json:"description"`
		Timestamp   int64  `json:"timestamp"`
	} `json:"status_updates"`
	DeliveryType *struct {
		ID          int    `json:"id"`
		Label       string `json:"label"`
		Title       string `json:"title"`
		Description string `json:"description"`
	} `json:"delivery_type"`
	Buyer struct {
		ID       int    `json:"id"`
		Username string `json:"username"`
		Name     string `json:"name"`
		City     string `json:"city"`
		Avatar   string `json:"avatar"`
		Location *struct {
			Name string `json:"name"`
		} `json:"location"`
	} `json:"buyer"`
	Seller struct {
		ID       int    `json:"id"`
		Username string `json:"username"`
		Name     string `json:"name"`
		Avatar   string `json:"avatar"`
		Location *struct {
			Name string `json:"name"`
		} `json:"location"`
	} `json:"seller"`
	Listings []struct {
		ID           int      `json:"id"`
		Title        string   `json:"title"`
		Slug         string   `json:"slug"`
		DisplayPrice string   `json:"display_price"`
		Price        *float64 `json:"price"`
	} `json:"listings"`
	OriginalPrice         float64 `json:"original_price"`
	OriginalDeliveryPrice float64 `json:"original_delivery_price"`
	TotalPrice            string  `json:"total_price"`
	SellerPaysFee         bool    `json:"seller_pays_fee"`
	Note                  *string `json:"note"`
	CanCancel             bool    `json:"can_cancel"`
	CanGenerateSlip       bool    `json:"can_generate_slip"`
	CanLeaveFeedback      bool    `json:"can_leave_feedback"`
	HasFeedback           bool    `json:"has_feedback"`
	IsDelayed             bool    `json:"is_delayed"`
	IsDeliveryLate        bool    `json:"is_delivery_late"`
	DeliveredAt           int64   `json:"delivered_at"`
	CreatedAt             int64   `json:"created_at"`
	UpdatedAt             int64   `json:"updated_at"`
}

func parseLocalizedAmount(raw string, fallback float64) float64 {
	s := strings.TrimSpace(raw)
	if s == "" {
		return fallback
	}
	s = strings.ReplaceAll(s, ".", "")
	s = strings.ReplaceAll(s, ",", ".")
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return fallback
	}
	return v
}

func (o deliveryOrderDTO) toDomain() domain.DeliveryOrder {
	trackingURL := ""
	if o.TrackingURL != nil {
		trackingURL = *o.TrackingURL
	}
	note := ""
	if o.Note != nil {
		note = *o.Note
	}
	var carrier *domain.OrderCarrier
	if o.DeliveryType != nil && (o.DeliveryType.ID > 0 || o.DeliveryType.Title != "") {
		carrier = &domain.OrderCarrier{
			ID:          o.DeliveryType.ID,
			Label:       o.DeliveryType.Label,
			Title:       o.DeliveryType.Title,
			Description: o.DeliveryType.Description,
		}
	}
	buyerCity := o.Buyer.City
	if buyerCity == "" && o.Buyer.Location != nil {
		buyerCity = o.Buyer.Location.Name
	}
	sellerCity := ""
	if o.Seller.Location != nil {
		sellerCity = o.Seller.Location.Name
	}
	updates := make([]domain.OrderStatusUpdate, 0, len(o.StatusUpdates))
	for _, u := range o.StatusUpdates {
		updates = append(updates, domain.OrderStatusUpdate{
			Status:      u.Status,
			Title:       u.Title,
			Description: u.Description,
			Timestamp:   u.Timestamp,
		})
	}
	listings := make([]domain.OrderListing, 0, len(o.Listings))
	for _, l := range o.Listings {
		u := ""
		if l.Slug != "" {
			u = "https://olx.ba/artikal/" + l.Slug
		} else if l.ID > 0 {
			u = fmt.Sprintf("https://olx.ba/artikal/%d", l.ID)
		}
		listings = append(listings, domain.OrderListing{
			ID:           l.ID,
			Title:        l.Title,
			Slug:         l.Slug,
			DisplayPrice: l.DisplayPrice,
			Price:        l.Price,
			URL:          u,
		})
	}
	total := parseLocalizedAmount(o.TotalPrice, o.OriginalPrice+o.OriginalDeliveryPrice)

	return domain.DeliveryOrder{
		ID:             o.ID,
		CustomCode:     o.CustomCode,
		TrackingNumber: o.TrackingNumber,
		TrackingURL:    trackingURL,
		ExternalID:     o.ExternalID,
		ExternalIDText: o.ExternalIDText,
		Status: domain.OrderStatus{
			ID:          o.Status.ID,
			Title:       o.Status.Title,
			Description: o.Status.Description,
		},
		StatusUpdates: updates,
		Carrier:       carrier,
		Buyer: domain.OrderParty{
			ID:       o.Buyer.ID,
			Username: o.Buyer.Username,
			Name:     o.Buyer.Name,
			City:     buyerCity,
			Avatar:   o.Buyer.Avatar,
		},
		Seller: domain.OrderParty{
			ID:       o.Seller.ID,
			Username: o.Seller.Username,
			Name:     o.Seller.Name,
			City:     sellerCity,
			Avatar:   o.Seller.Avatar,
		},
		Listings:         listings,
		Price:            o.OriginalPrice,
		DeliveryPrice:    o.OriginalDeliveryPrice,
		TotalPrice:       total,
		SellerPaysFee:    o.SellerPaysFee,
		Note:             note,
		CanCancel:        o.CanCancel,
		CanGenerateSlip:  o.CanGenerateSlip,
		CanLeaveFeedback: o.CanLeaveFeedback,
		HasFeedback:      o.HasFeedback,
		IsDelayed:        o.IsDelayed,
		IsDeliveryLate:   o.IsDeliveryLate,
		DeliveredAt:      o.DeliveredAt,
		CreatedAt:        o.CreatedAt,
		UpdatedAt:        o.UpdatedAt,
	}
}

type deliveryOrdersResponseDTO struct {
	Data []deliveryOrderDTO `json:"data"`
	Meta struct {
		CurrentPage int `json:"current_page"`
		LastPage    int `json:"last_page"`
		PerPage     int `json:"per_page"`
		Total       int `json:"total"`
	} `json:"meta"`
}

// ListOrders implements port.PikOrdersGateway.
func (c *Client) ListOrders(ctx context.Context, role string, page int) (domain.OrdersPage, error) {
	parsedRole, err := domain.ParseOrderRole(role)
	if err != nil {
		return domain.OrdersPage{}, err
	}
	if page <= 0 {
		page = 1
	}

	q := url.Values{"page": {strconv.Itoa(page)}}
	if parsedRole != "" {
		q.Set("role", parsedRole)
	}
	endpoint := c.baseURL() + "/delivery?" + q.Encode()

	body, err := c.doAuthed(ctx, http.MethodGet, endpoint, nil, true, true)
	if err != nil {
		return domain.OrdersPage{}, err
	}

	var resp deliveryOrdersResponseDTO
	if err := json.Unmarshal(body, &resp); err != nil {
		return domain.OrdersPage{}, fmt.Errorf("error decoding delivery orders JSON: %w", err)
	}

	orders := make([]domain.DeliveryOrder, 0, len(resp.Data))
	for _, item := range resp.Data {
		orders = append(orders, item.toDomain())
	}

	currentPage := resp.Meta.CurrentPage
	if currentPage <= 0 {
		currentPage = page
	}
	lastPage := resp.Meta.LastPage
	if lastPage <= 0 {
		lastPage = currentPage
	}

	return domain.OrdersPage{
		Role:     parsedRole,
		Orders:   orders,
		Page:     currentPage,
		LastPage: lastPage,
		PerPage:  resp.Meta.PerPage,
		Total:    resp.Meta.Total,
	}, nil
}

// GetOrder implements port.PikOrdersGateway.
func (c *Client) GetOrder(ctx context.Context, orderID int) (domain.DeliveryOrder, error) {
	if orderID <= 0 {
		return domain.DeliveryOrder{}, fmt.Errorf("order_id must be positive")
	}
	for page := 1; page <= maxOrderLookupPages; page++ {
		res, err := c.ListOrders(ctx, "", page)
		if err != nil {
			return domain.DeliveryOrder{}, err
		}
		for _, o := range res.Orders {
			if o.ID == orderID {
				return o, nil
			}
		}
		if page >= res.LastPage || len(res.Orders) == 0 {
			break
		}
	}
	return domain.DeliveryOrder{}, &port.APIError{
		Status:   http.StatusNotFound,
		Method:   http.MethodGet,
		Endpoint: fmt.Sprintf("/delivery/%d", orderID),
		Message:  fmt.Sprintf("delivery order %d not found", orderID),
		Err:      port.ErrNotFound,
	}
}

// ConfirmOrder implements port.PikOrdersGateway.
func (c *Client) ConfirmOrder(ctx context.Context, orderID int) (domain.OrderMutationResult, error) {
	if orderID <= 0 {
		return domain.OrderMutationResult{}, fmt.Errorf("order_id must be positive")
	}
	endpoint := fmt.Sprintf("%s/delivery/%d/confirm", c.baseURL(), orderID)
	body, err := c.doAuthed(ctx, http.MethodPost, endpoint, []byte("{}"), true, true)
	if err != nil {
		return domain.OrderMutationResult{}, err
	}
	return decodeOrderMutation(orderID, "confirm", body), nil
}

// CancelOrder implements port.PikOrdersGateway.
func (c *Client) CancelOrder(ctx context.Context, orderID int, reason string) (domain.OrderMutationResult, error) {
	if orderID <= 0 {
		return domain.OrderMutationResult{}, fmt.Errorf("order_id must be positive")
	}
	reqBody := map[string]any{}
	if r := strings.TrimSpace(reason); r != "" {
		reqBody["reason"] = r
	}
	payload, err := json.Marshal(reqBody)
	if err != nil {
		return domain.OrderMutationResult{}, fmt.Errorf("encode cancel order payload: %w", err)
	}
	endpoint := fmt.Sprintf("%s/delivery/%d/cancel", c.baseURL(), orderID)
	body, err := c.doAuthed(ctx, http.MethodPost, endpoint, payload, true, true)
	if err != nil {
		return domain.OrderMutationResult{}, err
	}
	return decodeOrderMutation(orderID, "cancel", body), nil
}

func decodeOrderMutation(orderID int, action string, body []byte) domain.OrderMutationResult {
	res := domain.OrderMutationResult{
		OrderID: orderID,
		Action:  action,
	}
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) == 0 {
		return res
	}
	var env struct {
		Message string            `json:"message"`
		Data    *deliveryOrderDTO `json:"data"`
	}
	if err := json.Unmarshal(trimmed, &env); err == nil {
		res.Message = env.Message
		if env.Data != nil && env.Data.ID > 0 {
			o := env.Data.toDomain()
			res.Order = &o
		}
	}
	return res
}
