package tui

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/mustafaGlobal/pik-mcp/internal/core/domain"
	"github.com/mustafaGlobal/pik-mcp/internal/core/port"
	"github.com/mustafaGlobal/pik-mcp/internal/core/service"
)

// searchState is the active sub-view of the Search tab.
type searchState int

const (
	stateForm searchState = iota
	statePicker
	stateAttributes
	stateResults
	stateDetail
	stateWatchSave
	stateWatches
)

// searchModel is the Search tab: a filter form, filter pickers, the results
// list and the ad detail view.
type searchModel struct {
	ctx     context.Context
	gateway port.OlxGateway
	width   int
	height  int

	state        searchState
	detailReturn searchState
	form         formModel
	picker       pickerModel
	attrs        attributeModel
	results      resultsModel
	detail       detailModel
	watchSave    watchSaveModel
	watches      watchOverlayModel

	details       map[int]domain.ListingDetail
	unseenWatches int
	loading       bool
	err           string
	info          string
}

func newSearchModel(ctx context.Context, gateway port.OlxGateway) searchModel {
	return searchModel{
		ctx:          ctx,
		gateway:      gateway,
		state:        stateForm,
		detailReturn: stateResults,
		form:         newFormModel(),
		details:      map[int]domain.ListingDetail{},
	}
}

// adsLoadedMsg carries one page of search results (or the failure) back to
// the model. query is the query that produced the page.
type adsLoadedMsg struct {
	res   domain.SearchResult
	query domain.SearchQuery
	err   string
}

// detailLoadedMsg carries a hydrated listing back to the detail view.
type detailLoadedMsg struct {
	id     int
	detail domain.ListingDetail
	err    string
}

type searchPriceHintMsg struct {
	id   int
	hint domain.PriceSuggestion
	err  string
}

func (m searchModel) Update(msg tea.Msg) (searchModel, tea.Cmd) {
	switch msg := msg.(type) {
	case adsLoadedMsg:
		m.loading = false
		if msg.err != "" {
			m.err = msg.err
			return m, nil
		}
		m.err = ""
		m.results = newResults(msg.res, msg.query, m.width-2, m.height-2)
		m.state = stateResults
		return m, nil

	case pickerSelectMsg:
		m.form.setPicked(msg.kind, msg.id, msg.name)
		m.state = stateForm
		m.err = ""
		return m, nil

	case detailLoadedMsg:
		if m.state != stateDetail || m.detail.ad.ID != msg.id {
			return m, nil
		}
		m.detail.loading = false
		if msg.err != "" {
			m.detail.fail(msg.err)
			return m, nil
		}
		if m.details == nil {
			m.details = map[int]domain.ListingDetail{}
		}
		m.details[msg.id] = msg.detail
		m.detail.setDetail(msg.detail)
		return m, m.detail.fetchCurrentPreviewCmd(m.ctx, imageTargetSearchDetail)

	case imagePreviewMsg:
		if m.state == stateDetail {
			m.detail.applyImagePreview(msg)
		}
		return m, nil

	case imageResizeDebounceMsg:
		if m.state == stateDetail {
			return m, m.detail.applyResizeDebounce(m.ctx, imageTargetSearchDetail, msg.seq)
		}
		return m, nil

	case searchPriceHintMsg:
		if m.state != stateDetail || m.detail.ad.ID != msg.id {
			return m, nil
		}
		if msg.err != "" {
			m.detail.failPriceHint(msg.err)
			return m, nil
		}
		m.detail.setPriceHint(msg.hint)
		return m, nil

	case watchesLoadedMsg:
		unseen := 0
		for _, e := range msg.entries {
			unseen += len(e.UnseenEvents)
		}
		m.unseenWatches = unseen
		if m.state == stateWatches {
			var cmd tea.Cmd
			m.watches, cmd, _, _ = m.watches.Update(msg)
			return m, cmd
		}
		return m, nil

	case watchSavedMsg:
		m.watchSave.saving = false
		if msg.err != "" {
			m.watchSave.err = msg.err
			return m, nil
		}
		m.err = ""
		m.info = fmt.Sprintf("saved watch %s", msg.name)
		m.state = m.watchSave.returnState
		if m.state == stateForm {
			m.form.applyTextFocus()
		}
		return m, loadWatchesCmd()

	case watchRunOneMsg, watchRunAllMsg, watchSeenMsg, watchRemovedMsg:
		if m.state == stateWatches {
			var cmd tea.Cmd
			m.watches, cmd, _, _ = m.watches.Update(msg)
			return m, cmd
		}
		return m, nil
	}

	switch m.state {
	case stateForm:
		return m.updateForm(msg)
	case statePicker:
		return m.updatePicker(msg)
	case stateAttributes:
		return m.updateAttributes(msg)
	case stateResults:
		return m.updateResults(msg)
	case stateDetail:
		return m.updateDetail(msg)
	case stateWatchSave:
		return m.updateWatchSave(msg)
	case stateWatches:
		return m.updateWatches(msg)
	}
	return m, nil
}

