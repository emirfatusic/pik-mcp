package tui

import (
	"context"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/mustafaGlobal/pik-mcp/internal/core/domain"
)

// attributeGateway serves canned category filters for the interactive
// attribute editor.
type attributeGateway struct {
	stubGateway
	attrs []domain.CategoryAttribute
	err   error
}

func (g attributeGateway) CategoryAttributes(context.Context, int) ([]domain.CategoryAttribute, error) {
	return g.attrs, g.err
}

func testCategoryAttributes() []domain.CategoryAttribute {
	return []domain.CategoryAttribute{
		{ID: 7, Type: "enum", Name: "gorivo", DisplayName: "Gorivo", InputType: "select", Options: []string{"Dizel", "Benzin"}, GroupName: "Osnovno"},
		{ID: 2, Type: "number", Name: "godiste", DisplayName: "Godište", InputType: "select-range", Options: []string{"2010", "2020"}, GroupName: "Osnovno"},
		{ID: 44, Type: "checkbox", Name: "abs", DisplayName: "ABS", InputType: "checkbox", GroupName: "Oprema"},
	}
}

func newAttributeTestModel(gw *attributeGateway) searchModel {
	m := newSearchModel(context.Background(), gw)
	m.width, m.height = 100, 30
	m.form.categoryID, m.form.categoryName = 18, "Vozila"
	for m.form.focus != fieldAttributes {
		m.form.focusNext()
	}
	return m
}

func openAttributes(t *testing.T, m searchModel) searchModel {
	t.Helper()
	m, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if m.state != stateAttributes {
		t.Fatalf("enter on Attributes should open the editor, state=%v err=%q", m.state, m.err)
	}
	if cmd == nil {
		t.Fatal("opening attributes should fetch descriptors")
	}
	msg, ok := cmd().(attributesFetchedMsg)
	if !ok {
		t.Fatalf("expected attributesFetchedMsg, got %T", cmd())
	}
	if msg.err != "" {
		t.Fatalf("fetch error: %s", msg.err)
	}
	m, _ = m.Update(msg)
	if len(m.attrs.set.Descriptors) == 0 {
		t.Fatal("descriptors were not loaded")
	}
	return m
}

func selectAttribute(t *testing.T, m searchModel, code string) searchModel {
	t.Helper()
	for i, item := range m.attrs.list.Items() {
		if it, ok := item.(attributeItem); ok && it.code == code {
			m.attrs.list.Select(i)
			m, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
			return m
		}
	}
	t.Fatalf("attribute %q not found", code)
	return m
}

func selectValue(t *testing.T, m searchModel, value string) searchModel {
	t.Helper()
	for i, item := range m.attrs.list.Items() {
		if it, ok := item.(valueItem); ok && it.value == value {
			m.attrs.list.Select(i)
			return m
		}
	}
	t.Fatalf("value %q not found", value)
	return m
}

// TestInteractiveAttributesEnumAndBool exercises the full editor: pick a
// category attribute, toggle an enum value, add a boolean, return to the form
// and verify the validated server filters and summary.
func TestInteractiveAttributesEnumAndBool(t *testing.T) {
	gw := &attributeGateway{attrs: testCategoryAttributes()}
	m := newAttributeTestModel(gw)
	m = openAttributes(t, m)

	m = selectAttribute(t, m, "gorivo")
	if m.attrs.step != attrStepValues {
		t.Fatalf("enum attribute should open values, step=%v", m.attrs.step)
	}
	m = selectValue(t, m, "Benzin")
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeySpace})
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if m.attrs.step != attrStepList {
		t.Fatalf("applying a value should return to the attribute list, step=%v", m.attrs.step)
	}
	if got := m.attrs.filters["gorivo"].Values; len(got) != 1 || got[0] != "Benzin" {
		t.Fatalf("gorivo filter = %v", got)
	}

	m = selectAttribute(t, m, "abs")
	if m.attrs.step != attrStepValues {
		t.Fatalf("bool attribute should open values, step=%v", m.attrs.step)
	}
	m = selectValue(t, m, "true")
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if filter := m.attrs.filters["abs"]; !filter.IsBool || len(filter.Values) != 1 || filter.Values[0] != "true" {
		t.Fatalf("abs filter = %+v", filter)
	}

	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if m.state != stateForm {
		t.Fatalf("esc from the attribute list should return to the form, state=%v", m.state)
	}
	if _, ok := m.form.attrs["gorivo"]; !ok {
		t.Fatal("gorivo was not copied back to the form")
	}
	if !strings.Contains(m.form.attributesSummary(), "Gorivo=Benzin") {
		t.Fatalf("summary = %q", m.form.attributesSummary())
	}
	q, errMsg := m.form.query()
	if errMsg != "" {
		t.Fatalf("query error: %s", errMsg)
	}
	if len(q.ServerAttributes) != 2 {
		t.Fatalf("server attributes = %+v", q.ServerAttributes)
	}
	if q.Attributes != "" {
		t.Fatalf("legacy raw attributes should be empty, got %q", q.Attributes)
	}
	if enc := q.EncodeServerAttributes(); !strings.Contains(enc, "7(Benzin)") || !strings.Contains(enc, "44(true)") {
		t.Fatalf("encoded attributes = %q", enc)
	}
}

