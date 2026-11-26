package tui

import (
	"context"
	"strings"

	"github.com/charmbracelet/bubbles/list"
	tea "github.com/charmbracelet/bubbletea"

	"github.com/mustafaGlobal/pik-mcp/internal/core/domain"
	"github.com/mustafaGlobal/pik-mcp/internal/core/port"
)

// pickerKind selects which filter list a picker shows.
type pickerKind int

const (
	pickCategories pickerKind = iota
	pickBrands
	pickModels
	pickCantons
	pickCities
)

func (k pickerKind) title() string {
	switch k {
	case pickCategories:
		return "Categories"
	case pickBrands:
		return "Brands"
	case pickModels:
		return "Models"
	case pickCantons:
		return "Cantons"
	case pickCities:
		return "Cities"
	}
	return "?"
}

// pickerModel wraps a bubbles list. Items are filtered as the user types;
// enter returns the selection to the form.
type pickerModel struct {
	ctx     context.Context
	gateway port.PikGateway
	kind    pickerKind
	list    list.Model

	categoryID int
	brandID    int
	cantonID   int

	loading bool
	err     string
}

// pickItem is a list item carrying the PIK ID and display name.
type pickItem struct {
	id   int
	name string
	desc string
}

func (i pickItem) FilterValue() string { return i.name + " " + i.desc }
func (i pickItem) Title() string       { return i.name }
func (i pickItem) Description() string { return i.desc }

// pickerSelectMsg carries a chosen filter value back to the form.
type pickerSelectMsg struct {
	kind pickerKind
	id   int
	name string
}

// pickerFetchedMsg delivers the fetched items of a picker.
type pickerFetchedMsg struct {
	kind  pickerKind
	items []pickItem
	err   string
}

func newPicker(ctx context.Context, gateway port.PikGateway, kind pickerKind,
	categoryID, brandID, cantonID, width, height int) pickerModel {

	l := list.New(nil, newPickerDelegate(), width, height)
	l.Title = kind.title()
	l.SetShowTitle(false)
	l.SetShowHelp(false)
	l.SetShowStatusBar(true)
	l.SetStatusBarItemName("item", "items")
	l.SetShowPagination(true)
	l.SetFilteringEnabled(true)
	l.DisableQuitKeybindings()
	l.Styles.TitleBar = styleDim
	l.Styles.PaginationStyle = styleDim
	l.Styles.HelpStyle = styleDim
	l.Styles.StatusBar = styleDim

	return pickerModel{
		ctx:        ctx,
		gateway:    gateway,
		kind:       kind,
		list:       l,
		categoryID: categoryID,
		brandID:    brandID,
		cantonID:   cantonID,
		loading:    true,
	}
}

// fetch returns the command that loads the picker's items.
func (p pickerModel) fetch() tea.Cmd {
	kind := p.kind
	cat, brand, canton := p.categoryID, p.brandID, p.cantonID
	return func() tea.Msg {
		items, err := fetchPickerItems(p.ctx, p.gateway, kind, cat, brand, canton)
		if err != nil {
			return pickerFetchedMsg{kind: kind, err: err.Error()}
		}
		return pickerFetchedMsg{kind: kind, items: items}
	}
}

func fetchPickerItems(ctx context.Context, gateway port.PikGateway, kind pickerKind,
	categoryID, brandID, cantonID int) ([]pickItem, error) {

	switch kind {
	case pickCategories:
		cats, err := gateway.Categories(ctx)
		if err != nil {
			return nil, err
		}
		var items []pickItem
		var walk func([]domain.Category, int)
		walk = func(cats []domain.Category, depth int) {
			for _, c := range cats {
				items = append(items, pickItem{id: c.ID, name: strings.Repeat("  ", depth) + c.Name})
				walk(c.SubCategories, depth+1)
			}
		}
		walk(cats, 0)
		return items, nil

	case pickBrands:
		brands, _, err := gateway.Brands(ctx, categoryID)
		if err != nil {
			return nil, err
		}
		items := make([]pickItem, 0, len(brands))
		for _, b := range brands {
			items = append(items, pickItem{id: b.ID, name: b.Name})
		}
		return items, nil

	case pickModels:
		models, err := gateway.Models(ctx, categoryID, brandID)
		if err != nil {
			return nil, err
		}
		var items []pickItem
		var walk func([]domain.Model, int)
		walk = func(models []domain.Model, depth int) {
			for _, mo := range models {
				items = append(items, pickItem{id: mo.ID, name: strings.Repeat("  ", depth) + mo.Name})
				walk(mo.Models, depth+1)
			}
		}
		walk(models, 0)
		return items, nil

	case pickCantons:
		countries, err := gateway.Locations(ctx)
		if err != nil {
			return nil, err
		}
		var items []pickItem
		for _, co := range countries {
			for _, ca := range co.Cantons {
				items = append(items, pickItem{id: ca.ID, name: ca.Name, desc: co.Name})
			}
		}
		return items, nil

	case pickCities:
		cities, err := gateway.Cities(ctx, cantonID)
		if err != nil {
			return nil, err
		}
		items := make([]pickItem, 0, len(cities))
		for _, c := range cities {
			items = append(items, pickItem{id: c.ID, name: c.Name})
		}
		return items, nil
	}
	return nil, nil
}

func (p pickerModel) Update(msg tea.Msg) (pickerModel, tea.Cmd) {
	switch msg := msg.(type) {
	case pickerFetchedMsg:
		p.loading = false
		if msg.err != "" {
			p.err = msg.err
			return p, nil
		}
		p.list.SetItems(itemsToAny(msg.items)) //nolint:errcheck // no error path
		return p, nil
	}
	var cmd tea.Cmd
	p.list, cmd = p.list.Update(msg)
	return p, cmd
}

func itemsToAny(items []pickItem) []list.Item {
	out := make([]list.Item, len(items))
	for i, it := range items {
		out[i] = it
	}
	return out
}

// selectCurrent returns the message that applies the current selection to
// the form.
func (p pickerModel) selectCurrent(m searchModel) (searchModel, tea.Cmd) {
	it, ok := p.list.SelectedItem().(pickItem)
	if !ok {
		m.state = stateForm
		return m, nil
	}
	m.form.setPicked(p.kind, it.id, it.name)
	m.state = stateForm
	return m, nil
}

func (p *pickerModel) resize(width, height int) {
	p.list.SetSize(width, height)
}

func (p pickerModel) View() string {
	return p.list.View()
}