// ---- form ----

func (m searchModel) openWatchSave(returnState searchState) (searchModel, tea.Cmd) {
	wq, errMsg := m.form.watchQuery()
	if errMsg != "" {
		m.err = errMsg
		return m, nil
	}
	if !wq.HasAny() {
		m.err = "enter a keyword or filter before saving a watch"
		return m, nil
	}
	m.err = ""
	m.info = ""
	m.form.blurText()
	m.watchSave = newWatchSaveModel(m.form, wq, returnState)
	m.state = stateWatchSave
	return m, textinput.Blink
}

func (m searchModel) openWatches(returnState searchState) (searchModel, tea.Cmd) {
	m.err = ""
	m.info = ""
	m.form.blurText()
	m.watches = newWatchOverlayModel(m.ctx, m.gateway, m.width-2, m.height-2, returnState)
	m.state = stateWatches
	return m, loadWatchesCmd()
}

func (m searchModel) updateForm(msg tea.Msg) (searchModel, tea.Cmd) {
	if msg, ok := msg.(tea.KeyMsg); ok {
		switch {
		case key.Matches(msg, keys.searchNow):
			return m.submitSearch()
		case key.Matches(msg, keys.saveWatch):
			return m.openWatchSave(stateForm)
		case key.Matches(msg, keys.watches) || (!m.form.textFocused() && msg.String() == "w"):
			return m.openWatches(stateForm)
		case key.Matches(msg, keys.enter):
			switch {
			case m.form.focusedIsSubmit():
				return m.submitSearch()
			case m.form.focusedIsSaveWatch():
				return m.openWatchSave(stateForm)
			case m.form.focusedIsWatches():
				return m.openWatches(stateForm)
			case m.form.focusedIsAttributes():
				if m.form.categoryID == 0 {
					m.err = "choose a category first"
					return m, nil
				}
				m.err = ""
				m.form.blurText()
				m.attrs = newAttributeModel(m.ctx, m.gateway, m.form.categoryID,
					m.width-2, m.height-2, m.form.attributeFilterMap())
				m.state = stateAttributes
				return m, m.attrs.fetch()
			case m.form.focusedIsPicker():
				kind, ok, reason := m.form.pickerForFocused()
				if !ok {
					m.err = reason
					return m, nil
				}
				m.form.blurText()
				m.picker = newPicker(m.ctx, m.gateway, kind,
					m.form.categoryID, m.form.brandID, m.form.cantonID,
					m.width-2, m.height-2)
				m.state = statePicker
				return m, m.picker.fetch()
			default:
				m.form.focusNext()
				return m, m.form.blink()
			}
		case key.Matches(msg, keys.down):
			m.form.focusNext()
			return m, m.form.blink()
		case key.Matches(msg, keys.up):
			m.form.focusPrev()
			return m, m.form.blink()
		case key.Matches(msg, keys.left):
			if m.form.cycleFocused(-1) {
				return m, nil
			}
		case key.Matches(msg, keys.right):
			if m.form.cycleFocused(1) {
				return m, nil
			}
		case key.Matches(msg, keys.toggle):
			if m.form.cycleFocused(1) {
				return m, nil
			}
		}
	}

	var cmd tea.Cmd
	m.form, cmd = m.form.Update(msg)
	return m, cmd
}

func (m searchModel) submitSearch() (searchModel, tea.Cmd) {
	q, errMsg := m.form.query()
	if errMsg != "" {
		m.err = errMsg
		return m, nil
	}
	m.loading = true
	m.err = ""
	return m, func() tea.Msg {
		res, err := m.gateway.SearchAds(m.ctx, q)
		if err != nil {
			return adsLoadedMsg{err: err.Error()}
		}
		return adsLoadedMsg{res: res, query: q}
	}
}

func (m searchModel) fetchPage(page int) (searchModel, tea.Cmd) {
	q := m.results.query
	q.Page = page
	m.loading = true
	m.err = ""
	return m, func() tea.Msg {
		res, err := m.gateway.SearchAds(m.ctx, q)
		if err != nil {
			return adsLoadedMsg{err: err.Error()}
		}
		return adsLoadedMsg{res: res, query: q}
	}
}

