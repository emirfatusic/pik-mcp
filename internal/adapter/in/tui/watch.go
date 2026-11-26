package tui

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"unicode"

	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/mustafaGlobal/pik-mcp/internal/core/domain"
	"github.com/mustafaGlobal/pik-mcp/internal/core/port"
	"github.com/mustafaGlobal/pik-mcp/internal/core/service"
)

type watchesLoadedMsg struct {
	entries []*domain.WatchEntry
	err     string
}

type watchSavedMsg struct {
	name string
	err  string
}

type watchRunOneMsg struct {
	res domain.WatchRunResult
	err string
}

type watchRunAllMsg struct {
	res domain.WatchRunAllResult
	err string
}

type watchSeenMsg struct {
	name string
	err  string
}

type watchRemovedMsg struct {
	name string
	err  string
}

// buildWatchQuery converts the current search form state into a structured
// domain.WatchQuery and human-readable display string.
func (f formModel) watchQuery() (domain.WatchQuery, string) {
	q, errMsg := f.query()
	if errMsg != "" {
		return domain.WatchQuery{}, errMsg
	}
	wq := domain.WatchQuery{
		Keyword:     q.Keyword,
		PriceFrom:   q.PriceFrom,
		PriceTo:     q.PriceTo,
		State:       q.State,
		ListingType: q.ListingType,
		SortBy:      q.SortBy,
		SortOrder:   q.SortOrder,
	}
	if q.CategoryID != nil {
		wq.CategoryIDs = []int{*q.CategoryID}
	}
	if q.BrandID != nil {
		wq.BrandIDs = []int{*q.BrandID}
	}
	if q.ModelID != nil {
		wq.ModelIDs = []int{*q.ModelID}
	}
	if q.CantonID != nil {
		wq.CantonIDs = []int{*q.CantonID}
	}
	if q.CityID != nil {
		wq.CityIDs = []int{*q.CityID}
	}
	for _, af := range f.attributeFilters() {
		if len(af.Values) > 0 {
			wq.AttrSpecs = append(wq.AttrSpecs, af.Descriptor.Code+":"+strings.Join(af.Values, ","))
		}
	}
	return wq, ""
}

func (f formModel) suggestedWatchName() string {
	var parts []string
	if kw := strings.TrimSpace(f.keyword.Value()); kw != "" {
		parts = append(parts, kw)
	} else if f.categoryName != "" {
		parts = append(parts, f.categoryName)
	}
	if f.brandName != "" {
		parts = append(parts, f.brandName)
	}
	if f.cityName != "" {
		parts = append(parts, f.cityName)
	} else if f.cantonName != "" {
		parts = append(parts, f.cantonName)
	}
	raw := strings.ToLower(strings.Join(parts, "-"))
	var b strings.Builder
	prevDash := false
	for _, r := range raw {
		switch {
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			b.WriteRune(r)
			prevDash = false
		case !prevDash && b.Len() > 0:
			b.WriteByte('-')
			prevDash = true
		}
	}
	slug := strings.Trim(b.String(), "-")
	if slug == "" {
		return "my-watch"
	}
	if len(slug) > 32 {
		slug = strings.TrimRight(slug[:32], "-")
	}
	return slug
}

// ---- Save Watch modal ----

type watchSaveModel struct {
	nameInput   textinput.Model
	minDiscIn   textinput.Model
	focus       int // 0=name, 1=minDiscount, 2=overwrite
	overwrite   bool
	query       domain.WatchQuery
	summary     string
	saving      bool
	err         string
	returnState searchState
}

func newWatchSaveModel(f formModel, wq domain.WatchQuery, returnState searchState) watchSaveModel {
	name := textinput.New()
	name.Placeholder = "e.g. golf-sarajevo"
	name.CharLimit = 64
	name.SetValue(f.suggestedWatchName())
	name.Focus() //nolint:errcheck
	styleInput(&name)

	disc := textinput.New()
	disc.Placeholder = "0 (off) or e.g. 15"
	disc.CharLimit = 5
	disc.Width = 12
	styleInput(&disc)

	return watchSaveModel{
		nameInput:   name,
		minDiscIn:   disc,
		query:       wq,
		summary:     wq.DisplayString(),
		returnState: returnState,
	}
}

func (w *watchSaveModel) setFocus(idx int) {
	w.focus = (idx + 3) % 3
	w.nameInput.Blur()
	w.minDiscIn.Blur()
	switch w.focus {
	case 0:
		w.nameInput.Focus() //nolint:errcheck
	case 1:
		w.minDiscIn.Focus() //nolint:errcheck
	}
}

