package tui

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/bubbles/list"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/mustafaGlobal/pik-mcp/internal/core/domain"
	"github.com/mustafaGlobal/pik-mcp/internal/core/port"
)

// attrStep is the current screen of the interactive attribute editor.
type attrStep int

const (
	attrStepList attrStep = iota
	attrStepValues
	attrStepNumber
)

// attributeModel edits category attribute filters without asking the user to
// remember attr codes or enum spelling. It loads the category's descriptors,
// then offers a value list for enums/bools and a value-or-range input for
// numbers.
type attributeModel struct {
	ctx        context.Context
	gateway    port.OlxGateway
	categoryID int
	width      int
	height     int

	step    attrStep
	loading bool
	err     string

	list  list.Model
	input textinput.Model
	set   domain.AttributeSet

	filters map[string]domain.AttributeFilter
	current domain.AttributeDescriptor
	values  map[string]bool
	touched bool

	// Write-mode fields (used by listingEditorModel to emit ListingAttributeInput).
	writeMode          bool
	writeVals          map[string]any
	pendingDetailAttrs []domain.Attribute
	dirty              bool
}

// attributesFetchedMsg delivers a category's attribute descriptors.
type attributesFetchedMsg struct {
	categoryID int
	set        domain.AttributeSet
	err        string
}

// attributeItem is one row in the attribute list.
type attributeItem struct {
	code  string
	title string
	group string
}

func (i attributeItem) FilterValue() string { return i.title + " " + i.code + " " + i.group }
func (i attributeItem) Title() string       { return i.title }
func (i attributeItem) Description() string { return i.group }

// valueItem is one choice in an enum or boolean value list.
type valueItem struct {
	value    string
	label    string
	selected bool
	any      bool
}

func (i valueItem) FilterValue() string { return i.label }
func (i valueItem) Title() string {
	if i.any {
		return "○ any / clear"
	}
	mark := "○"
	if i.selected {
		mark = "●"
	}
	return mark + " " + i.label
}
func (i valueItem) Description() string { return "" }

func newAttributeModel(ctx context.Context, gateway port.OlxGateway,
	categoryID, width, height int, filters map[string]domain.AttributeFilter) attributeModel {

	width = max(width, 1)
	height = max(height, 1)
	l := list.New(nil, newPickerDelegate(), width, height)
	l.SetShowTitle(false)
	l.SetShowHelp(false)
	l.SetShowStatusBar(true)
	l.SetStatusBarItemName("attribute", "attributes")
	l.SetShowPagination(true)
	l.SetFilteringEnabled(true)
	l.DisableQuitKeybindings()
	l.Styles.PaginationStyle = styleDim
	l.Styles.HelpStyle = styleDim
	l.Styles.StatusBar = styleDim

	in := textinput.New()
	in.Prompt = ""
	in.Placeholder = "value or min-max"
	in.CharLimit = 40
	in.Width = max(width-2, 12)
	styleInput(&in)

	copied := make(map[string]domain.AttributeFilter, len(filters))
	for code, filter := range filters {
		copied[code] = filter
	}

	return attributeModel{
		ctx:        ctx,
		gateway:    gateway,
		categoryID: categoryID,
		width:      width,
		height:     height,
		list:       l,
		input:      in,
		filters:    copied,
		loading:    true,
	}
}

// newWriteAttributeModel constructs an attributeModel configured for listing
// creation/editing: single-select enums/booleans, scalar numbers and strings,
// required-field badges, and ListingAttributeInput output.
func newWriteAttributeModel(ctx context.Context, gateway port.OlxGateway,
	categoryID, width, height int, existing []domain.Attribute) attributeModel {

	a := newAttributeModel(ctx, gateway, categoryID, width, height, nil)
	a.writeMode = true
	a.writeVals = map[string]any{}
	a.input.CharLimit = 128
	if len(existing) > 0 {
		a.pendingDetailAttrs = append([]domain.Attribute(nil), existing...)
	}
	return a
}