// ---- picker ----

func (m searchModel) updatePicker(msg tea.Msg) (searchModel, tea.Cmd) {
	if msg, ok := msg.(tea.KeyMsg); ok {
		switch {
		case key.Matches(msg, keys.enter) && !m.picker.list.SettingFilter():
			return m.picker.selectCurrent(m)
		case key.Matches(msg, keys.back) && !m.picker.list.SettingFilter():
			m.state = stateForm
			return m, nil
		}
	}

	var cmd tea.Cmd
	m.picker, cmd = m.picker.Update(msg)
	return m, cmd
}

// ---- attributes ----

func (m searchModel) updateAttributes(msg tea.Msg) (searchModel, tea.Cmd) {
	var cmd tea.Cmd
	var done bool
	m.attrs, cmd, done = m.attrs.Update(msg)
	if done {
		m.form.setAttributeFilters(m.attrs.filters)
		m.state = stateForm
	}
	return m, cmd
}

// ---- results ----

func (m searchModel) updateResults(msg tea.Msg) (searchModel, tea.Cmd) {
	if msg, ok := msg.(tea.KeyMsg); ok {
		switch {
		case key.Matches(msg, keys.saveWatch):
			return m.openWatchSave(stateResults)
		case key.Matches(msg, keys.watches) || msg.String() == "w":
			return m.openWatches(stateResults)
		case key.Matches(msg, keys.enter):
			if ad, ok := m.results.selectedAd(); ok {
				m.detail = newDetail(ad, m.width-2, m.height-2)
				m.detailReturn = stateResults
				m.state = stateDetail
				if cached, ok := m.details[ad.ID]; ok {
					m.detail.setDetail(cached)
					return m, m.detail.fetchCurrentPreviewCmd(m.ctx, imageTargetSearchDetail)
				}
				m.detail.loading = true
				fetchCmd := m.fetchDetail(ad.ID)
				if imgCmd := m.detail.fetchCurrentPreviewCmd(m.ctx, imageTargetSearchDetail); imgCmd != nil {
					return m, tea.Batch(fetchCmd, imgCmd)
				}
				return m, fetchCmd
			}
			return m, nil
		case key.Matches(msg, keys.open):
			if ad, ok := m.results.selectedAd(); ok {
				if err := openURL(ad.URL()); err != nil {
					m.err = "open: " + err.Error()
				}
			}
			return m, nil
		case key.Matches(msg, keys.filters):
			m.state = stateForm
			return m, nil
		case key.Matches(msg, keys.nextPage):
			if m.results.hasNextPage() {
				return m.fetchPage(m.results.query.Page + 1)
			}
			return m, nil
		case key.Matches(msg, keys.prevPage):
			if m.results.hasPrevPage() {
				return m.fetchPage(m.results.query.Page - 1)
			}
			return m, nil
		}
	}
	var cmd tea.Cmd
	m.results, cmd = m.results.Update(msg)
	return m, cmd
}

// ---- detail ----

func (m searchModel) updateDetail(msg tea.Msg) (searchModel, tea.Cmd) {
	if msg, ok := msg.(tea.KeyMsg); ok {
		if cmd, handled := m.detail.handleImageKey(m.ctx, imageTargetSearchDetail, msg); handled {
			return m, cmd
		}
		switch {
		case key.Matches(msg, keys.back):
			if m.detailReturn == stateWatches {
				m.state = stateWatches
			} else {
				m.state = stateResults
			}
			return m, nil
		case key.Matches(msg, keys.open):
			if err := openURL(m.detail.ad.URL()); err != nil {
				m.err = "open: " + err.Error()
			}
			return m, nil
		case key.Matches(msg, keys.retry):
			if m.detail.err != "" && !m.detail.loading {
				m.detail.loading = true
				m.detail.err = ""
				return m, m.fetchDetail(m.detail.ad.ID)
			}
			return m, nil
		case msg.String() == "m":
			if !m.detail.priceLoading {
				m.detail.priceLoading = true
				m.detail.priceErr = ""
				return m, m.fetchPriceHint(m.detail.ad.ID)
			}
			return m, nil
		case key.Matches(msg, keys.up):
			m.detail.scroll(-1)
			return m, nil
		case key.Matches(msg, keys.down):
			m.detail.scroll(1)
			return m, nil
		case key.Matches(msg, keys.pgUp):
			m.detail.scroll(-max(m.detail.height-1, 1))
			return m, nil
		case key.Matches(msg, keys.pgDown):
			m.detail.scroll(max(m.detail.height-1, 1))
			return m, nil
		case key.Matches(msg, keys.home):
			m.detail.offset = 0
			return m, nil
		case key.Matches(msg, keys.end):
			m.detail.offset = len(m.detail.contentLines())
			m.detail.clamp()
			return m, nil
		}
	}
	return m, nil
}