func (w watchSaveModel) textFocused() bool {
	return w.focus == 0 || w.focus == 1
}

func (w watchSaveModel) saveCmd() tea.Cmd {
	name := strings.TrimSpace(w.nameInput.Value())
	if name == "" {
		return func() tea.Msg { return watchSavedMsg{err: "watch name is required"} }
	}
	var minDisc float64
	if raw := strings.TrimSpace(w.minDiscIn.Value()); raw != "" {
		v, err := strconv.ParseFloat(raw, 64)
		if err != nil || v < 0 || v >= 100 {
			return func() tea.Msg { return watchSavedMsg{err: "min discount must be a number between 0 and 99"} }
		}
		minDisc = v
	}
	wq := w.query
	overwrite := w.overwrite
	return func() tea.Msg {
		store, err := service.DefaultWatchStore()
		if err != nil {
			return watchSavedMsg{err: err.Error()}
		}
		entry, err := store.Add(service.WatchAddOptions{
			Name:        name,
			Search:      wq.DisplayString(),
			Query:       &wq,
			MinDiscount: minDisc,
			Force:       overwrite,
		})
		if err != nil {
			return watchSavedMsg{err: err.Error()}
		}
		return watchSavedMsg{name: entry.Name}
	}
}

func (w watchSaveModel) Update(msg tea.Msg) (watchSaveModel, tea.Cmd, bool) {
	if msg, ok := msg.(tea.KeyMsg); ok {
		switch {
		case key.Matches(msg, keys.back):
			return w, nil, true
		case key.Matches(msg, keys.up):
			w.setFocus(w.focus - 1)
			return w, textinput.Blink, false
		case key.Matches(msg, keys.down):
			w.setFocus(w.focus + 1)
			return w, textinput.Blink, false
		case w.focus == 2 && (key.Matches(msg, keys.toggle) || key.Matches(msg, keys.left) || key.Matches(msg, keys.right)):
			w.overwrite = !w.overwrite
			return w, nil, false
		case key.Matches(msg, keys.enter):
			if w.saving {
				return w, nil, false
			}
			w.saving = true
			w.err = ""
			return w, w.saveCmd(), false
		}
	}
	var cmd tea.Cmd
	switch w.focus {
	case 0:
		w.nameInput, cmd = w.nameInput.Update(msg)
	case 1:
		w.minDiscIn, cmd = w.minDiscIn.Update(msg)
	}
	return w, cmd, false
}

func (w watchSaveModel) View(width int) string {
	w.nameInput.Width = max(width-22, 16)
	label := func(idx int, s string) string {
		if w.focus == idx {
			return styleAccent.Render(fmt.Sprintf("%-14s", s))
		}
		return styleLabel.Render(fmt.Sprintf("%-14s", s))
	}
	chk := "[ ]"
	if w.overwrite {
		chk = "[x]"
	}
	overwriteVal := chk + " Overwrite existing watch with same name"
	if w.focus == 2 {
		overwriteVal = styleAccent.Render(overwriteVal)
	} else {
		overwriteVal = styleValue.Render(overwriteVal)
	}

	lines := []string{
		styleTitle.Render("Save Current Search as Watch"),
		styleDim.Render("Query: " + truncateWidth(w.summary, max(width-10, 20))),
		"",
		lipgloss.JoinHorizontal(lipgloss.Left, label(0, "Watch Name"), " ", w.nameInput.View()),
		lipgloss.JoinHorizontal(lipgloss.Left, label(1, "Deal >= %"), " ", w.minDiscIn.View(), styleDim.Render(" (optional)")),
		lipgloss.JoinHorizontal(lipgloss.Left, label(2, "Overwrite"), " ", overwriteVal),
		"",
		styleHint.Render("enter save · ↑/↓ move · space toggle overwrite · esc cancel"),
	}
	if w.err != "" {
		lines = append(lines, "", styleError.Render(w.err))
	}
	return lipgloss.JoinVertical(lipgloss.Left, lines...)
}

// ---- Watch Overlay ----

type watchOverlayMode int

const (
	watchModeList watchOverlayMode = iota
	watchModeEvents
)

type watchOverlayModel struct {
	ctx     context.Context
	gateway port.PikGateway
	width   int
	height  int

	mode          watchOverlayMode
	entries       []*domain.WatchEntry
	latestEvents  map[string][]domain.WatchEvent
	cursor        int
	eventCursor   int
	loading       bool
	running       bool
	confirmDelete string
	err           string
	info          string
	returnState   searchState
}