// TestInteractiveAttributesEnumEnterAndMultiSelect covers the single-select
// enter shortcut and space-based multi-select.
func TestInteractiveAttributesEnumEnterAndMultiSelect(t *testing.T) {
	gw := &attributeGateway{attrs: testCategoryAttributes()}
	m := newAttributeTestModel(gw)
	m = openAttributes(t, m)

	m = selectAttribute(t, m, "gorivo")
	m = selectValue(t, m, "Dizel")
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if got := m.attrs.filters["gorivo"].Values; len(got) != 1 || got[0] != "Dizel" {
		t.Fatalf("enter on unselected option should apply it, got %v", got)
	}

	m = selectAttribute(t, m, "gorivo")
	m = selectValue(t, m, "Benzin")
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeySpace})
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	got := m.attrs.filters["gorivo"].Values
	if len(got) != 2 || got[0] != "Dizel" || got[1] != "Benzin" {
		t.Fatalf("space should toggle multiple enum values, got %v", got)
	}
}

// TestInteractiveAttributesDeselectClears ensures an explicit deselection is
// not undone by the enter-on-highlighted-option shortcut.
func TestInteractiveAttributesDeselectClears(t *testing.T) {
	gw := &attributeGateway{attrs: testCategoryAttributes()}
	m := newAttributeTestModel(gw)
	m = openAttributes(t, m)

	m = selectAttribute(t, m, "gorivo")
	m = selectValue(t, m, "Dizel")
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if _, ok := m.attrs.filters["gorivo"]; !ok {
		t.Fatal("setup should apply Dizel")
	}

	m = selectAttribute(t, m, "gorivo")
	m = selectValue(t, m, "Dizel")
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeySpace})
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if _, ok := m.attrs.filters["gorivo"]; ok {
		t.Fatal("deselecting the last value and pressing enter should clear the filter")
	}
}

// TestInteractiveAttributesNumberRange guards the numeric text step and range
// validation.
func TestInteractiveAttributesNumberRange(t *testing.T) {
	gw := &attributeGateway{attrs: testCategoryAttributes()}
	m := newAttributeTestModel(gw)
	m = openAttributes(t, m)

	m = selectAttribute(t, m, "godiste")
	if m.attrs.step != attrStepNumber {
		t.Fatalf("number attribute should open the input, step=%v", m.attrs.step)
	}
	m.attrs.input.SetValue("2010-2020")
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if m.attrs.step != attrStepList {
		t.Fatalf("applying a number should return to the list, step=%v", m.attrs.step)
	}
	filter := m.attrs.filters["godiste"]
	if !filter.IsRange || len(filter.Values) != 1 || filter.Values[0] != "2010-2020" {
		t.Fatalf("godiste filter = %+v", filter)
	}
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if !strings.Contains(m.form.attributesSummary(), "Godište=2010-2020") {
		t.Fatalf("summary = %q", m.form.attributesSummary())
	}
}

// TestInteractiveAttributesClear guards d (clear one) and c (clear all).
func TestInteractiveAttributesClear(t *testing.T) {
	gw := &attributeGateway{attrs: testCategoryAttributes()}
	m := newAttributeTestModel(gw)
	m = openAttributes(t, m)

	m = selectAttribute(t, m, "gorivo")
	m = selectValue(t, m, "Dizel")
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeySpace})
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter})

	// Cursor remains on gorivo after applying, so d clears it.
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("d")})
	if _, ok := m.attrs.filters["gorivo"]; ok {
		t.Fatal("d should clear the selected attribute")
	}

	m = selectAttribute(t, m, "abs")
	m = selectValue(t, m, "true")
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("c")})
	if len(m.attrs.filters) != 0 {
		t.Fatalf("c should clear all attributes, got %+v", m.attrs.filters)
	}
}

// TestInteractiveAttributesNeedsCategory guards the prerequisite.
func TestInteractiveAttributesNeedsCategory(t *testing.T) {
	m := newSearchModel(context.Background(), stubGateway{})
	for m.form.focus != fieldAttributes {
		m.form.focusNext()
	}
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if m.state != stateForm {
		t.Fatalf("attributes without a category should stay on the form, state=%v", m.state)
	}
	if !strings.Contains(m.err, "category") {
		t.Fatalf("error = %q", m.err)
	}
}

// TestCategoryChangeClearsAttributes guards against carrying filters from one
// category's descriptor set into another.
func TestCategoryChangeClearsAttributes(t *testing.T) {
	f := newFormModel()
	f.attrs = map[string]domain.AttributeFilter{
		"gorivo": {Descriptor: domain.AttributeDescriptor{ID: 7, Code: "gorivo", Name: "Gorivo"}, Values: []string{"Benzin"}},
	}
	f.setPicked(pickCategories, 19, "Nekretnine")
	if len(f.attrs) != 0 {
		t.Fatalf("category change should clear attributes, got %+v", f.attrs)
	}
}