// ---- watches ----

func (m searchModel) updateWatchSave(msg tea.Msg) (searchModel, tea.Cmd) {
	var cmd tea.Cmd
	var cancel bool
	m.watchSave, cmd, cancel = m.watchSave.Update(msg)
	if cancel {
		m.state = m.watchSave.returnState
		if m.state == stateForm {
			m.form.applyTextFocus()
		}
		return m, nil
	}
	return m, cmd
}

func (m searchModel) updateWatches(msg tea.Msg) (searchModel, tea.Cmd) {
	var cmd tea.Cmd
	var closeOverlay bool
	var openAd *domain.Ad
	m.watches, cmd, closeOverlay, openAd = m.watches.Update(msg)
	if openAd != nil {
		m.detail = newDetail(*openAd, m.width-2, m.height-2)
		m.detailReturn = stateWatches
		m.state = stateDetail
		if cached, ok := m.details[openAd.ID]; ok {
			m.detail.setDetail(cached)
			return m, m.detail.fetchCurrentPreviewCmd(m.ctx, imageTargetSearchDetail)
		}
		m.detail.loading = true
		fetchCmd := m.fetchDetail(openAd.ID)
		if imgCmd := m.detail.fetchCurrentPreviewCmd(m.ctx, imageTargetSearchDetail); imgCmd != nil {
			return m, tea.Batch(fetchCmd, imgCmd)
		}
		return m, fetchCmd
	}
	if closeOverlay {
		m.state = m.watches.returnState
		if m.state == stateForm {
			m.form.applyTextFocus()
		}
		return m, loadWatchesCmd()
	}
	return m, cmd
}

func (m searchModel) fetchDetail(id int) tea.Cmd {
	return func() tea.Msg {
		d, err := m.gateway.Listing(m.ctx, id)
		if err != nil {
			return detailLoadedMsg{id: id, err: err.Error()}
		}
		return detailLoadedMsg{id: id, detail: d}
	}
}

func (m searchModel) fetchPriceHint(id int) tea.Cmd {
	return func() tea.Msg {
		hint, err := service.SuggestListingPrice(m.ctx, m.gateway, service.PriceSuggestRequest{
			IDOrURL:       strconv.Itoa(id),
			MaxPages:      1,
			MaxCandidates: 15,
		})
		if err != nil {
			return searchPriceHintMsg{id: id, err: err.Error()}
		}
		return searchPriceHintMsg{id: id, hint: hint}
	}
}

func (m *searchModel) resize(width, height int) {
	m.width, m.height = width, height
	if m.state == statePicker {
		m.picker.resize(width-2, height-2)
	}
	if m.state == stateAttributes {
		m.attrs.resize(width-2, height-2)
	}
	if m.state == stateResults {
		m.results.width, m.results.height = width-2, height-2
	}
	if m.state == stateDetail {
		m.detail.width, m.detail.height = width-2, height-2
		m.detail.clamp()
	}
	if m.state == stateWatches {
		m.watches.width, m.watches.height = width-2, height-2
	}
}

func (m *searchModel) resizeDebounceCmd() tea.Cmd {
	if m.state == stateDetail {
		return m.detail.scheduleResizeDebounce(imageTargetSearchDetail)
	}
	return nil
}

// quittable reports whether q may quit while the Search tab is active.
func (m searchModel) quittable() bool {
	switch m.state {
	case stateForm:
		return !m.form.textFocused()
	case statePicker:
		return !m.picker.list.SettingFilter()
	case stateAttributes:
		return !m.attrs.list.SettingFilter() && m.attrs.step != attrStepNumber
	case stateWatchSave:
		return false
	case stateDetail:
		return !m.detail.lightboxOpen
	default:
		return true
	}
}

func (m searchModel) hints() string {
	switch m.state {
	case stateForm:
		return "↑/↓ move · ←/→ cycle · ctrl+s search · ctrl+w save watch · ctrl+o watches · ? help"
	case statePicker:
		return "/ filter · enter pick · esc back · ? help"
	case stateAttributes:
		return m.attrs.hints()
	case stateResults:
		return "↑/↓ move · enter detail · o open · f filters · ctrl+w save watch · w watches · ? help"
	case stateDetail:
		if m.detail.lightboxOpen {
			return "[/] prev/next photo · o open · esc/P close lightbox"
		}
		return "↑/↓ scroll · p preview · [/] photo · P zoom · o open · m market · esc back · ? help"
	case stateWatchSave:
		return "enter save · ↑/↓ move · esc cancel"
	case stateWatches:
		return m.watches.hints()
	}
	return ""
}