func (a attributeModel) fetch() tea.Cmd {
	return func() tea.Msg {
		attrs, err := a.gateway.CategoryAttributes(a.ctx, a.categoryID)
		if err != nil {
			return attributesFetchedMsg{categoryID: a.categoryID, err: err.Error()}
		}
		return attributesFetchedMsg{
			categoryID: a.categoryID,
			set:        domain.AttributeSetFor(a.categoryID, attrs),
		}
	}
}

func (a attributeModel) Update(msg tea.Msg) (attributeModel, tea.Cmd, bool) {
	switch msg := msg.(type) {
	case attributesFetchedMsg:
		if msg.categoryID != a.categoryID {
			return a, nil, false
		}
		a.loading = false
		if msg.err != "" {
			a.err = msg.err
			return a, nil, false
		}
		a.set = msg.set
		a.err = ""
		if a.writeMode && len(a.pendingDetailAttrs) > 0 {
			a.applyDetailAttrs(a.pendingDetailAttrs)
			a.pendingDetailAttrs = nil
		}
		a.showList()
		return a, nil, false

	case tea.KeyMsg:
		return a.updateKey(msg)
	}

	var cmd tea.Cmd
	if a.step == attrStepNumber {
		a.input, cmd = a.input.Update(msg)
	} else {
		a.list, cmd = a.list.Update(msg)
	}
	return a, cmd, false
}

func (a attributeModel) updateKey(msg tea.KeyMsg) (attributeModel, tea.Cmd, bool) {
	if a.loading {
		if key.Matches(msg, keys.back) {
			return a, nil, true
		}
		return a, nil, false
	}

	if len(a.set.Descriptors) == 0 {
		switch {
		case key.Matches(msg, keys.back):
			return a, nil, true
		case key.Matches(msg, keys.retry):
			a.loading = true
			a.err = ""
			return a, a.fetch(), false
		}
		return a, nil, false
	}

	if a.step == attrStepNumber {
		switch {
		case key.Matches(msg, keys.back):
			a.showList()
			return a, nil, false
		case key.Matches(msg, keys.enter):
			a.applyNumber()
			return a, nil, false
		}
		var cmd tea.Cmd
		a.input, cmd = a.input.Update(msg)
		return a, cmd, false
	}

	// Let bubbles handle typing in a filter and its own esc-to-cancel.
	if a.list.SettingFilter() {
		var cmd tea.Cmd
		a.list, cmd = a.list.Update(msg)
		return a, cmd, false
	}

	if a.step == attrStepValues {
		switch {
		case key.Matches(msg, keys.back):
			a.showList()
			return a, nil, false
		case key.Matches(msg, keys.enter):
			a.applyValues()
			return a, nil, false
		case key.Matches(msg, keys.toggle):
			a.toggleValue()
			return a, nil, false
		}
		var cmd tea.Cmd
		a.list, cmd = a.list.Update(msg)
		return a, cmd, false
	}

	switch {
	case key.Matches(msg, keys.back):
		return a, nil, true
	case key.Matches(msg, keys.enter):
		if it, ok := a.list.SelectedItem().(attributeItem); ok {
			a.openAttribute(it.code)
		}
		return a, nil, false
	case key.Matches(msg, keys.clear):
		if it, ok := a.list.SelectedItem().(attributeItem); ok {
			if a.writeMode {
				delete(a.writeVals, it.code)
				a.dirty = true
			} else {
				delete(a.filters, it.code)
			}
			a.err = ""
			a.rebuildList(it.code)
		}
		return a, nil, false
	case key.Matches(msg, keys.clearAll):
		if a.writeMode {
			a.writeVals = map[string]any{}
			a.dirty = true
		} else {
			a.filters = map[string]domain.AttributeFilter{}
		}
		a.err = ""
		a.rebuildList("")
		return a, nil, false
	}

	var cmd tea.Cmd
	a.list, cmd = a.list.Update(msg)
	return a, cmd, false
}