func newWatchOverlayModel(ctx context.Context, gateway port.PikGateway, width, height int, returnState searchState) watchOverlayModel {
	return watchOverlayModel{
		ctx:          ctx,
		gateway:      gateway,
		width:        width,
		height:       height,
		latestEvents: map[string][]domain.WatchEvent{},
		loading:      true,
		returnState:  returnState,
	}
}

func loadWatchesCmd() tea.Cmd {
	return func() tea.Msg {
		store, err := service.DefaultWatchStore()
		if err != nil {
			return watchesLoadedMsg{err: err.Error()}
		}
		entries, err := store.LoadEntries()
		if err != nil {
			return watchesLoadedMsg{err: err.Error()}
		}
		return watchesLoadedMsg{entries: entries}
	}
}

func (m watchOverlayModel) totalUnseen() int {
	total := 0
	for _, e := range m.entries {
		total += len(e.UnseenEvents)
	}
	return total
}

func (m watchOverlayModel) selectedWatch() (*domain.WatchEntry, bool) {
	if m.cursor < 0 || m.cursor >= len(m.entries) {
		return nil, false
	}
	return m.entries[m.cursor], true
}

// eventsForWatch returns unseen events plus any non-alertable events from the
// latest run (or latest events when unseen is empty).
func (m watchOverlayModel) eventsForWatch(e *domain.WatchEntry) []domain.WatchEvent {
	if e == nil {
		return nil
	}
	if len(e.UnseenEvents) > 0 {
		return e.UnseenEvents
	}
	if latest := m.latestEvents[e.Name]; len(latest) > 0 {
		return latest
	}
	return nil
}

func (m watchOverlayModel) runWatchCmd(name string) tea.Cmd {
	return func() tea.Msg {
		store, err := service.DefaultWatchStore()
		if err != nil {
			return watchRunOneMsg{err: err.Error()}
		}
		res, err := service.RunWatch(m.ctx, m.gateway, store, name, service.WatchRunOptions{})
		if err != nil {
			return watchRunOneMsg{err: err.Error()}
		}
		return watchRunOneMsg{res: res}
	}
}

func (m watchOverlayModel) runAllCmd() tea.Cmd {
	return func() tea.Msg {
		store, err := service.DefaultWatchStore()
		if err != nil {
			return watchRunAllMsg{err: err.Error()}
		}
		res, err := service.RunAllWatches(m.ctx, m.gateway, store, service.WatchRunOptions{})
		if err != nil {
			return watchRunAllMsg{err: err.Error()}
		}
		return watchRunAllMsg{res: res}
	}
}

func (m watchOverlayModel) markSeenCmd(name string) tea.Cmd {
	return func() tea.Msg {
		store, err := service.DefaultWatchStore()
		if err != nil {
			return watchSeenMsg{err: err.Error()}
		}
		if err := store.MarkSeen(name); err != nil {
			return watchSeenMsg{err: err.Error()}
		}
		return watchSeenMsg{name: name}
	}
}

func (m watchOverlayModel) removeWatchCmd(name string) tea.Cmd {
	return func() tea.Msg {
		store, err := service.DefaultWatchStore()
		if err != nil {
			return watchRemovedMsg{err: err.Error()}
		}
		if err := store.Remove(name); err != nil {
			return watchRemovedMsg{err: err.Error()}
		}
		return watchRemovedMsg{name: name}
	}
}

func (m *watchOverlayModel) clampCursors() {
	if len(m.entries) == 0 {
		m.cursor = 0
		m.eventCursor = 0
		m.mode = watchModeList
		return
	}
	if m.cursor >= len(m.entries) {
		m.cursor = len(m.entries) - 1
	}
	if m.cursor < 0 {
		m.cursor = 0
	}
	if e, ok := m.selectedWatch(); ok {
		evs := m.eventsForWatch(e)
		if m.eventCursor >= len(evs) {
			m.eventCursor = max(len(evs)-1, 0)
		}
	}
}