func (m searchModel) status() string {
	if m.err != "" {
		return styleError.Render(truncateWidth(m.err, 100))
	}
	if m.loading {
		return styleDim.Render("searching…")
	}
	if m.state == stateWatches && m.watches.running {
		return styleDim.Render("checking watches…")
	}
	if m.state == stateForm && m.info != "" {
		return styleAccent.Render(truncateWidth(m.info, 80))
	}
	if m.state == stateForm && m.unseenWatches > 0 {
		return styleAccent.Render(fmt.Sprintf("%d unseen watch match(es)", m.unseenWatches))
	}
	if m.state == stateResults {
		return m.results.pageInfo()
	}
	if m.state == stateAttributes {
		if m.attrs.loading {
			return styleDim.Render("loading attributes…")
		}
		if m.attrs.err != "" {
			return styleError.Render(truncateWidth(m.attrs.err, 80))
		}
		return styleDim.Render(m.attrs.status())
	}
	if m.state == stateDetail {
		if m.detail.loading {
			return styleDim.Render("loading details…")
		}
		if m.detail.err != "" {
			return styleError.Render(truncateWidth(m.detail.err, 80))
		}
	}
	return ""
}

func (m searchModel) help() [][2]string {
	return [][2]string{
		{"search", "↑/↓ move · enter next · ←/→ cycle · space cycle · ctrl+s search · ctrl+w save watch · ctrl+o/w watches"},
		{"results", "↑/↓ move · pgup/pgdn page · g/G ends · enter detail · o open · f/esc filters · n/p pages · w watches"},
		{"detail", "↑/↓ or pgup/pgdn scroll · g/G ends · p preview · [/] photo · P zoom · o open · m market price · r retry · esc back"},
		{"attributes", "enter edit · / filter · d clear · c clear all · esc back; values: space toggle · enter apply"},
		{"watches", "↑/↓ select · enter events/check · r check · R check all · c mark seen · d delete · esc back"},
	}
}

func (m searchModel) View(width, height int) string {
	w := width - 2
	switch m.state {
	case stateForm:
		return panel("Search", m.form.viewWithWatches(w, m.unseenWatches), width, height, true)
	case statePicker:
		return panel(m.picker.kind.title(), m.picker.View(), width, height, true)
	case stateAttributes:
		return panel(m.attrs.title(), m.attrs.View(), width, height, true)
	case stateResults:
		return panel("Results", m.results.View(m.loading), width, height, true)
	case stateDetail:
		return panel("Details", m.detail.View(), width, height, true)
	case stateWatchSave:
		return panel("Save Watch", m.watchSave.View(w), width, height, true)
	case stateWatches:
		return panel("Watches", m.watches.View(), width, height, true)
	}
	return ""
}

// ---- form model ----

// formField identifies one row of the search form.
type formField int

const (
	fieldKeyword formField = iota
	fieldPriceFrom
	fieldPriceTo
	fieldCategory
	fieldBrand
	fieldModel
	fieldCanton
	fieldCity
	fieldState
	fieldListingType
	fieldSortBy
	fieldSortOrder
	fieldAttributes
	fieldSubmit
	fieldSaveWatch
	fieldWatches
	fieldCount
)

// formModel is the search filter form. Text rows use textinput components;
// picker rows open a picker on enter; state/type/sort rows cycle on
// left/right; the last row submits.
type formModel struct {
	focus formField

	keyword   textinput.Model
	priceFrom textinput.Model
	priceTo   textinput.Model

	categoryID, brandID, modelID, cantonID, cityID           int
	categoryName, brandName, modelName, cantonName, cityName string

	// attrs holds interactive category-attribute filters keyed by attr code.
	attrs map[string]domain.AttributeFilter

	state       string // "" | StateNew | StateUsed
	listingType string // "" | sell | buy | rent
	sortBy      string // "" | price | created_at | renewed_at
	sortOrder   string // "" | asc | desc
}