func (a *attributeModel) showList() {
	code := a.current.Code
	a.step = attrStepList
	a.err = ""
	a.input.Blur()
	a.list.SetFilteringEnabled(true)
	a.list.SetStatusBarItemName("attribute", "attributes")
	a.list.ResetFilter()
	a.rebuildList(code)
}

func (a *attributeModel) rebuildList(selectCode string) {
	items := make([]list.Item, 0, len(a.set.Descriptors))
	for _, d := range a.set.Descriptors {
		title := d.Name
		if title == "" {
			title = d.Code
		}
		if a.writeMode {
			reqTag := ""
			if d.Required {
				reqTag = " [required]"
			}
			if val, ok := a.writeVals[d.Code]; ok {
				title = "✓ " + title + reqTag + "  " + formatWriteAttrValue(d, val)
			} else if d.Required {
				title = "* " + title + reqTag
			}
		} else if filter, ok := a.filters[d.Code]; ok {
			title = "✓ " + title + "  " + formatAttributeFilter(filter)
		}
		items = append(items, attributeItem{code: d.Code, title: title, group: d.GroupName})
	}
	a.list.SetItems(items) //nolint:errcheck // no error path
	if selectCode != "" {
		a.selectCode(selectCode)
	}
}

func (a *attributeModel) selectCode(code string) {
	for i, item := range a.list.Items() {
		if it, ok := item.(attributeItem); ok && it.code == code {
			a.list.Select(i)
			return
		}
	}
}

func (a *attributeModel) openAttribute(code string) {
	d, ok := a.set.Find(code)
	if !ok {
		a.err = fmt.Sprintf("unknown attribute %q", code)
		return
	}
	a.current = d
	a.err = ""

	switch {
	case d.Type == "number":
		a.step = attrStepNumber
		if a.writeMode {
			a.input.Placeholder = "enter number"
			if val, ok := a.writeVals[d.Code]; ok {
				a.input.SetValue(formatWriteAttrRaw(val))
			} else {
				a.input.SetValue("")
			}
		} else {
			a.input.Placeholder = "value or min-max"
			if filter, ok := a.filters[d.Code]; ok {
				a.input.SetValue(strings.Join(filter.Values, ","))
			} else {
				a.input.SetValue("")
			}
		}
		a.input.CursorEnd()
		a.input.Focus() //nolint:errcheck // blink cmd is cosmetic
	case d.Type == "bool" || d.InputType == "checkbox" || len(d.Values) > 0:
		a.step = attrStepValues
		a.values = map[string]bool{}
		a.touched = false
		if a.writeMode {
			if val, ok := a.writeVals[d.Code]; ok {
				a.values[formatWriteAttrRaw(val)] = true
			}
		} else if filter, ok := a.filters[d.Code]; ok {
			for _, v := range filter.Values {
				a.values[v] = true
			}
		}
		a.list.SetFilteringEnabled(true)
		a.list.SetStatusBarItemName("value", "values")
		a.list.ResetFilter()
		items := a.valueItems()
		a.list.SetItems(items) //nolint:errcheck // no error path
		a.list.Select(a.initialValueIndex(items))
	case a.writeMode:
		a.step = attrStepNumber
		a.input.Placeholder = "enter value"
		if val, ok := a.writeVals[d.Code]; ok {
			a.input.SetValue(formatWriteAttrRaw(val))
		} else {
			a.input.SetValue("")
		}
		a.input.CursorEnd()
		a.input.Focus() //nolint:errcheck // blink cmd is cosmetic
	default:
		a.err = fmt.Sprintf("%s has no interactive choices", d.Code)
	}
}