// Update handles watch overlay keys and returns (updatedModel, cmd, closeOverlay, openDetailAd).
func (m watchOverlayModel) Update(msg tea.Msg) (watchOverlayModel, tea.Cmd, bool, *domain.Ad) {
	switch msg := msg.(type) {
	case watchesLoadedMsg:
		m.loading = false
		if msg.err != "" {
			m.err = msg.err
			return m, nil, false, nil
		}
		m.entries = msg.entries
		m.clampCursors()
		return m, nil, false, nil

	case watchRunOneMsg:
		m.running = false
		if msg.err != "" {
			m.err = msg.err
			return m, nil, false, nil
		}
		m.err = ""
		m.latestEvents[msg.res.Watch] = msg.res.Events
		m.info = fmt.Sprintf("%s: %d new, %d price changed, %d removed",
			msg.res.Watch, msg.res.NewCount, msg.res.PriceChanged, msg.res.RemovedCount)
		return m, loadWatchesCmd(), false, nil

	case watchRunAllMsg:
		m.running = false
		if msg.err != "" {
			m.err = msg.err
			return m, nil, false, nil
		}
		m.err = ""
		for _, w := range msg.res.Watches {
			m.latestEvents[w.Watch] = w.Events
		}
		m.info = fmt.Sprintf("checked %d watch(es): %d total event(s)", len(msg.res.Watches), len(msg.res.Events))
		if len(msg.res.Errors) > 0 {
			m.err = fmt.Sprintf("%s: %s", msg.res.Errors[0].Watch, msg.res.Errors[0].Error)
		}
		return m, loadWatchesCmd(), false, nil

	case watchSeenMsg:
		if msg.err != "" {
			m.err = msg.err
			return m, nil, false, nil
		}
		m.err = ""
		delete(m.latestEvents, msg.name)
		m.info = fmt.Sprintf("marked %s unseen events as seen", msg.name)
		return m, loadWatchesCmd(), false, nil

	case watchRemovedMsg:
		m.confirmDelete = ""
		if msg.err != "" {
			m.err = msg.err
			return m, nil, false, nil
		}
		m.err = ""
		delete(m.latestEvents, msg.name)
		m.info = fmt.Sprintf("removed watch %s", msg.name)
		return m, loadWatchesCmd(), false, nil

	case tea.KeyMsg:
		if m.mode == watchModeEvents {
			return m.updateEventsMode(msg)
		}
		return m.updateListMode(msg)
	}
	return m, nil, false, nil
}

func (m watchOverlayModel) updateListMode(msg tea.KeyMsg) (watchOverlayModel, tea.Cmd, bool, *domain.Ad) {
	if m.confirmDelete != "" {
		switch {
		case key.Matches(msg, keys.clear) || msg.String() == "y":
			name := m.confirmDelete
			m.confirmDelete = ""
			return m, m.removeWatchCmd(name), false, nil
		case key.Matches(msg, keys.back) || msg.String() == "n":
			m.confirmDelete = ""
			return m, nil, false, nil
		}
		return m, nil, false, nil
	}

	switch {
	case key.Matches(msg, keys.back):
		return m, nil, true, nil
	case key.Matches(msg, keys.up):
		if m.cursor > 0 {
			m.cursor--
			m.eventCursor = 0
		}
		return m, nil, false, nil
	case key.Matches(msg, keys.down):
		if m.cursor < len(m.entries)-1 {
			m.cursor++
			m.eventCursor = 0
		}
		return m, nil, false, nil
	case key.Matches(msg, keys.enter):
		if e, ok := m.selectedWatch(); ok {
			if len(m.eventsForWatch(e)) > 0 {
				m.mode = watchModeEvents
				m.eventCursor = 0
				return m, nil, false, nil
			}
			if !m.running {
				m.running = true
				m.err = ""
				return m, m.runWatchCmd(e.Name), false, nil
			}
		}
		return m, nil, false, nil
	case key.Matches(msg, keys.retry): // r = run selected watch
		if e, ok := m.selectedWatch(); ok && !m.running {
			m.running = true
			m.err = ""
			return m, m.runWatchCmd(e.Name), false, nil
		}
		return m, nil, false, nil
	case key.Matches(msg, keys.runAll): // R = run all watches
		if len(m.entries) > 0 && !m.running {
			m.running = true
			m.err = ""
			return m, m.runAllCmd(), false, nil
		}
		return m, nil, false, nil
	case key.Matches(msg, keys.clearAll): // c = mark unseen as seen
		if e, ok := m.selectedWatch(); ok && len(e.UnseenEvents) > 0 {
			return m, m.markSeenCmd(e.Name), false, nil
		}
		return m, nil, false, nil
	case key.Matches(msg, keys.clear): // d = delete watch (confirm)
		if e, ok := m.selectedWatch(); ok {
			m.confirmDelete = e.Name
		}
		return m, nil, false, nil
	case key.Matches(msg, keys.open):
		if e, ok := m.selectedWatch(); ok {
			if evs := m.eventsForWatch(e); len(evs) > 0 && evs[0].URL != "" {
				if err := openURL(evs[0].URL); err != nil {
					m.err = "open: " + err.Error()
				}
			}
		}
		return m, nil, false, nil
	}
	return m, nil, false, nil
}