func newFormModel() formModel {
	f := formModel{}
	f.keyword = textinput.New()
	f.keyword.Placeholder = "e.g. audi a4"
	f.keyword.CharLimit = 120
	styleInput(&f.keyword)

	f.priceFrom = textinput.New()
	f.priceFrom.Placeholder = "min"
	f.priceFrom.CharLimit = 9
	f.priceFrom.Width = 8
	styleInput(&f.priceFrom)

	f.priceTo = textinput.New()
	f.priceTo.Placeholder = "max"
	f.priceTo.CharLimit = 9
	f.priceTo.Width = 8
	styleInput(&f.priceTo)

	f.keyword.Focus() //nolint:errcheck // blink cmd is cosmetic
	return f
}

// textFocused reports whether the focused row is a text input.
func (f formModel) textFocused() bool {
	switch f.focus {
	case fieldKeyword, fieldPriceFrom, fieldPriceTo:
		return true
	}
	return false
}

// focusedIsPicker reports whether the focused row opens a picker.
func (f formModel) focusedIsPicker() bool {
	switch f.focus {
	case fieldCategory, fieldBrand, fieldModel, fieldCanton, fieldCity:
		return true
	}
	return false
}

// focusedIsAttributes reports whether the focused row opens the interactive
// attribute editor.
func (f formModel) focusedIsAttributes() bool { return f.focus == fieldAttributes }

func (f formModel) focusedIsSubmit() bool    { return f.focus == fieldSubmit }
func (f formModel) focusedIsSaveWatch() bool { return f.focus == fieldSaveWatch }
func (f formModel) focusedIsWatches() bool   { return f.focus == fieldWatches }

// pickerForFocused returns the picker to open for the focused row, checking
// prerequisites (e.g. a brand picker needs a category first).
func (f formModel) pickerForFocused() (pickerKind, bool, string) {
	switch f.focus {
	case fieldCategory:
		return pickCategories, true, ""
	case fieldBrand:
		if f.categoryID == 0 {
			return 0, false, "choose a category first"
		}
		return pickBrands, true, ""
	case fieldModel:
		if f.categoryID == 0 || f.brandID == 0 {
			return 0, false, "choose a category and brand first"
		}
		return pickModels, true, ""
	case fieldCanton:
		return pickCantons, true, ""
	case fieldCity:
		if f.cantonID == 0 {
			return 0, false, "choose a canton first"
		}
		return pickCities, true, ""
	}
	return 0, false, ""
}

// setPicked applies a picker selection to the form, clearing dependent
// selections.
func (f *formModel) setPicked(kind pickerKind, id int, name string) {
	switch kind {
	case pickCategories:
		f.categoryID, f.categoryName = id, name
		f.brandID, f.brandName = 0, ""
		f.modelID, f.modelName = 0, ""
		f.attrs = nil
	case pickBrands:
		f.brandID, f.brandName = id, name
		f.modelID, f.modelName = 0, ""
	case pickModels:
		f.modelID, f.modelName = id, name
	case pickCantons:
		f.cantonID, f.cantonName = id, name
		f.cityID, f.cityName = 0, ""
	case pickCities:
		f.cityID, f.cityName = id, name
	}
}

func (f *formModel) focusNext() { f.setFocus((f.focus + 1) % fieldCount) }
func (f *formModel) focusPrev() { f.setFocus((f.focus + fieldCount - 1) % fieldCount) }

func (f *formModel) setFocus(n formField) {
	f.focus = n
	f.applyTextFocus()
}

func (f *formModel) applyTextFocus() {
	for _, in := range []*textinput.Model{&f.keyword, &f.priceFrom, &f.priceTo} {
		in.Blur()
	}
	switch f.focus {
	case fieldKeyword:
		f.keyword.Focus() //nolint:errcheck
	case fieldPriceFrom:
		f.priceFrom.Focus() //nolint:errcheck
	case fieldPriceTo:
		f.priceTo.Focus() //nolint:errcheck
	}
}

// blurText blurs every text input (used when opening a picker).
func (f *formModel) blurText() {
	for _, in := range []*textinput.Model{&f.keyword, &f.priceFrom, &f.priceTo} {
		in.Blur()
	}
}

// blink returns the cursor blink command of the focused input, if any.
func (f formModel) blink() tea.Cmd {
	switch f.focus {
	case fieldKeyword:
		return textinput.Blink
	case fieldPriceFrom:
		return textinput.Blink
	case fieldPriceTo:
		return textinput.Blink
	}
	return nil
}

