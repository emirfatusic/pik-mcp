package tui

import (
	"context"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/mustafaGlobal/pik-mcp/internal/core/domain"
	"github.com/mustafaGlobal/pik-mcp/internal/core/port"
)

// stubGateway returns canned data so the picker flow can be driven without
// hitting the network.
type stubGateway struct{}

func (stubGateway) SearchAds(context.Context, domain.SearchQuery) (domain.SearchResult, error) {
	return domain.SearchResult{}, nil
}
func (stubGateway) Listing(context.Context, int) (domain.ListingDetail, error) {
	return domain.ListingDetail{}, nil
}
func (stubGateway) Categories(context.Context) ([]domain.Category, error) {
	return []domain.Category{{ID: 1, Name: "Vozila"}, {ID: 2, Name: "Nekretnine"}}, nil
}
func (stubGateway) CategoryAttributes(context.Context, int) ([]domain.CategoryAttribute, error) {
	return nil, nil
}
func (stubGateway) Locations(context.Context) ([]domain.Country, error) { return nil, nil }
func (stubGateway) Cities(context.Context, int) ([]domain.City, error)  { return nil, nil }
func (stubGateway) Brands(context.Context, int) ([]domain.Brand, domain.BrandMeta, error) {
	return []domain.Brand{{ID: 10, Name: "Audi"}}, domain.BrandMeta{}, nil
}
func (stubGateway) Models(context.Context, int, int) ([]domain.Model, error) { return nil, nil }

var _ port.PikGateway = stubGateway{}

// TestSearchFormOpensCategoryPicker guards the state transition that opens the
// picker — a regression that silently kept the form focused on Enter.
func TestSearchFormOpensCategoryPicker(t *testing.T) {
	m := newSearchModel(context.Background(), stubGateway{})
	m.width, m.height = 90, 30
	for m.form.focus != fieldCategory {
		m.form.focusNext()
	}

	m, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if m.state != statePicker {
		t.Fatalf("enter on category should open the picker, state=%v", m.state)
	}
	if cmd == nil {
		t.Fatal("opening the picker should return a fetch command")
	}

	fetched, ok := cmd().(pickerFetchedMsg)
	if !ok {
		t.Fatalf("expected pickerFetchedMsg, got %T", cmd())
	}
	if fetched.err != "" {
		t.Fatalf("fetch error: %s", fetched.err)
	}
	m, _ = m.Update(fetched)

	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if m.state != stateForm {
		t.Fatalf("selecting should return to the form, state=%v", m.state)
	}
	if m.form.categoryID != 1 || m.form.categoryName != "Vozila" {
		t.Fatalf("category not applied: id=%d name=%q", m.form.categoryID, m.form.categoryName)
	}
}

// TestBrandPickerRequiresCategory guards the prerequisite: a brand needs a
// category before the picker opens.
func TestBrandPickerRequiresCategory(t *testing.T) {
	m := newSearchModel(context.Background(), stubGateway{})
	for m.form.focus != fieldBrand {
		m.form.focusNext()
	}
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if m.state != stateForm {
		t.Fatalf("brand without category should stay on the form, state=%v", m.state)
	}
	if m.err == "" {
		t.Fatal("brand without category should set an error")
	}
}