func (m watchOverlayModel) updateEventsMode(msg tea.KeyMsg) (watchOverlayModel, tea.Cmd, bool, *domain.Ad) {
	e, ok := m.selectedWatch()
	if !ok {
		m.mode = watchModeList
		return m, nil, false, nil
	}
	evs := m.eventsForWatch(e)
	switch {
	case key.Matches(msg, keys.back):
		m.mode = watchModeList
		return m, nil, false, nil
	case key.Matches(msg, keys.up):
		if m.eventCursor > 0 {
			m.eventCursor--
		}
		return m, nil, false, nil
	case key.Matches(msg, keys.down):
		if m.eventCursor < len(evs)-1 {
			m.eventCursor++
		}
		return m, nil, false, nil
	case key.Matches(msg, keys.enter):
		if m.eventCursor >= 0 && m.eventCursor < len(evs) {
			ev := evs[m.eventCursor]
			ad := domain.Ad{
				ID:        ev.ID,
				Title:     ev.Title,
				Price:     ev.Price,
				Available: ev.Available,
			}
			return m, nil, false, &ad
		}
		return m, nil, false, nil
	case key.Matches(msg, keys.open):
		if m.eventCursor >= 0 && m.eventCursor < len(evs) && evs[m.eventCursor].URL != "" {
			if err := openURL(evs[m.eventCursor].URL); err != nil {
				m.err = "open: " + err.Error()
			}
		}
		return m, nil, false, nil
	case key.Matches(msg, keys.retry):
		if !m.running {
			m.running = true
			m.err = ""
			return m, m.runWatchCmd(e.Name), false, nil
		}
		return m, nil, false, nil
	case key.Matches(msg, keys.clearAll):
		if len(e.UnseenEvents) > 0 {
			m.mode = watchModeList
			return m, m.markSeenCmd(e.Name), false, nil
		}
		return m, nil, false, nil
	}
	return m, nil, false, nil
}

func (m watchOverlayModel) hints() string {
	if m.confirmDelete != "" {
		return fmt.Sprintf("confirm delete %q: d/y confirm · esc/n cancel", m.confirmDelete)
	}
	if m.mode == watchModeEvents {
		return "↑/↓ move · enter detail · o open · r check · c mark seen · esc watches"
	}
	return "↑/↓ select · enter events/check · r check · R check all · c mark seen · d delete · esc back"
}

func (m watchOverlayModel) View() string {
	if m.loading {
		return styleDim.Render("loading saved watches…")
	}
	if len(m.entries) == 0 {
		lines := []string{
			styleTitle.Render("Saved Watches"),
			"",
			styleDim.Render("No saved watches yet."),
			styleDim.Render("Fill in filters on the Search form and press ctrl+w to save a watch."),
		}
		return lipgloss.JoinVertical(lipgloss.Left, lines...)
	}

	if m.mode == watchModeEvents {
		return m.viewEvents()
	}
	return m.viewList()
}