// cycleFocused cycles a segmented row (state/type/sort/order) one step. It
// reports whether the key was consumed.
func (f *formModel) cycleFocused(dir int) bool {
	switch f.focus {
	case fieldState:
		f.state = cycleStr([]string{"", domain.StateNew, domain.StateUsed}, f.state, dir)
		return true
	case fieldListingType:
		f.listingType = cycleStr([]string{"", domain.ListingTypeSell, domain.ListingTypeBuy, domain.ListingTypeRent}, f.listingType, dir)
		return true
	case fieldSortBy:
		f.sortBy = cycleStr([]string{"", domain.SortByPrice, domain.SortByCreatedAt, domain.SortByRenewedAt}, f.sortBy, dir)
		return true
	case fieldSortOrder:
		if f.sortBy == "" {
			return false
		}
		f.sortOrder = cycleStr([]string{domain.SortOrderAsc, domain.SortOrderDesc}, f.sortOrder, dir)
		return true
	case fieldSubmit, fieldSaveWatch, fieldWatches:
		order := []formField{fieldSubmit, fieldSaveWatch, fieldWatches}
		for i, item := range order {
			if item == f.focus {
				f.focus = order[(i+dir+len(order))%len(order)]
				return true
			}
		}
	}
	return false
}

// query builds the domain search query from the form. The second return is
// a user-facing validation error, empty when the query is valid.
func (f formModel) query() (domain.SearchQuery, string) {
	q := domain.SearchQuery{
		Keyword:          strings.TrimSpace(f.keyword.Value()),
		ServerAttributes: f.attributeFilters(),
		State:            f.state,
		ListingType:      f.listingType,
		SortBy:           f.sortBy,
		SortOrder:        f.sortOrder,
	}
	if f.categoryID != 0 {
		id := f.categoryID
		q.CategoryID = &id
	}
	if f.brandID != 0 {
		id := f.brandID
		q.BrandID = &id
	}
	if f.modelID != 0 {
		id := f.modelID
		q.ModelID = &id
	}
	if f.cantonID != 0 {
		id := f.cantonID
		q.CantonID = &id
	}
	if f.cityID != 0 {
		id := f.cityID
		q.CityID = &id
	}
	if v := strings.TrimSpace(f.priceFrom.Value()); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil {
			return q, "price-from must be a whole number"
		}
		q.PriceFrom = &n
	}
	if v := strings.TrimSpace(f.priceTo.Value()); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil {
			return q, "price-to must be a whole number"
		}
		q.PriceTo = &n
	}
	return q, ""
}

// attributeFilterMap returns a copy of the selected attribute filters. The
// attribute editor owns a copy while it is open, so cancelling never mutates
// the form mid-edit.
func (f formModel) attributeFilterMap() map[string]domain.AttributeFilter {
	out := make(map[string]domain.AttributeFilter, len(f.attrs))
	for code, filter := range f.attrs {
		out[code] = filter
	}
	return out
}

// attributeFilters returns the selected filters in a stable order so the
// encoded request and the form summary do not depend on map iteration.
func (f formModel) attributeFilters() []domain.AttributeFilter {
	out := make([]domain.AttributeFilter, 0, len(f.attrs))
	for _, filter := range f.attrs {
		out = append(out, filter)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Descriptor.ID != out[j].Descriptor.ID {
			return out[i].Descriptor.ID < out[j].Descriptor.ID
		}
		return out[i].Descriptor.Code < out[j].Descriptor.Code
	})
	return out
}

func (f *formModel) setAttributeFilters(filters map[string]domain.AttributeFilter) {
	f.attrs = make(map[string]domain.AttributeFilter, len(filters))
	for code, filter := range filters {
		f.attrs[code] = filter
	}
}

func (f formModel) attributesSummary() string {
	filters := f.attributeFilters()
	if len(filters) == 0 {
		return ""
	}
	parts := make([]string, 0, len(filters))
	for _, filter := range filters {
		name := filter.Descriptor.Name
		if name == "" {
			name = filter.Descriptor.Code
		}
		parts = append(parts, name+"="+formatAttributeFilter(filter))
	}
	return strings.Join(parts, " · ")
}

// cycleStr moves cur one step (dir = ±1) through opts.
func cycleStr(opts []string, cur string, dir int) string {
	for i, o := range opts {
		if o == cur {
			return opts[(i+dir+len(opts))%len(opts)]
		}
	}
	if dir < 0 {
		return opts[len(opts)-1]
	}
	return opts[0]
}

func (f formModel) Update(msg tea.Msg) (formModel, tea.Cmd) {
	if !f.textFocused() {
		return f, nil
	}
	var cmd tea.Cmd
	switch f.focus {
	case fieldKeyword:
		f.keyword, cmd = f.keyword.Update(msg)
	case fieldPriceFrom:
		f.priceFrom, cmd = f.priceFrom.Update(msg)
	case fieldPriceTo:
		f.priceTo, cmd = f.priceTo.Update(msg)
	}
	return f, cmd
}