func (a *attributeModel) valueItems() []list.Item {
	items := []list.Item{valueItem{any: true, label: "Any / clear"}}
	if a.current.Type == "bool" {
		items = append(items,
			valueItem{value: "true", label: "Da", selected: a.values["true"]},
			valueItem{value: "false", label: "Ne", selected: a.values["false"]},
		)
		return items
	}
	for _, v := range a.current.Values {
		items = append(items, valueItem{value: v, label: v, selected: a.values[v]})
	}
	return items
}

func (a attributeModel) initialValueIndex(items []list.Item) int {
	for i, item := range items {
		if it, ok := item.(valueItem); ok && it.selected {
			return i
		}
	}
	// Start on the first real choice rather than the clear row; the user
	// opened this screen to pick a value.
	if len(items) > 1 {
		return 1
	}
	return 0
}

func (a *attributeModel) toggleValue() {
	it, ok := a.list.SelectedItem().(valueItem)
	if !ok {
		return
	}
	idx := a.list.Index()
	if it.any {
		a.values = map[string]bool{}
	} else if a.current.Type == "bool" || a.current.InputType == "checkbox" || a.writeMode {
		a.values = map[string]bool{it.value: true}
	} else if a.values[it.value] {
		delete(a.values, it.value)
	} else {
		a.values[it.value] = true
	}
	a.touched = true
	items := a.valueItems()
	a.list.SetItems(items) //nolint:errcheck // no error path
	if idx >= len(items) {
		idx = max(len(items)-1, 0)
	}
	a.list.Select(idx)
}

func (a *attributeModel) applyValues() {
	it, ok := a.list.SelectedItem().(valueItem)
	if !ok {
		return
	}
	if a.writeMode {
		if it.any {
			delete(a.writeVals, a.current.Code)
			a.dirty = true
			a.showList()
			return
		}
		chosen := ""
		if a.current.Type == "bool" || a.current.InputType == "checkbox" {
			chosen = it.value
		} else {
			for _, v := range a.current.Values {
				if a.values[v] {
					chosen = v
					break
				}
			}
			if chosen == "" && !a.touched {
				chosen = it.value
			}
		}
		if chosen == "" {
			delete(a.writeVals, a.current.Code)
			a.dirty = true
			a.showList()
			return
		}
		resolved, err := domain.ResolveWriteAttributes(a.set, []string{a.current.Code + ":" + chosen})
		if err != nil {
			a.err = err.Error()
			return
		}
		if len(resolved) > 0 {
			a.writeVals[a.current.Code] = resolved[0].Value
			a.dirty = true
		}
		a.showList()
		return
	}
	if it.any {
		delete(a.filters, a.current.Code)
		a.showList()
		return
	}

	var values []string
	if a.current.Type == "bool" {
		values = []string{it.value}
	} else {
		for _, v := range a.current.Values {
			if a.values[v] {
				values = append(values, v)
			}
		}
		// Enter on an unselected value is a convenient single-select path;
		// space remains the explicit multi-select toggle. Once the user has
		// toggled something, an empty selection means "clear" instead.
		if len(values) == 0 && !a.touched {
			values = []string{it.value}
		}
	}
	if len(values) == 0 {
		delete(a.filters, a.current.Code)
		a.showList()
		return
	}
	filter, err := domain.ResolveAttributeSpec(a.set, a.current.Code+":"+strings.Join(values, ","))
	if err != nil {
		a.err = err.Error()
		return
	}
	a.filters[filter.Descriptor.Code] = filter
	a.current = filter.Descriptor
	a.showList()
}

func (a *attributeModel) applyNumber() {
	raw := strings.TrimSpace(a.input.Value())
	if a.writeMode {
		if raw == "" {
			delete(a.writeVals, a.current.Code)
			a.dirty = true
			a.showList()
			return
		}
		resolved, err := domain.ResolveWriteAttributes(a.set, []string{a.current.Code + ":" + raw})
		if err != nil {
			a.err = err.Error()
			return
		}
		if len(resolved) > 0 {
			a.writeVals[a.current.Code] = resolved[0].Value
			a.dirty = true
		}
		a.showList()
		return
	}
	if raw == "" {
		delete(a.filters, a.current.Code)
		a.showList()
		return
	}
	filter, err := domain.ResolveAttributeSpec(a.set, a.current.Code+":"+raw)
	if err != nil {
		a.err = err.Error()
		return
	}
	a.filters[filter.Descriptor.Code] = filter
	a.current = filter.Descriptor
	a.showList()
}