func (m watchOverlayModel) viewList() string {
	w := max(m.width-2, 40)
	var lines []string
	header := fmt.Sprintf("Saved Watches (%d) · %d unseen", len(m.entries), m.totalUnseen())
	lines = append(lines, styleTitle.Render(header))
	if m.info != "" {
		lines = append(lines, styleAccent.Render(m.info))
	}
	if m.err != "" {
		lines = append(lines, styleError.Render(truncateWidth(m.err, w)))
	}
	if m.confirmDelete != "" {
		lines = append(lines, styleWarn.Render(fmt.Sprintf("Delete watch %q? Press d or y to confirm, esc/n to cancel.", m.confirmDelete)))
	}
	lines = append(lines, "")

	maxWatchRows := max(min(len(m.entries), (m.height-10)/2), 3)
	start := 0
	if m.cursor >= maxWatchRows {
		start = m.cursor - maxWatchRows + 1
	}
	end := min(len(m.entries), start+maxWatchRows)

	for i := start; i < end; i++ {
		e := m.entries[i]
		badge := ""
		if n := len(e.UnseenEvents); n > 0 {
			badge = fmt.Sprintf("  [%d unseen]", n)
		}
		dealTag := ""
		if e.MinDiscount > 0 {
			dealTag = fmt.Sprintf("  deal>=%.0f%%", e.MinDiscount)
		}
		last := e.LastRun
		if last == "" {
			last = "never"
		}
		line := fmt.Sprintf("%-20s  %3d ads  last %-20s%s%s",
			truncateWidth(e.Name, 20), len(e.Listings), truncateWidth(last, 20), dealTag, badge)
		line = truncateWidth(line, w)
		if i == m.cursor {
			lines = append(lines, rowSelected.Render(padWidth(line, w)))
		} else if len(e.UnseenEvents) > 0 {
			lines = append(lines, styleAccent.Render(line))
		} else {
			lines = append(lines, styleValue.Render(line))
		}
	}

	if e, ok := m.selectedWatch(); ok {
		lines = append(lines, "")
		lines = append(lines, styleDim.Render("Query: "+truncateWidth(e.EffectiveSearch(), max(w-8, 20))))
		evs := m.eventsForWatch(e)
		if len(evs) == 0 {
			lines = append(lines, styleDim.Render("No unseen matches or price drops since last check (press r to check now)."))
		} else {
			lines = append(lines, styleAccent.Render(fmt.Sprintf("Unseen matches & price drops (%d):", len(evs))))
			avail := max(m.height-len(lines)-4, 3)
			for i, ev := range evs {
				if i >= avail {
					lines = append(lines, styleDim.Render(fmt.Sprintf("  … and %d more (press enter to inspect)", len(evs)-i)))
					break
				}
				lines = append(lines, formatWatchEventRow(ev, w, false))
			}
		}
	}
	return lipgloss.JoinVertical(lipgloss.Left, lines...)
}

func (m watchOverlayModel) viewEvents() string {
	w := max(m.width-2, 40)
	e, ok := m.selectedWatch()
	if !ok {
		return ""
	}
	evs := m.eventsForWatch(e)
	var lines []string
	lines = append(lines, styleTitle.Render(fmt.Sprintf("Watch: %s (%d events)", e.Name, len(evs))))
	lines = append(lines, styleDim.Render("Query: "+truncateWidth(e.EffectiveSearch(), max(w-8, 20))))
	if m.err != "" {
		lines = append(lines, styleError.Render(truncateWidth(m.err, w)))
	}
	lines = append(lines, "")
	if len(evs) == 0 {
		lines = append(lines, styleDim.Render("No unseen matches or price drops."))
		return lipgloss.JoinVertical(lipgloss.Left, lines...)
	}

	avail := max(m.height-6, 3)
	start := 0
	if m.eventCursor >= avail {
		start = m.eventCursor - avail + 1
	}
	end := min(len(evs), start+avail)
	for i := start; i < end; i++ {
		lines = append(lines, formatWatchEventRow(evs[i], w, i == m.eventCursor))
	}
	return lipgloss.JoinVertical(lipgloss.Left, lines...)
}

func formatWatchEventRow(ev domain.WatchEvent, width int, selected bool) string {
	tag := "NEW "
	priceText := domain.FormatMoney(ev.Price, domain.CurrencyKM)
	switch {
	case ev.IsPriceDrop():
		tag = "DROP"
		priceText = fmt.Sprintf("%s→%s",
			domain.FormatMoney(ev.OldPrice, domain.CurrencyKM),
			domain.FormatMoney(ev.Price, domain.CurrencyKM))
	case ev.Type == domain.WatchEventPriceChanged:
		tag = "PRIC"
		priceText = fmt.Sprintf("%s→%s",
			domain.FormatMoney(ev.OldPrice, domain.CurrencyKM),
			domain.FormatMoney(ev.Price, domain.CurrencyKM))
	case ev.Type == domain.WatchEventRemoved:
		tag = "GONE"
	}
	dealBadge := ""
	if ev.IsDeal && ev.Deal != nil {
		dealBadge = fmt.Sprintf(" [DEAL -%.0f%%]", ev.Deal.DiscountPct)
	}
	row := truncateWidth(fmt.Sprintf("%s  %-18s  %s%s", tag, priceText, ev.Title, dealBadge), width)
	if selected {
		return rowSelected.Render(padWidth(row, width))
	}
	if ev.IsDeal {
		return styleAccent.Render(row)
	}
	if ev.IsPriceDrop() {
		return stylePrice.Render(row)
	}
	return styleValue.Render(row)
}
