package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/mustafaGlobal/pik-mcp/internal/core/domain"
	"github.com/mustafaGlobal/pik-mcp/internal/core/port"
)

type ordersStubGateway struct {
	port.PikGateway
	lastRole    string
	confirmedID int
	cancelledID int
	cancelWhy   string
	order       domain.DeliveryOrder
}

func (g *ordersStubGateway) ListOrders(_ context.Context, role string, page int) (domain.OrdersPage, error) {
	g.lastRole = role
	return domain.OrdersPage{
		Role:     role,
		Page:     page,
		LastPage: 1,
		Total:    1,
		Orders:   []domain.DeliveryOrder{g.order},
	}, nil
}

func (g *ordersStubGateway) GetOrder(_ context.Context, _ int) (domain.DeliveryOrder, error) {
	return g.order, nil
}

func (g *ordersStubGateway) ConfirmOrder(_ context.Context, orderID int) (domain.OrderMutationResult, error) {
	g.confirmedID = orderID
	return domain.OrderMutationResult{OrderID: orderID, Action: "confirm", Message: "Potvrđeno"}, nil
}

func (g *ordersStubGateway) CancelOrder(_ context.Context, orderID int, reason string) (domain.OrderMutationResult, error) {
	g.cancelledID = orderID
	g.cancelWhy = reason
	return domain.OrderMutationResult{OrderID: orderID, Action: "cancel", Message: "Otkazano"}, nil
}

var _ port.PikOrdersGateway = (*ordersStubGateway)(nil)

func TestCLIOrdersCommands(t *testing.T) {
	gw := &ordersStubGateway{
		order: domain.DeliveryOrder{
			ID:             3711066,
			CustomCode:     "OLX3711066",
			TrackingNumber: "BH123456",
			Status:         domain.OrderStatus{ID: 1, Title: "Odobreno"},
			Carrier:        &domain.OrderCarrier{ID: 2, Title: "BH Post Express"},
			Buyer:          domain.OrderParty{Username: "mustafa1234567", City: "Tuzla"},
			Seller:         domain.OrderParty{Username: "vujs", City: "Banja Luka"},
			Listings:       []domain.OrderListing{{ID: 79571154, Title: "Laptop Lenovo i5", URL: "https://olx.ba/artikal/79571154"}},
			Price:          450,
			DeliveryPrice:  11,
			TotalPrice:     461,
			StatusUpdates:  []domain.OrderStatusUpdate{{Status: 1, Title: "Odobreno", Timestamp: 1796148964}},
		},
	}

	// orders list --role buying --json
	var out bytes.Buffer
	code := Run(context.Background(), []string{"pik", "orders", "list", "--role", "buying", "--json"}, gw, &out)
	if code != 0 {
		t.Fatalf("orders list exit=%d out=%s", code, out.String())
	}
	var gotPage domain.OrdersPage
	if err := json.Unmarshal(out.Bytes(), &gotPage); err != nil {
		t.Fatalf("decode orders json: %v", err)
	}
	if len(gotPage.Orders) != 1 || gotPage.Orders[0].ID != 3711066 {
		t.Fatalf("unexpected orders list: %+v", gotPage)
	}

	// orders show 3711066 (human)
	out.Reset()
	code = Run(context.Background(), []string{"pik", "orders", "show", "3711066"}, gw, &out)
	if code != 0 || !strings.Contains(out.String(), "OLX3711066") || !strings.Contains(out.String(), "BH Post Express") {
		t.Fatalf("orders show failed: code=%d out=%s", code, out.String())
	}

	// accept & cancel require --yes
	out.Reset()
	if code := Run(context.Background(), []string{"pik", "orders", "accept", "3711066"}, gw, &out); code == 0 {
		t.Fatal("expected orders accept without --yes to fail")
	}
	if code := Run(context.Background(), []string{"pik", "orders", "cancel", "3711066"}, gw, &out); code == 0 {
		t.Fatal("expected orders cancel without --yes to fail")
	}
	if gw.confirmedID != 0 || gw.cancelledID != 0 {
		t.Fatal("gateway must not be called without --yes")
	}

	// accept --yes --json
	out.Reset()
	code = Run(context.Background(), []string{"pik", "orders", "accept", "3711066", "--yes", "--json"}, gw, &out)
	if code != 0 || gw.confirmedID != 3711066 {
		t.Fatalf("orders accept --yes failed: code=%d confirmedID=%d out=%s", code, gw.confirmedID, out.String())
	}

	// cancel --yes --reason "Nema na stanju" --json
	out.Reset()
	code = Run(context.Background(), []string{"pik", "orders", "cancel", "3711066", "--yes", "--reason", "Nema na stanju", "--json"}, gw, &out)
	if code != 0 || gw.cancelledID != 3711066 || gw.cancelWhy != "Nema na stanju" {
		t.Fatalf("orders cancel --yes failed: code=%d id=%d reason=%q out=%s", code, gw.cancelledID, gw.cancelWhy, out.String())
	}
}