func (a *attributeModel) resize(width, height int) {
	a.width, a.height = max(width, 1), max(height, 1)
	a.list.SetSize(a.width, a.height)
	a.input.Width = max(a.width-2, 12)
}

func (a attributeModel) title() string {
	switch a.step {
	case attrStepValues:
		return "Attributes · " + a.attributeName()
	case attrStepNumber:
		return "Attributes · " + a.attributeName() + " value"
	default:
		return "Attributes"
	}
}

func (a attributeModel) attributeName() string {
	if a.current.Name != "" {
		return a.current.Name
	}
	if a.current.Code != "" {
		return a.current.Code
	}
	return "?"
}

func (a attributeModel) hints() string {
	if a.loading {
		return "loading attributes… · esc back · ? help"
	}
	if len(a.set.Descriptors) == 0 {
		if a.err != "" {
			return "r retry · esc back · ? help"
		}
		return "esc back · ? help"
	}
	switch a.step {
	case attrStepValues:
		if a.current.Type == "bool" {
			return "space select · enter apply · esc back · ? help"
		}
		return "space toggle · enter apply · / filter · esc back · ? help"
	case attrStepNumber:
		return "type value or min-max · enter apply · esc back · ? help"
	default:
		return "/ filter · enter edit · d clear · c clear all · esc back · ? help"
	}
}

func (a attributeModel) status() string {
	if a.loading {
		return "loading attributes…"
	}
	if a.err != "" {
		return truncateWidth(a.err, 80)
	}
	if len(a.set.Descriptors) == 0 {
		return "no attributes"
	}
	if a.writeMode {
		miss := len(a.missingRequired())
		if miss > 0 {
			return fmt.Sprintf("%d set · %d required missing", len(a.writeVals), miss)
		}
		return fmt.Sprintf("%d set", len(a.writeVals))
	}
	return fmt.Sprintf("%d selected", len(a.filters))
}

func (a attributeModel) View() string {
	if a.loading {
		return lipgloss.Place(a.width, a.height, lipgloss.Center, lipgloss.Center,
			styleDim.Render("loading attributes…"))
	}
	if len(a.set.Descriptors) == 0 {
		msg := "no filterable attributes for this category"
		if a.err != "" {
			msg = "could not load attributes: " + a.err
		}
		return styleError.Render(truncateWidth(msg, a.width))
	}

	switch a.step {
	case attrStepNumber:
		hint := "Enter a value or a min-max range."
		if a.writeMode {
			if a.current.Type == "number" {
				hint = "Enter a numeric value."
				if a.current.Min != nil && a.current.Max != nil {
					hint = fmt.Sprintf("Enter a number between %g and %g.", *a.current.Min, *a.current.Max)
				}
			} else {
				hint = "Enter a text value for this attribute."
			}
		} else if a.current.Min != nil && a.current.Max != nil {
			hint = fmt.Sprintf("Range %g-%g. Enter a value or min-max.", *a.current.Min, *a.current.Max)
		}
		if a.current.Unit != "" {
			hint += " Unit: " + a.current.Unit
		}
		lines := []string{
			styleTitle.Render(a.attributeName()),
			"",
			styleDim.Render(truncateWidth(hint, a.width)),
			"",
			a.input.View(),
		}
		if a.err != "" {
			lines = append(lines, "", styleError.Render(truncateWidth(a.err, a.width)))
		}
		lines = append(lines, "", styleDim.Render("enter apply · esc cancel"))
		return lipgloss.JoinVertical(lipgloss.Left, lines...)
	default:
		return a.list.View()
	}
}