func (f formModel) View(width int) string {
	return f.viewWithWatches(width, 0)
}

func (f formModel) viewWithWatches(width, unseenWatches int) string {
	rows := []string{
		f.inputRow("Keyword", &f.keyword, fieldKeyword, width),
		f.priceRow(width),
		f.pickerRow("Category", f.categoryName, fieldCategory, width),
		f.pickerRow("Brand", f.brandName, fieldBrand, width),
		f.pickerRow("Model", f.modelName, fieldModel, width),
		f.pickerRow("Canton", f.cantonName, fieldCanton, width),
		f.pickerRow("City", f.cityName, fieldCity, width),
		f.segmentedRow("Condition", fieldState,
			[]segOption{{"any", ""}, {"new", domain.StateNew}, {"used", domain.StateUsed}},
			f.state, width),
		f.segmentedRow("Listing", fieldListingType,
			[]segOption{{"any", ""}, {"sell", domain.ListingTypeSell}, {"buy", domain.ListingTypeBuy}, {"rent", domain.ListingTypeRent}},
			f.listingType, width),
		f.segmentedRow("Sort", fieldSortBy,
			[]segOption{{"relevance", ""}, {"price", domain.SortByPrice}, {"date", domain.SortByCreatedAt}, {"renewed", domain.SortByRenewedAt}},
			f.sortBy, width),
		f.segmentedRow("Order", fieldSortOrder,
			[]segOption{{"asc", domain.SortOrderAsc}, {"desc", domain.SortOrderDesc}},
			f.sortOrder, width),
		f.pickerRow("Attributes", f.attributesSummary(), fieldAttributes, width),
		f.submitRow(width, unseenWatches),
	}
	return lipgloss.JoinVertical(lipgloss.Left, rows...)
}

type segOption struct {
	label string
	value string
}

func (f formModel) rowLabel(label string, field formField) string {
	if f.focus == field {
		return styleAccent.Render(fmt.Sprintf("%-11s", label))
	}
	return styleLabel.Render(fmt.Sprintf("%-11s", label))
}

func (f formModel) inputRow(label string, in *textinput.Model, field formField, width int) string {
	in.Width = max(width-15, 12)
	return lipgloss.JoinHorizontal(lipgloss.Left, f.rowLabel(label, field), " ", in.View())
}

func (f formModel) priceRow(width int) string {
	min := f.priceFrom.View()
	max := f.priceTo.View()
	row := lipgloss.JoinHorizontal(lipgloss.Left, min, styleDim.Render(" – "), max, styleDim.Render(" KM"))
	return lipgloss.JoinHorizontal(lipgloss.Left, f.rowLabel("Price", fieldPriceFrom), " ", row)
}

func (f formModel) pickerRow(label, name string, field formField, width int) string {
	value := name
	if value == "" {
		value = "none"
	}
	value = truncateWidth(value, max(width-16, 8))
	arrow := styleDim.Render("▸")
	valueStyle := styleValue
	if f.focus == field {
		valueStyle = styleAccent
	}
	return lipgloss.JoinHorizontal(lipgloss.Left, f.rowLabel(label, field), " ", valueStyle.Render(value), " ", arrow)
}

func (f formModel) segmentedRow(label string, field formField, opts []segOption, selected string, width int) string {
	var cells []string
	for _, o := range opts {
		if o.value == selected {
			cells = append(cells, pillSelected.Render(o.label))
		} else {
			cells = append(cells, pillPlain.Render(o.label))
		}
	}
	return lipgloss.JoinHorizontal(lipgloss.Left, f.rowLabel(label, field), " ", lipgloss.JoinHorizontal(lipgloss.Left, cells...))
}

func (f formModel) submitRow(width, unseenWatches int) string {
	renderBtn := func(label string, field formField) string {
		if f.focus == field {
			return buttonFocus.Render(label)
		}
		return buttonPlain.Render(label)
	}
	watchesLabel := "Watches"
	if unseenWatches > 0 {
		watchesLabel = fmt.Sprintf("Watches (%d)", unseenWatches)
	}
	bar := lipgloss.JoinHorizontal(
		lipgloss.Center,
		renderBtn("Search", fieldSubmit),
		"  ",
		renderBtn("Save Watch", fieldSaveWatch),
		"  ",
		renderBtn(watchesLabel, fieldWatches),
	)
	return lipgloss.Place(width, 1, lipgloss.Center, lipgloss.Center, bar)
}
