package domain

import (
	"fmt"
	"strings"
)

// OrderStatus represents the current state of an OLX Delivery (Brza dostava) order.
type OrderStatus struct {
	ID          int    `json:"id"`
	Title       string `json:"title"`
	Description string `json:"description,omitempty"`
}

// OrderStatusUpdate represents one timestamped status transition in order tracking history.
type OrderStatusUpdate struct {
	Status      int    `json:"status"`
	Title       string `json:"title"`
	Description string `json:"description,omitempty"`
	Timestamp   int64  `json:"timestamp,omitempty"`
}

// OrderCarrier describes the courier service handling an OLX Delivery shipment.
type OrderCarrier struct {
	ID          int    `json:"id"`
	Label       string `json:"label,omitempty"`
	Title       string `json:"title"`
	Description string `json:"description,omitempty"`
}

// OrderParty identifies either the buyer or the seller on a delivery order.
type OrderParty struct {
	ID       int    `json:"id,omitempty"`
	Username string `json:"username"`
	Name     string `json:"name,omitempty"`
	City     string `json:"city,omitempty"`
	Avatar   string `json:"avatar,omitempty"`
}

// OrderListing summarizes a listing included in a delivery order.
type OrderListing struct {
	ID           int      `json:"id"`
	Title        string   `json:"title"`
	Slug         string   `json:"slug,omitempty"`
	DisplayPrice string   `json:"display_price,omitempty"`
	Price        *float64 `json:"price,omitempty"`
	URL          string   `json:"url,omitempty"`
}

// DeliveryOrder represents one OLX Delivery (Brza dostava) order and its tracking info.
type DeliveryOrder struct {
	ID               int                 `json:"id"`
	CustomCode       string              `json:"custom_code,omitempty"`
	TrackingNumber   string              `json:"tracking_number,omitempty"`
	TrackingURL      string              `json:"tracking_url,omitempty"`
	ExternalID       int64               `json:"external_id,omitempty"`
	ExternalIDText   string              `json:"external_id_text,omitempty"`
	Status           OrderStatus         `json:"status"`
	StatusUpdates    []OrderStatusUpdate `json:"status_updates,omitempty"`
	Carrier          *OrderCarrier       `json:"carrier,omitempty"`
	Buyer            OrderParty          `json:"buyer"`
	Seller           OrderParty          `json:"seller"`
	Listings         []OrderListing      `json:"listings,omitempty"`
	Price            float64             `json:"price"`
	DeliveryPrice    float64             `json:"delivery_price"`
	TotalPrice       float64             `json:"total_price"`
	SellerPaysFee    bool                `json:"seller_pays_fee,omitempty"`
	Note             string              `json:"note,omitempty"`
	CanCancel        bool                `json:"can_cancel"`
	CanGenerateSlip  bool                `json:"can_generate_slip"`
	CanLeaveFeedback bool                `json:"can_leave_feedback"`
	HasFeedback      bool                `json:"has_feedback"`
	IsDelayed        bool                `json:"is_delayed,omitempty"`
	IsDeliveryLate   bool                `json:"is_delivery_late,omitempty"`
	DeliveredAt      int64               `json:"delivered_at,omitempty"`
	CreatedAt        int64               `json:"created_at,omitempty"`
	UpdatedAt        int64               `json:"updated_at,omitempty"`
}

// OrdersPage is one paginated page of OLX Delivery orders.
type OrdersPage struct {
	Role     string          `json:"role,omitempty"`
	Orders   []DeliveryOrder `json:"orders"`
	Page     int             `json:"page"`
	LastPage int             `json:"last_page"`
	PerPage  int             `json:"per_page"`
	Total    int             `json:"total"`
}

// OrderMutationResult summarizes an order confirmation or cancellation.
type OrderMutationResult struct {
	OrderID int            `json:"order_id"`
	Action  string         `json:"action"`
	Message string         `json:"message,omitempty"`
	Order   *DeliveryOrder `json:"order,omitempty"`
}

// ParseOrderRole normalizes an order role filter to "", "buying", or "selling".
func ParseOrderRole(raw string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "all":
		return "", nil
	case "buying", "outgoing", "buyer":
		return "buying", nil
	case "selling", "incoming", "seller":
		return "selling", nil
	default:
		return "", fmt.Errorf("invalid order role %q: must be 'all', 'buying' (outgoing), or 'selling' (incoming)", raw)
	}
}