// formatAttributeFilter renders a filter's values for the form summary and
// selected-attribute list rows.
func formatAttributeFilter(filter domain.AttributeFilter) string {
	if filter.IsBool {
		if len(filter.Values) == 1 && filter.Values[0] == "true" {
			return "da"
		}
		return "ne"
	}
	value := strings.Join(filter.Values, ", ")
	if filter.Descriptor.Unit != "" {
		value += " " + filter.Descriptor.Unit
	}
	return value
}

func (a attributeModel) inSubStep() bool {
	return a.step != attrStepList || a.list.SettingFilter()
}

// writeAttributes converts write-mode selections into deterministic
// ListingAttributeInput pairs suitable for POST/PUT /listings.
func (a attributeModel) writeAttributes() []domain.ListingAttributeInput {
	if !a.writeMode || len(a.writeVals) == 0 {
		return nil
	}
	out := make([]domain.ListingAttributeInput, 0, len(a.writeVals))
	for _, d := range a.set.Descriptors {
		val, ok := a.writeVals[d.Code]
		if !ok || d.ID <= 0 {
			continue
		}
		out = append(out, domain.ListingAttributeInput{ID: d.ID, Value: val})
	}
	return out
}

// missingRequired returns all required category attributes that do not yet
// have a write-mode value.
func (a attributeModel) missingRequired() []domain.AttributeDescriptor {
	if !a.writeMode {
		return nil
	}
	var missing []domain.AttributeDescriptor
	for _, d := range a.set.Descriptors {
		if !d.Required {
			continue
		}
		val, ok := a.writeVals[d.Code]
		if !ok || val == nil {
			missing = append(missing, d)
			continue
		}
		if s, isStr := val.(string); isStr && strings.TrimSpace(s) == "" {
			missing = append(missing, d)
		}
	}
	return missing
}

func (a *attributeModel) applyDetailAttrs(attrs []domain.Attribute) {
	if a.writeVals == nil {
		a.writeVals = map[string]any{}
	}
	for _, attr := range attrs {
		var d domain.AttributeDescriptor
		var ok bool
		if attr.Code != "" {
			d, ok = a.set.Find(attr.Code)
		}
		if !ok && attr.ID > 0 {
			d, ok = a.set.Find(strconv.Itoa(attr.ID))
		}
		if !ok && attr.Name != "" {
			d, ok = a.set.Find(attr.Name)
		}
		if !ok || attr.Value == nil {
			continue
		}
		if d.Type == "bool" || d.InputType == "checkbox" {
			raw := strings.ToLower(strings.TrimSpace(fmt.Sprint(attr.Value)))
			switch raw {
			case "true", "1", "yes", "da":
				a.writeVals[d.Code] = true
			case "false", "0", "no", "ne":
				if d.Required {
					a.writeVals[d.Code] = false
				}
			}
			continue
		}
		raw := strings.TrimSpace(fmt.Sprint(attr.Value))
		if raw == "" {
			continue
		}
		if resolved, err := domain.ResolveWriteAttributes(a.set, []string{d.Code + ":" + raw}); err == nil && len(resolved) > 0 {
			a.writeVals[d.Code] = resolved[0].Value
		} else {
			a.writeVals[d.Code] = raw
		}
	}
}

func formatWriteAttrValue(d domain.AttributeDescriptor, val any) string {
	if b, ok := val.(bool); ok {
		if b {
			return "da"
		}
		return "ne"
	}
	s := formatWriteAttrRaw(val)
	if d.Unit != "" && s != "" {
		return s + " " + d.Unit
	}
	return s
}

func formatWriteAttrRaw(val any) string {
	if val == nil {
		return ""
	}
	switch v := val.(type) {
	case bool:
		if v {
			return "true"
		}
		return "false"
	case float64:
		return trimNumber(v)
	default:
		return fmt.Sprint(v)
	}
}
