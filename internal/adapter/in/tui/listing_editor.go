package tui

import (
	"context"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/bubbles/textarea"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/mustafaGlobal/pik-mcp/internal/core/domain"
	"github.com/mustafaGlobal/pik-mcp/internal/core/port"
)

type editorMode int

const (
	editorCreate editorMode = iota
	editorEdit
)

type editorStep int

const (
	stepCategory editorStep = iota
	stepCoreFields
	stepAttributes
	stepImages
	stepReview
	editorStepCount
)

func (s editorStep) label() string {
	switch s {
	case stepCategory:
		return "1.Category"
	case stepCoreFields:
		return "2.Details"
	case stepAttributes:
		return "3.Attributes"
	case stepImages:
		return "4.Images"
	case stepReview:
		return "5.Review"
	default:
		return "?"
	}
}

type editorConfirmKind int

const (
	edConfirmNone editorConfirmKind = iota
	edConfirmDiscard
	edConfirmSwitchTab
	edConfirmPublish
	edConfirmDraftAutoPublish
)

type editorOutcomeKind int

const (
	editorOutcomeNone editorOutcomeKind = iota
	editorOutcomeClosed
	editorOutcomeSaved
	editorOutcomeSwitchTab
)

type editorOutcome struct {
	kind     editorOutcomeKind
	savedID  int
	savedMsg string
	tabDelta int
}

type coreFieldID int

const (
	edFieldTitle coreFieldID = iota
	edFieldBrand
	edFieldModel
	edFieldPrice
	edFieldPriceByAgreement
	edFieldCondition
	edFieldListingType
	edFieldCanton
	edFieldCity
	edFieldQuantity
	edFieldSKU
	edFieldFreeDelivery
	edFieldDescription
)

// Async messages for listingEditorModel.
type editorDetailLoadedMsg struct {
	id     int
	detail domain.ListingDetail
	err    string
}

type editorCategoryDetailMsg struct {
	id     int
	detail domain.CategoryDetail
	err    string
}

type editorCategorySearchMsg struct {
	query string
	items []pickItem
	err   string
}

type editorCreateOrUpdateMsg struct {
	listingID int
	publish   bool
	res       domain.ListingMutationResult
	err       string
}

type editorImageUploadedMsg struct {
	listingID int
	idx       int
	total     int
	publish   bool
	err       string
}

type editorPublishedMsg struct {
	listingID int
	res       domain.ListingMutationResult
	err       string
}

var (
	editorConditionOptions = []string{domain.StateUsed, domain.StateNew, ""}
	editorTypeOptions      = []string{domain.ListingTypeSell, domain.ListingTypeBuy, domain.ListingTypeRent}
)

// listingEditorModel implements the full-screen multi-step create/edit wizard
// inside the Account tab.
type listingEditorModel struct {
	ctx        context.Context
	gateway    port.OlxGateway
	writeGw    port.OlxWriteGateway
	returnView invViewMode

	mode      editorMode
	step      editorStep
	listingID int
	wasDraft  bool
	loading   bool
	dirty     bool

	// Original snapshot in edit mode for dirty-field diffing.
	origDetail *domain.ListingDetail

	// Step 1: Category selection
	categoryID   int
	categoryName string
	catDetail    *domain.CategoryDetail
	catSearch    textinput.Model
	catMatches   []pickItem
	catCursor    int
	catListFocus bool
	catSearching bool

	// Step 2: Core fields
	coreFocus        coreFieldID
	coreScroll       int
	title            textinput.Model
	price            textinput.Model
	quantity         textinput.Model
	sku              textinput.Model
	description      textarea.Model
	priceByAgreement bool
	freeDelivery     bool
	condition        string
	listingType      string
	brandID          int
	brandName        string
	modelID          int
	modelName        string
	cantonID         int
	cantonName       string
	cityID           int
	cityName         string

	// Active picker overlay (reuses pickerModel for category/brand/model/canton/city)
	activePicker *pickerModel

	// Step 3: Category attributes (reuses attributeModel in writeMode)
	attrEditor attributeModel
	attrLoaded bool

	// Step 4: Images
	existingImages []string
	stagedImages   []string
	imgInput       textinput.Model
	imgCursor      int
	imgListFocus   bool

	// Step 5: Review
	reviewScroll int
	reviewBtn    int // 0=save/draft, 1=save&publish

	// Confirmations & submission state
	confirm        editorConfirmKind
	pendingTabMove int
	submitting     bool
	statusMsg      string
	errMsg         string

	width  int
	height int
}

func newListingEditorCreate(ctx context.Context, gw port.OlxGateway, wg port.OlxWriteGateway, returnView invViewMode, width, height int) listingEditorModel {
	e := newBaseListingEditor(ctx, gw, wg, editorCreate, returnView, width, height)
	e.step = stepCategory
	e.listingType = domain.ListingTypeSell
	e.condition = domain.StateUsed
	e.catSearch.Focus() //nolint:errcheck
	return e
}

func newListingEditorEdit(ctx context.Context, gw port.OlxGateway, wg port.OlxWriteGateway, ad domain.Ad, detail *domain.ListingDetail, state domain.ListingState, returnView invViewMode, width, height int) listingEditorModel {
	e := newBaseListingEditor(ctx, gw, wg, editorEdit, returnView, width, height)
	e.step = stepCoreFields
	e.listingID = ad.ID
	e.wasDraft = state == domain.ListingStateInactive ||
		strings.EqualFold(ad.Status, "inactive") ||
		strings.EqualFold(ad.Status, "draft")

	if detail != nil {
		e.populateFromDetail(*detail)
	} else {
		// Pre-fill basic fields from Ad while full ListingDetail loads.
		e.loading = true
		e.title.SetValue(ad.Title)
		if ad.Price > 0 {
			e.price.SetValue(trimNumber(ad.Price))
		}
		e.categoryID = ad.CategoryID
		e.condition = strings.ToLower(strings.TrimSpace(ad.State))
		e.listingType = domain.ListingTypeSell
		e.existingImages = append([]string(nil), ad.Images...)
		e.syncCoreFocus()
	}
	return e
}

func newBaseListingEditor(ctx context.Context, gw port.OlxGateway, wg port.OlxWriteGateway, mode editorMode, returnView invViewMode, width, height int) listingEditorModel {
	catSearch := textinput.New()
	catSearch.Placeholder = "search category (e.g. telefoni, automobili) or Enter for tree"
	catSearch.CharLimit = 80
	catSearch.Width = 48
	styleInput(&catSearch)

	title := textinput.New()
	title.Placeholder = "listing title (required)"
	title.CharLimit = 120
	title.Width = 48
	styleInput(&title)

	price := textinput.New()
	price.Placeholder = "price in KM (leave blank if Po dogovoru)"
	price.CharLimit = 16
	price.Width = 28
	styleInput(&price)

	qty := textinput.New()
	qty.Placeholder = "1"
	qty.CharLimit = 8
	qty.Width = 12
	styleInput(&qty)

	sku := textinput.New()
	sku.Placeholder = "optional SKU / code"
	sku.CharLimit = 64
	sku.Width = 28
	styleInput(&sku)

	desc := textarea.New()
	desc.Placeholder = "Describe your item (plain text; Enter inserts newline, ↑/↓ at edges moves fields)"
	desc.CharLimit = 4000
	desc.ShowLineNumbers = false
	desc.SetWidth(max(width-8, 30))
	desc.SetHeight(min(5, max(3, height/6)))

	imgIn := textinput.New()
	imgIn.Placeholder = "local image path or https:// URL (Tab autocompletes)"
	imgIn.CharLimit = 512
	imgIn.Width = 48
	styleInput(&imgIn)

	return listingEditorModel{
		ctx:         ctx,
		gateway:     gw,
		writeGw:     wg,
		returnView:  returnView,
		mode:        mode,
		coreFocus:   edFieldTitle,
		catSearch:   catSearch,
		title:       title,
		price:       price,
		quantity:    qty,
		sku:         sku,
		description: desc,
		imgInput:    imgIn,
		width:       width,
		height:      height,
	}
}

func (e *listingEditorModel) initCmd() tea.Cmd {
	if e.mode == editorEdit {
		if e.origDetail != nil {
			return e.fetchCategoryMetadataCmd(e.categoryID, e.origDetail.Attributes)
		}
		if e.listingID > 0 {
			return e.loadDetailCmd(e.listingID)
		}
	}
	return nil
}

func (e *listingEditorModel) populateFromDetail(d domain.ListingDetail) {
	cp := d
	e.origDetail = &cp
	e.loading = false
	e.listingID = d.ID
	if strings.EqualFold(d.Status, "inactive") || strings.EqualFold(d.Status, "draft") {
		e.wasDraft = true
	}

	e.categoryID = d.CategoryID
	if e.categoryID <= 0 && d.Category.ID > 0 {
		e.categoryID = d.Category.ID
	}
	e.categoryName = d.Category.Name
	if e.categoryName == "" && e.categoryID > 0 {
		e.categoryName = fmt.Sprintf("Category #%d", e.categoryID)
	}

	e.title.SetValue(d.Title)
	if d.Price > 0 {
		e.price.SetValue(trimNumber(d.Price))
	} else {
		e.price.SetValue("")
	}
	e.priceByAgreement = d.PriceByAgreement
	e.condition = strings.ToLower(strings.TrimSpace(d.State))
	e.listingType = strings.ToLower(strings.TrimSpace(d.ListingType))
	if e.listingType == "" {
		e.listingType = domain.ListingTypeSell
	}
	e.brandID = d.Brand.ID
	e.brandName = d.Brand.Name
	e.modelID = d.ModelID
	if e.modelID <= 0 {
		e.modelID = d.Model.ID
	}
	e.modelName = d.Model.Name
	if c := d.MainCity(); c != nil {
		e.cityID = c.ID
		e.cityName = c.Name
		if c.CantonID > 0 {
			e.cantonID = c.CantonID
		}
	}
	if d.Quantity > 0 {
		e.quantity.SetValue(strconv.Itoa(d.Quantity))
	} else {
		e.quantity.SetValue("")
	}
	e.sku.SetValue(d.SkuNumber)
	e.freeDelivery = d.FreeDelivery
	e.description.SetValue(d.DescriptionText())
	e.existingImages = append([]string(nil), d.Images...)
	e.dirty = false
	e.syncCoreFocus()
}

func (e *listingEditorModel) resize(width, height int) {
	e.width = width
	e.height = height
	innerW := max(width-6, 20)
	innerH := max(height-8, 6)
	e.catSearch.Width = max(innerW-16, 16)
	e.title.Width = max(innerW-18, 16)
	e.price.Width = min(28, max(innerW-18, 12))
	e.sku.Width = min(28, max(innerW-18, 12))
	e.imgInput.Width = max(innerW-14, 16)
	e.description.SetWidth(max(innerW-4, 20))
	e.description.SetHeight(min(5, max(3, height/6)))
	if e.activePicker != nil {
		e.activePicker.resize(innerW, innerH)
	}
	if e.attrLoaded {
		e.attrEditor.resize(innerW, innerH)
	}
}

func (e listingEditorModel) capturesTab() bool {
	return e.step == stepImages && !e.imgListFocus && e.confirm == edConfirmNone && e.activePicker == nil
}

func (e *listingEditorModel) requestTabSwitch(delta int) {
	e.confirm = edConfirmSwitchTab
	e.pendingTabMove = delta
}

func (e listingEditorModel) loadDetailCmd(id int) tea.Cmd {
	return func() tea.Msg {
		d, err := e.gateway.Listing(e.ctx, id)
		if err != nil {
			return editorDetailLoadedMsg{id: id, err: err.Error()}
		}
		return editorDetailLoadedMsg{id: id, detail: d}
	}
}

func (e *listingEditorModel) fetchCategoryMetadataCmd(catID int, existingAttrs []domain.Attribute) tea.Cmd {
	if catID <= 0 {
		return nil
	}
	innerW := max(e.width-6, 20)
	innerH := max(e.height-8, 6)
	e.attrEditor = newWriteAttributeModel(e.ctx, e.gateway, catID, innerW, innerH, existingAttrs)
	e.attrLoaded = true

	cmds := []tea.Cmd{e.attrEditor.fetch()}
	if dg, ok := e.gateway.(port.OlxDiscoveryGateway); ok {
		cmds = append(cmds, func() tea.Msg {
			det, err := dg.Category(e.ctx, catID)
			if err != nil {
				return editorCategoryDetailMsg{id: catID, err: err.Error()}
			}
			return editorCategoryDetailMsg{id: catID, detail: det}
		})
	}
	return tea.Batch(cmds...)
}

func (e listingEditorModel) searchCategoriesCmd(query string) tea.Cmd {
	return func() tea.Msg {
		q := strings.TrimSpace(query)
		if q == "" {
			return editorCategorySearchMsg{query: q}
		}
		var items []pickItem
		seen := map[int]bool{}
		if dg, ok := e.gateway.(port.OlxDiscoveryGateway); ok {
			if sugg, err := dg.SuggestCategories(e.ctx, q); err == nil {
				for _, s := range sugg {
					if s.ID <= 0 || seen[s.ID] {
						continue
					}
					seen[s.ID] = true
					desc := strings.Join(s.ParentCategories, " > ")
					items = append(items, pickItem{id: s.ID, name: s.Name, desc: desc})
				}
			}
			if found, err := dg.FindCategories(e.ctx, q); err == nil {
				for _, f := range found {
					if f.ID <= 0 || seen[f.ID] {
						continue
					}
					seen[f.ID] = true
					items = append(items, pickItem{id: f.ID, name: f.Name, desc: f.Path})
				}
			}
		}
		if len(items) == 0 {
			cats, err := e.gateway.Categories(e.ctx)
			if err != nil {
				return editorCategorySearchMsg{query: q, err: err.Error()}
			}
			nq := domain.NormaliseText(q)
			var walk func([]domain.Category, string)
			walk = func(cs []domain.Category, prefix string) {
				for _, c := range cs {
					pathStr := c.Name
					if prefix != "" {
						pathStr = prefix + " > " + c.Name
					}
					if strings.Contains(domain.NormaliseText(c.Name), nq) || strings.Contains(domain.NormaliseText(pathStr), nq) {
						if !seen[c.ID] {
							seen[c.ID] = true
							items = append(items, pickItem{id: c.ID, name: c.Name, desc: prefix})
						}
					}
					walk(c.SubCategories, pathStr)
				}
			}
			walk(cats, "")
		}
		return editorCategorySearchMsg{query: q, items: items}
	}
}

func (e listingEditorModel) Update(msg tea.Msg) (listingEditorModel, tea.Cmd, editorOutcome) {
	switch msg := msg.(type) {
	case editorDetailLoadedMsg:
		if msg.id != e.listingID {
			return e, nil, editorOutcome{}
		}
		e.loading = false
		if msg.err != "" {
			e.errMsg = "failed to load listing detail: " + msg.err
			return e, nil, editorOutcome{}
		}
		e.populateFromDetail(msg.detail)
		return e, e.fetchCategoryMetadataCmd(e.categoryID, msg.detail.Attributes), editorOutcome{}

	case editorCategoryDetailMsg:
		if msg.id != e.categoryID {
			return e, nil, editorOutcome{}
		}
		if msg.err == "" {
			cp := msg.detail
			e.catDetail = &cp
			if e.categoryName == "" || strings.HasPrefix(e.categoryName, "Category #") {
				e.categoryName = msg.detail.Name
			}
		}
		return e, nil, editorOutcome{}

	case editorCategorySearchMsg:
		e.catSearching = false
		if msg.err != "" {
			e.errMsg = msg.err
			return e, nil, editorOutcome{}
		}
		e.catMatches = msg.items
		e.catCursor = 0
		if len(e.catMatches) > 0 {
			e.catListFocus = true
			e.catSearch.Blur()
			e.errMsg = ""
		} else {
			e.errMsg = fmt.Sprintf("no categories matched %q (press Enter on empty query to browse full tree)", msg.query)
		}
		return e, nil, editorOutcome{}

	case pickerFetchedMsg:
		if e.activePicker != nil {
			p, cmd := e.activePicker.Update(msg)
			e.activePicker = &p
			return e, cmd, editorOutcome{}
		}
		return e, nil, editorOutcome{}

	case attributesFetchedMsg:
		if e.attrLoaded {
			var cmd tea.Cmd
			e.attrEditor, cmd, _ = e.attrEditor.Update(msg)
			return e, cmd, editorOutcome{}
		}
		return e, nil, editorOutcome{}

	case editorCreateOrUpdateMsg:
		if msg.err != "" {
			e.submitting = false
			e.statusMsg = ""
			e.errMsg = msg.err
			return e, nil, editorOutcome{}
		}
		id := msg.listingID
		if id <= 0 {
			id = msg.res.ID
		}
		if id > 0 {
			e.listingID = id
		}
		if len(e.stagedImages) > 0 {
			e.statusMsg = fmt.Sprintf("Uploading image 1/%d…", len(e.stagedImages))
			return e, e.uploadImageStepCmd(e.listingID, 0, msg.publish), editorOutcome{}
		}
		if msg.publish {
			e.statusMsg = fmt.Sprintf("Publishing listing #%d…", e.listingID)
			return e, e.publishListingCmd(e.listingID), editorOutcome{}
		}
		e.submitting = false
		e.dirty = false
		doneMsg := strings.TrimSpace(msg.res.Message)
		if doneMsg == "" {
			if e.mode == editorCreate {
				doneMsg = fmt.Sprintf("created draft listing #%d", e.listingID)
			} else {
				doneMsg = fmt.Sprintf("updated listing #%d", e.listingID)
			}
		}
		return e, nil, editorOutcome{kind: editorOutcomeSaved, savedID: e.listingID, savedMsg: doneMsg}

	case editorImageUploadedMsg:
		if msg.err != "" {
			e.submitting = false
			e.statusMsg = ""
			e.errMsg = fmt.Sprintf("image %d/%d upload failed: %s", msg.idx+1, msg.total, msg.err)
			return e, nil, editorOutcome{}
		}
		nextIdx := msg.idx + 1
		if nextIdx < msg.total {
			e.statusMsg = fmt.Sprintf("Uploading image %d/%d…", nextIdx+1, msg.total)
			return e, e.uploadImageStepCmd(msg.listingID, nextIdx, msg.publish), editorOutcome{}
		}
		if msg.publish {
			e.statusMsg = fmt.Sprintf("Publishing listing #%d…", msg.listingID)
			return e, e.publishListingCmd(msg.listingID), editorOutcome{}
		}
		e.submitting = false
		e.dirty = false
		verb := "updated"
		if e.mode == editorCreate {
			verb = "created draft"
		}
		doneMsg := fmt.Sprintf("%s listing #%d (%d image(s) uploaded)", verb, msg.listingID, msg.total)
		return e, nil, editorOutcome{kind: editorOutcomeSaved, savedID: msg.listingID, savedMsg: doneMsg}

	case editorPublishedMsg:
		e.submitting = false
		e.statusMsg = ""
		if msg.err != "" {
			e.errMsg = fmt.Sprintf("listing #%d saved, but publish failed: %s", msg.listingID, msg.err)
			return e, nil, editorOutcome{}
		}
		e.dirty = false
		doneMsg := strings.TrimSpace(msg.res.Message)
		if doneMsg == "" {
			doneMsg = fmt.Sprintf("listing #%d saved and published", msg.listingID)
		}
		return e, nil, editorOutcome{kind: editorOutcomeSaved, savedID: msg.listingID, savedMsg: doneMsg}

	case tea.KeyMsg:
		return e.updateKey(msg)
	}

	return e, nil, editorOutcome{}
}

func (e listingEditorModel) updateKey(msg tea.KeyMsg) (listingEditorModel, tea.Cmd, editorOutcome) {
	if e.submitting {
		return e, nil, editorOutcome{}
	}

	// Confirmation prompt takes precedence over everything.
	if e.confirm != edConfirmNone {
		return e.updateConfirmKey(msg)
	}

	// Active picker overlay takes precedence over step inputs.
	if e.activePicker != nil {
		return e.updatePickerKey(msg)
	}

	// Wizard-level step navigation & save shortcuts.
	switch {
	case key.Matches(msg, keys.stepNext):
		e.setStep((e.step + 1) % editorStepCount)
		return e, nil, editorOutcome{}
	case key.Matches(msg, keys.stepPrev):
		e.setStep((e.step + editorStepCount - 1) % editorStepCount)
		return e, nil, editorOutcome{}
	case key.Matches(msg, keys.save):
		return e.initiateSubmit(false)
	case key.Matches(msg, keys.publish):
		return e.initiateSubmit(true)
	}

	switch e.step {
	case stepCategory:
		return e.updateCategoryStepKey(msg)
	case stepCoreFields:
		return e.updateCoreStepKey(msg)
	case stepAttributes:
		return e.updateAttributesStepKey(msg)
	case stepImages:
		return e.updateImagesStepKey(msg)
	case stepReview:
		return e.updateReviewStepKey(msg)
	}
	return e, nil, editorOutcome{}
}

func (e listingEditorModel) updateConfirmKey(msg tea.KeyMsg) (listingEditorModel, tea.Cmd, editorOutcome) {
	kind := e.confirm
	switch strings.ToLower(msg.String()) {
	case "y", "enter":
		e.confirm = edConfirmNone
		switch kind {
		case edConfirmDiscard:
			return e, nil, editorOutcome{kind: editorOutcomeClosed}
		case edConfirmSwitchTab:
			delta := e.pendingTabMove
			e.pendingTabMove = 0
			return e, nil, editorOutcome{kind: editorOutcomeSwitchTab, tabDelta: delta}
		case edConfirmPublish:
			return e.dispatchSubmit(true)
		case edConfirmDraftAutoPublish:
			return e.dispatchSubmit(false)
		}
	default:
		e.confirm = edConfirmNone
		e.pendingTabMove = 0
	}
	return e, nil, editorOutcome{}
}

func (e listingEditorModel) requestCancel() (listingEditorModel, tea.Cmd, editorOutcome) {
	if e.dirty {
		e.confirm = edConfirmDiscard
		return e, nil, editorOutcome{}
	}
	return e, nil, editorOutcome{kind: editorOutcomeClosed}
}

func (e *listingEditorModel) openPicker(kind pickerKind) tea.Cmd {
	innerW := max(e.width-6, 20)
	innerH := max(e.height-8, 6)
	p := newPicker(e.ctx, e.gateway, kind, e.categoryID, e.brandID, e.cantonID, innerW, innerH)
	e.activePicker = &p
	e.errMsg = ""
	return p.fetch()
}

func (e listingEditorModel) updatePickerKey(msg tea.KeyMsg) (listingEditorModel, tea.Cmd, editorOutcome) {
	if e.activePicker.list.SettingFilter() {
		p, cmd := e.activePicker.Update(msg)
		e.activePicker = &p
		return e, cmd, editorOutcome{}
	}
	switch {
	case key.Matches(msg, keys.back):
		e.activePicker = nil
		return e, nil, editorOutcome{}
	case key.Matches(msg, keys.enter):
		if it, ok := e.activePicker.list.SelectedItem().(pickItem); ok {
			kind := e.activePicker.kind
			e.activePicker = nil
			cmd := e.applyPickedValue(kind, it.id, strings.TrimSpace(it.name))
			return e, cmd, editorOutcome{}
		}
		e.activePicker = nil
		return e, nil, editorOutcome{}
	}
	p, cmd := e.activePicker.Update(msg)
	e.activePicker = &p
	return e, cmd, editorOutcome{}
}

func (e *listingEditorModel) applyPickedValue(kind pickerKind, id int, name string) tea.Cmd {
	e.dirty = true
	e.errMsg = ""
	switch kind {
	case pickCategories:
		changed := e.categoryID != id
		e.categoryID = id
		e.categoryName = name
		if changed {
			e.catDetail = nil
			e.brandID, e.brandName = 0, ""
			e.modelID, e.modelName = 0, ""
		}
		cmd := e.fetchCategoryMetadataCmd(id, nil)
		if e.mode == editorCreate {
			e.setStep(stepCoreFields)
		}
		return cmd
	case pickBrands:
		if e.brandID != id {
			e.brandID = id
			e.brandName = name
			e.modelID, e.modelName = 0, ""
		}
	case pickModels:
		e.modelID = id
		e.modelName = name
	case pickCantons:
		if e.cantonID != id {
			e.cantonID = id
			e.cantonName = name
			e.cityID, e.cityName = 0, ""
		}
	case pickCities:
		e.cityID = id
		e.cityName = name
	}
	return nil
}

func (e *listingEditorModel) setStep(s editorStep) {
	e.step = s
	e.errMsg = ""
	e.blurAllInputs()
	switch s {
	case stepCategory:
		if e.mode == editorCreate && !e.catListFocus {
			e.catSearch.Focus() //nolint:errcheck
		}
	case stepCoreFields:
		e.syncCoreFocus()
	case stepImages:
		if !e.imgListFocus {
			e.imgInput.Focus() //nolint:errcheck
		}
	}
}

func (e *listingEditorModel) blurAllInputs() {
	e.catSearch.Blur()
	e.title.Blur()
	e.price.Blur()
	e.quantity.Blur()
	e.sku.Blur()
	e.description.Blur()
	e.imgInput.Blur()
}

func (e listingEditorModel) updateCategoryStepKey(msg tea.KeyMsg) (listingEditorModel, tea.Cmd, editorOutcome) {
	if key.Matches(msg, keys.back) {
		return e.requestCancel()
	}
	if e.mode == editorEdit {
		if key.Matches(msg, keys.enter) {
			e.setStep(stepCoreFields)
		}
		return e, nil, editorOutcome{}
	}
	if msg.String() == "ctrl+t" {
		return e, e.openPicker(pickCategories), editorOutcome{}
	}

	if e.catListFocus {
		switch {
		case key.Matches(msg, keys.up):
			if e.catCursor > 0 {
				e.catCursor--
			} else {
				e.catListFocus = false
				e.catSearch.Focus() //nolint:errcheck
			}
			return e, nil, editorOutcome{}
		case key.Matches(msg, keys.down):
			if e.catCursor+1 < len(e.catMatches) {
				e.catCursor++
			}
			return e, nil, editorOutcome{}
		case msg.String() == "t":
			return e, e.openPicker(pickCategories), editorOutcome{}
		case key.Matches(msg, keys.enter):
			if e.catCursor >= 0 && e.catCursor < len(e.catMatches) {
				it := e.catMatches[e.catCursor]
				cmd := e.applyPickedValue(pickCategories, it.id, strings.TrimSpace(it.name))
				return e, cmd, editorOutcome{}
			}
			return e, nil, editorOutcome{}
		}
		return e, nil, editorOutcome{}
	}

	// Category search input focused.
	switch {
	case msg.Type == tea.KeyDown && len(e.catMatches) > 0:
		e.catListFocus = true
		e.catSearch.Blur()
		return e, nil, editorOutcome{}
	case key.Matches(msg, keys.enter):
		q := strings.TrimSpace(e.catSearch.Value())
		if q == "" {
			return e, e.openPicker(pickCategories), editorOutcome{}
		}
		e.catSearching = true
		e.errMsg = ""
		return e, e.searchCategoriesCmd(q), editorOutcome{}
	}

	var cmd tea.Cmd
	e.catSearch, cmd = e.catSearch.Update(msg)
	return e, cmd, editorOutcome{}
}

func (e listingEditorModel) visibleCoreFields() []coreFieldID {
	fields := []coreFieldID{edFieldTitle}
	if e.catDetail == nil || e.catDetail.ShowBrand || e.catDetail.BrandRequired || e.brandID > 0 {
		fields = append(fields, edFieldBrand)
	}
	if e.brandID > 0 && (e.catDetail == nil || e.catDetail.HasModels || e.catDetail.ModelRequired || e.modelID > 0) {
		fields = append(fields, edFieldModel)
	}
	if e.catDetail == nil || e.catDetail.ShowPrice || strings.TrimSpace(e.price.Value()) != "" {
		fields = append(fields, edFieldPrice)
	}
	fields = append(fields, edFieldPriceByAgreement)
	if e.catDetail == nil || e.catDetail.ShowCondition || e.condition != "" {
		fields = append(fields, edFieldCondition)
	}
	fields = append(fields,
		edFieldListingType,
		edFieldCanton,
		edFieldCity,
		edFieldQuantity,
		edFieldSKU,
		edFieldFreeDelivery,
		edFieldDescription,
	)
	return fields
}

func (e *listingEditorModel) syncCoreFocus() {
	e.blurAllInputs()
	vis := e.visibleCoreFields()
	found := false
	for _, f := range vis {
		if f == e.coreFocus {
			found = true
			break
		}
	}
	if !found && len(vis) > 0 {
		e.coreFocus = vis[0]
	}
	switch e.coreFocus {
	case edFieldTitle:
		e.title.Focus() //nolint:errcheck
	case edFieldPrice:
		e.price.Focus() //nolint:errcheck
	case edFieldQuantity:
		e.quantity.Focus() //nolint:errcheck
	case edFieldSKU:
		e.sku.Focus() //nolint:errcheck
	case edFieldDescription:
		e.description.Focus() //nolint:errcheck
	}
}

func (e *listingEditorModel) moveCoreFocus(delta int) {
	vis := e.visibleCoreFields()
	if len(vis) == 0 {
		return
	}
	idx := 0
	for i, f := range vis {
		if f == e.coreFocus {
			idx = i
			break
		}
	}
	idx = (idx + delta + len(vis)) % len(vis)
	e.coreFocus = vis[idx]
	e.syncCoreFocus()
}

func (e listingEditorModel) isCoreTypingField() bool {
	switch e.coreFocus {
	case edFieldTitle, edFieldPrice, edFieldQuantity, edFieldSKU, edFieldDescription:
		return true
	}
	return false
}

func (e listingEditorModel) updateCoreStepKey(msg tea.KeyMsg) (listingEditorModel, tea.Cmd, editorOutcome) {
	if key.Matches(msg, keys.back) {
		return e.requestCancel()
	}

	// Description textarea: allow multiline typing, but move fields on ctrl+up/down or at edges.
	if e.coreFocus == edFieldDescription {
		switch msg.String() {
		case "ctrl+up":
			e.moveCoreFocus(-1)
			return e, nil, editorOutcome{}
		case "ctrl+down":
			e.moveCoreFocus(1)
			return e, nil, editorOutcome{}
		case "up":
			if e.description.Line() == 0 {
				e.moveCoreFocus(-1)
				return e, nil, editorOutcome{}
			}
		case "down":
			if e.description.Line() >= e.description.LineCount()-1 {
				e.moveCoreFocus(1)
				return e, nil, editorOutcome{}
			}
		}
		before := e.description.Value()
		var cmd tea.Cmd
		e.description, cmd = e.description.Update(msg)
		if e.description.Value() != before {
			e.dirty = true
		}
		return e, cmd, editorOutcome{}
	}

	typing := e.isCoreTypingField()
	switch {
	case msg.Type == tea.KeyUp || (!typing && key.Matches(msg, keys.up)):
		e.moveCoreFocus(-1)
		return e, nil, editorOutcome{}
	case msg.Type == tea.KeyDown || (!typing && key.Matches(msg, keys.down)):
		e.moveCoreFocus(1)
		return e, nil, editorOutcome{}
	}

	switch e.coreFocus {
	case edFieldTitle:
		if key.Matches(msg, keys.enter) {
			e.moveCoreFocus(1)
			return e, nil, editorOutcome{}
		}
		before := e.title.Value()
		var cmd tea.Cmd
		e.title, cmd = e.title.Update(msg)
		if e.title.Value() != before {
			e.dirty = true
		}
		return e, cmd, editorOutcome{}

	case edFieldPrice:
		if key.Matches(msg, keys.enter) {
			e.moveCoreFocus(1)
			return e, nil, editorOutcome{}
		}
		before := e.price.Value()
		var cmd tea.Cmd
		e.price, cmd = e.price.Update(msg)
		if e.price.Value() != before {
			e.dirty = true
		}
		return e, cmd, editorOutcome{}

	case edFieldQuantity:
		if key.Matches(msg, keys.enter) {
			e.moveCoreFocus(1)
			return e, nil, editorOutcome{}
		}
		before := e.quantity.Value()
		var cmd tea.Cmd
		e.quantity, cmd = e.quantity.Update(msg)
		if e.quantity.Value() != before {
			e.dirty = true
		}
		return e, cmd, editorOutcome{}

	case edFieldSKU:
		if key.Matches(msg, keys.enter) {
			e.moveCoreFocus(1)
			return e, nil, editorOutcome{}
		}
		before := e.sku.Value()
		var cmd tea.Cmd
		e.sku, cmd = e.sku.Update(msg)
		if e.sku.Value() != before {
			e.dirty = true
		}
		return e, cmd, editorOutcome{}

	case edFieldBrand:
		switch {
		case key.Matches(msg, keys.enter):
			if e.categoryID <= 0 {
				e.errMsg = "select a category first (step 1)"
				return e, nil, editorOutcome{}
			}
			return e, e.openPicker(pickBrands), editorOutcome{}
		case key.Matches(msg, keys.clear) || msg.Type == tea.KeyBackspace:
			if e.brandID > 0 {
				e.brandID, e.brandName = 0, ""
				e.modelID, e.modelName = 0, ""
				e.dirty = true
			}
		}

	case edFieldModel:
		switch {
		case key.Matches(msg, keys.enter):
			if e.brandID <= 0 {
				e.errMsg = "select a brand first"
				return e, nil, editorOutcome{}
			}
			return e, e.openPicker(pickModels), editorOutcome{}
		case key.Matches(msg, keys.clear) || msg.Type == tea.KeyBackspace:
			if e.modelID > 0 {
				e.modelID, e.modelName = 0, ""
				e.dirty = true
			}
		}

	case edFieldCanton:
		switch {
		case key.Matches(msg, keys.enter):
			return e, e.openPicker(pickCantons), editorOutcome{}
		case key.Matches(msg, keys.clear) || msg.Type == tea.KeyBackspace:
			if e.cantonID > 0 {
				e.cantonID, e.cantonName = 0, ""
				e.cityID, e.cityName = 0, ""
				e.dirty = true
			}
		}

	case edFieldCity:
		switch {
		case key.Matches(msg, keys.enter):
			if e.cantonID <= 0 {
				e.errMsg = "select a canton first"
				return e, nil, editorOutcome{}
			}
			return e, e.openPicker(pickCities), editorOutcome{}
		case key.Matches(msg, keys.clear) || msg.Type == tea.KeyBackspace:
			if e.cityID > 0 {
				e.cityID, e.cityName = 0, ""
				e.dirty = true
			}
		}

	case edFieldPriceByAgreement:
		if key.Matches(msg, keys.toggle) || key.Matches(msg, keys.enter) {
			e.priceByAgreement = !e.priceByAgreement
			e.dirty = true
		}

	case edFieldFreeDelivery:
		if key.Matches(msg, keys.toggle) || key.Matches(msg, keys.enter) {
			e.freeDelivery = !e.freeDelivery
			e.dirty = true
		}

	case edFieldCondition:
		if key.Matches(msg, keys.left) {
			e.condition = cycleOption(editorConditionOptions, e.condition, -1)
			e.dirty = true
		} else if key.Matches(msg, keys.right) || key.Matches(msg, keys.toggle) || key.Matches(msg, keys.enter) {
			e.condition = cycleOption(editorConditionOptions, e.condition, 1)
			e.dirty = true
		}

	case edFieldListingType:
		if key.Matches(msg, keys.left) {
			e.listingType = cycleOption(editorTypeOptions, e.listingType, -1)
			e.dirty = true
		} else if key.Matches(msg, keys.right) || key.Matches(msg, keys.toggle) || key.Matches(msg, keys.enter) {
			e.listingType = cycleOption(editorTypeOptions, e.listingType, 1)
			e.dirty = true
		}
	}

	return e, nil, editorOutcome{}
}

func cycleOption(opts []string, cur string, delta int) string {
	idx := 0
	for i, o := range opts {
		if o == cur {
			idx = i
			break
		}
	}
	return opts[(idx+delta+len(opts))%len(opts)]
}

func (e listingEditorModel) updateAttributesStepKey(msg tea.KeyMsg) (listingEditorModel, tea.Cmd, editorOutcome) {
	if !e.attrLoaded || e.categoryID <= 0 {
		if key.Matches(msg, keys.back) {
			return e.requestCancel()
		}
		return e, nil, editorOutcome{}
	}
	if key.Matches(msg, keys.back) && !e.attrEditor.inSubStep() {
		return e.requestCancel()
	}
	wasDirty := e.attrEditor.dirty
	var cmd tea.Cmd
	e.attrEditor, cmd, _ = e.attrEditor.Update(msg)
	if e.attrEditor.dirty && !wasDirty {
		e.dirty = true
	}
	return e, cmd, editorOutcome{}
}

func (e listingEditorModel) updateImagesStepKey(msg tea.KeyMsg) (listingEditorModel, tea.Cmd, editorOutcome) {
	if key.Matches(msg, keys.back) {
		return e.requestCancel()
	}
	if e.imgListFocus {
		switch {
		case key.Matches(msg, keys.up):
			if e.imgCursor > 0 {
				e.imgCursor--
			} else {
				e.imgListFocus = false
				e.imgInput.Focus() //nolint:errcheck
			}
			return e, nil, editorOutcome{}
		case key.Matches(msg, keys.down):
			if e.imgCursor+1 < len(e.stagedImages) {
				e.imgCursor++
			}
			return e, nil, editorOutcome{}
		case key.Matches(msg, keys.clear) || msg.Type == tea.KeyBackspace || msg.Type == tea.KeyDelete:
			if e.imgCursor >= 0 && e.imgCursor < len(e.stagedImages) {
				e.stagedImages = append(e.stagedImages[:e.imgCursor], e.stagedImages[e.imgCursor+1:]...)
				if e.imgCursor >= len(e.stagedImages) {
					e.imgCursor = max(len(e.stagedImages)-1, 0)
				}
				if len(e.stagedImages) == 0 {
					e.imgListFocus = false
					e.imgInput.Focus() //nolint:errcheck
				}
				e.dirty = true
			}
			return e, nil, editorOutcome{}
		}
		return e, nil, editorOutcome{}
	}

	switch {
	case msg.Type == tea.KeyTab:
		if completed, ok := autocompleteLocalPath(e.imgInput.Value()); ok {
			e.imgInput.SetValue(completed)
			e.imgInput.CursorEnd()
		}
		return e, nil, editorOutcome{}
	case msg.Type == tea.KeyDown && len(e.stagedImages) > 0:
		e.imgListFocus = true
		e.imgInput.Blur()
		return e, nil, editorOutcome{}
	case key.Matches(msg, keys.enter):
		src, err := validateImageSource(e.imgInput.Value())
		if err != nil {
			e.errMsg = err.Error()
			return e, nil, editorOutcome{}
		}
		for _, existing := range e.stagedImages {
			if existing == src {
				e.errMsg = "image already staged"
				return e, nil, editorOutcome{}
			}
		}
		e.stagedImages = append(e.stagedImages, src)
		e.imgInput.SetValue("")
		e.errMsg = ""
		e.dirty = true
		return e, nil, editorOutcome{}
	}

	var cmd tea.Cmd
	e.imgInput, cmd = e.imgInput.Update(msg)
	e.errMsg = ""
	return e, cmd, editorOutcome{}
}

func (e listingEditorModel) updateReviewStepKey(msg tea.KeyMsg) (listingEditorModel, tea.Cmd, editorOutcome) {
	canPublish := e.mode == editorCreate || e.wasDraft
	switch {
	case key.Matches(msg, keys.back):
		return e.requestCancel()
	case key.Matches(msg, keys.up):
		if e.reviewScroll > 0 {
			e.reviewScroll--
		}
		return e, nil, editorOutcome{}
	case key.Matches(msg, keys.down):
		e.reviewScroll++
		return e, nil, editorOutcome{}
	case (key.Matches(msg, keys.left) || key.Matches(msg, keys.right)) && canPublish:
		e.reviewBtn = 1 - e.reviewBtn
		return e, nil, editorOutcome{}
	case key.Matches(msg, keys.enter):
		return e.initiateSubmit(canPublish && e.reviewBtn == 1)
	}
	return e, nil, editorOutcome{}
}

func (e listingEditorModel) buildWriteInput() (domain.ListingWriteInput, []string) {
	var errs []string
	var in domain.ListingWriteInput

	title := strings.TrimSpace(e.title.Value())
	desc := strings.TrimSpace(e.description.Value())
	sku := strings.TrimSpace(e.sku.Value())

	var pricePtr *float64
	if raw := strings.TrimSpace(strings.ReplaceAll(e.price.Value(), ",", ".")); raw != "" {
		v, err := strconv.ParseFloat(raw, 64)
		if err != nil || v < 0 {
			errs = append(errs, "price must be a valid non-negative number")
		} else {
			pricePtr = &v
		}
	}

	var qtyPtr *int
	if raw := strings.TrimSpace(e.quantity.Value()); raw != "" {
		v, err := strconv.Atoi(raw)
		if err != nil || v < 0 {
			errs = append(errs, "quantity must be a valid non-negative integer")
		} else {
			qtyPtr = &v
		}
	}

	if e.mode == editorCreate {
		in.Title = title
		in.Description = desc
		in.SkuNumber = sku
		if e.categoryID > 0 {
			c := e.categoryID
			in.CategoryID = &c
		}
		if e.brandID > 0 {
			b := e.brandID
			in.BrandID = &b
		}
		if e.modelID > 0 {
			mo := e.modelID
			in.ModelID = &mo
		}
		in.Price = pricePtr
		if e.priceByAgreement {
			t := true
			in.PriceByAgreement = &t
		}
		in.State = e.condition
		in.ListingType = e.listingType
		if e.cantonID > 0 {
			ca := e.cantonID
			in.CantonID = &ca
		}
		if e.cityID > 0 {
			ci := e.cityID
			in.CityID = &ci
		}
		in.Quantity = qtyPtr
		if e.freeDelivery {
			t := true
			in.FreeDelivery = &t
		}
		if e.attrLoaded {
			in.Attributes = e.attrEditor.writeAttributes()
		}
	} else {
		// Edit mode: emit only modified fields compared to origDetail (if available).
		orig := e.origDetail
		if orig == nil || title != strings.TrimSpace(orig.Title) {
			in.Title = title
		}
		if orig == nil || desc != strings.TrimSpace(orig.DescriptionText()) {
			in.Description = desc
		}
		if orig == nil || sku != strings.TrimSpace(orig.SkuNumber) {
			in.SkuNumber = sku
		}
		if e.brandID > 0 && (orig == nil || e.brandID != orig.Brand.ID) {
			b := e.brandID
			in.BrandID = &b
		}
		if e.modelID > 0 && (orig == nil || (e.modelID != orig.ModelID && e.modelID != orig.Model.ID)) {
			mo := e.modelID
			in.ModelID = &mo
		}
		if pricePtr != nil && (orig == nil || *pricePtr != orig.Price) {
			in.Price = pricePtr
		}
		if orig == nil || e.priceByAgreement != orig.PriceByAgreement {
			v := e.priceByAgreement
			in.PriceByAgreement = &v
		}
		if e.condition != "" && (orig == nil || !strings.EqualFold(e.condition, orig.State)) {
			in.State = e.condition
		}
		if e.listingType != "" && (orig == nil || !strings.EqualFold(e.listingType, orig.ListingType)) {
			in.ListingType = e.listingType
		}
		if e.cantonID > 0 {
			origCanton := 0
			if orig != nil {
				if c := orig.MainCity(); c != nil {
					origCanton = c.CantonID
				}
			}
			if orig == nil || e.cantonID != origCanton {
				ca := e.cantonID
				in.CantonID = &ca
			}
		}
		if e.cityID > 0 {
			origCity := 0
			if orig != nil {
				if c := orig.MainCity(); c != nil {
					origCity = c.ID
				}
			}
			if orig == nil || e.cityID != origCity {
				ci := e.cityID
				in.CityID = &ci
			}
		}
		if qtyPtr != nil && (orig == nil || *qtyPtr != orig.Quantity) {
			in.Quantity = qtyPtr
		}
		if orig == nil || e.freeDelivery != orig.FreeDelivery {
			v := e.freeDelivery
			in.FreeDelivery = &v
		}
		if e.attrLoaded && e.attrEditor.dirty {
			in.Attributes = e.attrEditor.writeAttributes()
		}
	}

	// Category rules & required attribute checks.
	if e.mode == editorCreate {
		if e.catDetail != nil && e.catDetail.BrandRequired && e.brandID <= 0 {
			errs = append(errs, "brand is required for this category")
		}
		if e.catDetail != nil && e.catDetail.ModelRequired && e.modelID <= 0 {
			errs = append(errs, "model is required for this category")
		}
	}
	if e.attrLoaded {
		for _, missing := range e.attrEditor.missingRequired() {
			name := missing.Name
			if name == "" {
				name = missing.Code
			}
			errs = append(errs, fmt.Sprintf("required attribute %q is missing", name))
		}
	}

	if e.mode == editorCreate {
		if err := in.ValidateCreate(); err != nil {
			errs = append(errs, err.Error())
		}
	} else {
		if err := in.ValidateUpdate(); err != nil && len(e.stagedImages) == 0 {
			errs = append(errs, err.Error())
		}
	}

	return in, errs
}

func (e listingEditorModel) initiateSubmit(publish bool) (listingEditorModel, tea.Cmd, editorOutcome) {
	if e.writeGw == nil {
		e.errMsg = "gateway does not support write operations"
		return e, nil, editorOutcome{}
	}
	_, errs := e.buildWriteInput()
	if len(errs) > 0 {
		e.errMsg = strings.Join(errs, "; ")
		return e, nil, editorOutcome{}
	}
	if publish {
		e.confirm = edConfirmPublish
		return e, nil, editorOutcome{}
	}
	if e.mode == editorEdit && e.wasDraft {
		e.confirm = edConfirmDraftAutoPublish
		return e, nil, editorOutcome{}
	}
	return e.dispatchSubmit(false)
}

func (e listingEditorModel) dispatchSubmit(publish bool) (listingEditorModel, tea.Cmd, editorOutcome) {
	in, errs := e.buildWriteInput()
	if len(errs) > 0 {
		e.errMsg = strings.Join(errs, "; ")
		return e, nil, editorOutcome{}
	}
	e.submitting = true
	e.errMsg = ""

	if e.mode == editorCreate {
		e.statusMsg = "Creating listing draft…"
		return e, func() tea.Msg {
			res, err := e.writeGw.CreateListing(e.ctx, in)
			if err != nil {
				return editorCreateOrUpdateMsg{publish: publish, err: err.Error()}
			}
			return editorCreateOrUpdateMsg{listingID: res.ID, publish: publish, res: res}
		}, editorOutcome{}
	}

	// Edit mode: if only images were staged (no metadata changes), upload directly.
	if err := in.ValidateUpdate(); err != nil && len(e.stagedImages) > 0 {
		e.statusMsg = fmt.Sprintf("Uploading image 1/%d…", len(e.stagedImages))
		return e, e.uploadImageStepCmd(e.listingID, 0, publish), editorOutcome{}
	}

	id := e.listingID
	e.statusMsg = fmt.Sprintf("Updating listing #%d…", id)
	return e, func() tea.Msg {
		res, err := e.writeGw.UpdateListing(e.ctx, id, in)
		if err != nil {
			return editorCreateOrUpdateMsg{listingID: id, publish: publish, err: err.Error()}
		}
		return editorCreateOrUpdateMsg{listingID: id, publish: publish, res: res}
	}, editorOutcome{}
}

func (e listingEditorModel) uploadImageStepCmd(listingID, idx int, publish bool) tea.Cmd {
	src := e.stagedImages[idx]
	total := len(e.stagedImages)
	return func() tea.Msg {
		if _, err := e.writeGw.UploadListingImages(e.ctx, listingID, []string{src}); err != nil {
			return editorImageUploadedMsg{listingID: listingID, idx: idx, total: total, publish: publish, err: err.Error()}
		}
		return editorImageUploadedMsg{listingID: listingID, idx: idx, total: total, publish: publish}
	}
}

func (e listingEditorModel) publishListingCmd(listingID int) tea.Cmd {
	return func() tea.Msg {
		res, err := e.writeGw.PublishListing(e.ctx, listingID)
		if err != nil {
			return editorPublishedMsg{listingID: listingID, err: err.Error()}
		}
		return editorPublishedMsg{listingID: listingID, res: res}
	}
}

func (e listingEditorModel) hints() string {
	if e.submitting {
		return "submitting to OLX.ba…"
	}
	if e.confirm != edConfirmNone {
		return "y/enter confirm · n/esc cancel"
	}
	if e.activePicker != nil {
		return "/ filter · ↑/↓ select · enter pick · esc cancel"
	}
	nav := "ctrl+←/→ or F2/F3 step · ctrl+s save · esc cancel"
	switch e.step {
	case stepCategory:
		if e.mode == editorEdit {
			return "enter next · " + nav
		}
		return "enter search/pick · ctrl+t tree · " + nav
	case stepCoreFields:
		return "↑/↓ field · enter pick/toggle · d clear · " + nav
	case stepAttributes:
		return "/ filter · enter edit · d clear · " + nav
	case stepImages:
		return "tab autocomplete · enter add · d remove · " + nav
	case stepReview:
		return "←/→ action · enter submit · ctrl+p publish · " + nav
	}
	return nav
}

func (e listingEditorModel) View(width, height int) string {
	innerW := max(width-4, 24)
	innerH := max(height-4, 6)

	title := "New Listing Wizard"
	if e.mode == editorEdit {
		title = fmt.Sprintf("Edit Listing #%d", e.listingID)
	}
	if e.dirty {
		title += " *"
	}

	// Step bar
	stepBar := e.stepBarView(innerW)

	// Footer (confirm / submitting / error)
	var footer []string
	switch e.confirm {
	case edConfirmDiscard:
		footer = append(footer, styleWarn.Bold(true).Render("Discard unsaved changes? (y/n)"))
	case edConfirmSwitchTab:
		footer = append(footer, styleWarn.Bold(true).Render("Discard unsaved changes and switch tab? (y/n)"))
	case edConfirmPublish:
		footer = append(footer, styleWarn.Bold(true).Render("Save and publish this listing to active OLX.ba listings? (y/n)"))
	case edConfirmDraftAutoPublish:
		for _, line := range wrapPlain("WARNING: "+domain.DraftAutoPublishWarning+" Continue? (y/n)", innerW) {
			footer = append(footer, styleWarn.Bold(true).Render(line))
		}
	default:
		if e.submitting && e.statusMsg != "" {
			footer = append(footer, styleAccent.Render("● "+truncateWidth(e.statusMsg, innerW-2)))
		} else if e.errMsg != "" {
			footer = append(footer, styleError.Render(truncateWidth("Error: "+e.errMsg, innerW)))
		}
	}

	bodyH := max(innerH-2-len(footer), 3)

	var body string
	if e.loading {
		body = lipgloss.Place(innerW, bodyH, lipgloss.Center, lipgloss.Center, styleDim.Render("loading listing details…"))
	} else if e.activePicker != nil {
		e.activePicker.resize(innerW, max(bodyH-1, 3))
		header := styleTitle.Render("Select " + e.activePicker.kind.title())
		body = lipgloss.JoinVertical(lipgloss.Left, header, e.activePicker.View())
	} else {
		switch e.step {
		case stepCategory:
			body = e.viewCategoryStep(innerW, bodyH)
		case stepCoreFields:
			body = e.viewCoreStep(innerW, bodyH)
		case stepAttributes:
			body = e.viewAttributesStep(innerW, bodyH)
		case stepImages:
			body = e.viewImagesStep(innerW, bodyH)
		case stepReview:
			body = e.viewReviewStep(innerW, bodyH)
		}
	}

	if curH := lipgloss.Height(body); curH < bodyH {
		body += strings.Repeat("\n", bodyH-curH)
	}

	parts := []string{stepBar, "", body}
	parts = append(parts, footer...)
	return panel(title, lipgloss.JoinVertical(lipgloss.Left, parts...), width, height, true)
}

func (e listingEditorModel) stepBarView(width int) string {
	var pills []string
	for i := range int(editorStepCount) {
		s := editorStep(i)
		if s == e.step {
			pills = append(pills, pillSelected.Render(s.label()))
		} else {
			pills = append(pills, pillPlain.Render(s.label()))
		}
	}
	return truncateWidth(lipgloss.JoinHorizontal(lipgloss.Left, pills...), width)
}

func (e listingEditorModel) viewCategoryStep(width, height int) string {
	var rows []string
	if e.mode == editorEdit {
		rows = append(rows, styleTitle.Render("Category (Locked in Edit Mode)"), "")
		catLabel := e.categoryName
		if catLabel == "" {
			catLabel = fmt.Sprintf("#%d", e.categoryID)
		}
		rows = append(rows, kvRow("Category", fmt.Sprintf("%s (ID %d)", catLabel, e.categoryID), width), "")
		for _, line := range wrapPlain("OLX.ba restricts changing the category of an existing listing to preserve category-specific attributes. Press Enter or F2/Ctrl+→ to edit listing details.", width) {
			rows = append(rows, styleDim.Render(line))
		}
		return lipgloss.JoinVertical(lipgloss.Left, rows...)
	}

	rows = append(rows, styleTitle.Render("Choose Listing Category"))
	if e.categoryID > 0 {
		rows = append(rows, styleAccent.Render(truncateWidth(fmt.Sprintf("Selected: %s (#%d)", e.categoryName, e.categoryID), width)))
	} else {
		rows = append(rows, styleDim.Render("Search by keyword (Enter) or leave blank and press Enter / Ctrl+T to browse the full tree."))
	}
	rows = append(rows, "")

	lbl := styleLabel.Render("Search: ")
	if !e.catListFocus {
		lbl = styleAccent.Render("Search: ")
	}
	e.catSearch.Width = max(width-10, 16)
	rows = append(rows, lipgloss.JoinHorizontal(lipgloss.Left, lbl, e.catSearch.View()), "")

	if e.catSearching {
		rows = append(rows, styleDim.Render("searching categories…"))
	} else if len(e.catMatches) > 0 {
		maxRows := max(height-len(rows)-1, 3)
		start := 0
		if e.catCursor >= maxRows {
			start = e.catCursor - maxRows + 1
		}
		end := min(start+maxRows, len(e.catMatches))
		for i := start; i < end; i++ {
			it := e.catMatches[i]
			prefix := "  "
			if e.catListFocus && i == e.catCursor {
				prefix = "> "
			}
			line := fmt.Sprintf("%s%s (#%d)", prefix, it.name, it.id)
			if it.desc != "" {
				line += "  · " + it.desc
			}
			if e.catListFocus && i == e.catCursor {
				rows = append(rows, rowSelected.Render(truncateWidth(line, width)))
			} else {
				rows = append(rows, truncateWidth(line, width))
			}
		}
	}
	return lipgloss.JoinVertical(lipgloss.Left, rows...)
}

func (e listingEditorModel) viewCoreStep(width, height int) string {
	vis := e.visibleCoreFields()
	type renderedField struct {
		id    coreFieldID
		lines []string
	}
	var blocks []renderedField
	focusLineStart := 0
	focusLineEnd := 0
	totalLines := 0

	for _, f := range vis {
		focused := f == e.coreFocus
		lbl := func(name string, req bool) string {
			tag := name
			if req {
				tag += " *"
			}
			s := fmt.Sprintf("%-18s", tag)
			if focused {
				return styleAccent.Render(s)
			}
			return styleLabel.Render(s)
		}

		var lines []string
		switch f {
		case edFieldTitle:
			e.title.Width = max(width-20, 14)
			lines = []string{lipgloss.JoinHorizontal(lipgloss.Left, lbl("Title", true), e.title.View())}
		case edFieldBrand:
			req := e.catDetail != nil && e.catDetail.BrandRequired
			val := styleDim.Render("(none — Enter to pick)")
			if e.brandID > 0 {
				val = styleValue.Render(e.brandName)
			}
			lines = []string{lipgloss.JoinHorizontal(lipgloss.Left, lbl("Brand", req), val)}
		case edFieldModel:
			req := e.catDetail != nil && e.catDetail.ModelRequired
			val := styleDim.Render("(none — Enter to pick)")
			if e.modelID > 0 {
				val = styleValue.Render(e.modelName)
			}
			lines = []string{lipgloss.JoinHorizontal(lipgloss.Left, lbl("Model", req), val)}
		case edFieldPrice:
			e.price.Width = min(28, max(width-20, 12))
			lines = []string{lipgloss.JoinHorizontal(lipgloss.Left, lbl("Price (KM)", false), e.price.View())}
		case edFieldPriceByAgreement:
			lines = []string{lipgloss.JoinHorizontal(lipgloss.Left, lbl("Po dogovoru", false), renderBoolToggle(e.priceByAgreement, focused))}
		case edFieldCondition:
			lines = []string{lipgloss.JoinHorizontal(lipgloss.Left, lbl("Condition", false), renderOptionPills(editorConditionOptions, e.condition, focused, "any"))}
		case edFieldListingType:
			lines = []string{lipgloss.JoinHorizontal(lipgloss.Left, lbl("Listing Type", false), renderOptionPills(editorTypeOptions, e.listingType, focused, ""))}
		case edFieldCanton:
			val := styleDim.Render("(none — Enter to pick)")
			if e.cantonID > 0 {
				val = styleValue.Render(e.cantonName)
			}
			lines = []string{lipgloss.JoinHorizontal(lipgloss.Left, lbl("Canton", false), val)}
		case edFieldCity:
			val := styleDim.Render("(pick canton first)")
			if e.cityID > 0 {
				val = styleValue.Render(e.cityName)
			} else if e.cantonID > 0 {
				val = styleDim.Render("(none — Enter to pick)")
			}
			lines = []string{lipgloss.JoinHorizontal(lipgloss.Left, lbl("City", false), val)}
		case edFieldQuantity:
			lines = []string{lipgloss.JoinHorizontal(lipgloss.Left, lbl("Quantity", false), e.quantity.View())}
		case edFieldSKU:
			lines = []string{lipgloss.JoinHorizontal(lipgloss.Left, lbl("SKU", false), e.sku.View())}
		case edFieldFreeDelivery:
			lines = []string{lipgloss.JoinHorizontal(lipgloss.Left, lbl("Free Delivery", false), renderBoolToggle(e.freeDelivery, focused))}
		case edFieldDescription:
			e.description.SetWidth(max(width-4, 20))
			descLines := []string{lbl("Description", false)}
			descLines = append(descLines, strings.Split(e.description.View(), "\n")...)
			lines = descLines
		}

		if focused {
			focusLineStart = totalLines
			focusLineEnd = totalLines + len(lines)
		}
		totalLines += len(lines)
		blocks = append(blocks, renderedField{id: f, lines: lines})
	}

	var allLines []string
	for _, b := range blocks {
		allLines = append(allLines, b.lines...)
	}

	// Scroll viewport to keep focused field visible.
	scroll := e.coreScroll
	if focusLineStart < scroll {
		scroll = focusLineStart
	}
	if focusLineEnd > scroll+height {
		scroll = max(focusLineEnd-height, 0)
	}
	if scroll > max(len(allLines)-height, 0) {
		scroll = max(len(allLines)-height, 0)
	}
	end := min(scroll+height, len(allLines))
	return strings.Join(allLines[scroll:end], "\n")
}

func renderBoolToggle(v bool, focused bool) string {
	label := "[ ] No"
	if v {
		label = "[x] Yes"
	}
	if focused {
		return pillSelected.Render(label)
	}
	return styleValue.Render(label)
}

func renderOptionPills(opts []string, current string, focused bool, emptyLabel string) string {
	var pills []string
	for _, o := range opts {
		lbl := o
		if lbl == "" {
			lbl = emptyLabel
		}
		if o == current {
			if focused {
				pills = append(pills, pillSelected.Render(lbl))
			} else {
				pills = append(pills, styleAccent.Padding(0, 1).Render(lbl))
			}
		} else {
			pills = append(pills, pillPlain.Render(lbl))
		}
	}
	return lipgloss.JoinHorizontal(lipgloss.Left, pills...)
}

func (e listingEditorModel) viewAttributesStep(width, height int) string {
	if !e.attrLoaded || e.categoryID <= 0 {
		return lipgloss.Place(width, height, lipgloss.Center, lipgloss.Center,
			styleDim.Render("Select a category in Step 1 to configure category attributes."))
	}
	e.attrEditor.resize(width, max(height-1, 3))
	header := styleDim.Render(truncateWidth("Category attributes ("+e.attrEditor.status()+")", width))
	return lipgloss.JoinVertical(lipgloss.Left, header, e.attrEditor.View())
}

func (e listingEditorModel) viewImagesStep(width, height int) string {
	var rows []string
	rows = append(rows, styleTitle.Render("Attach Listing Images"))
	if len(e.existingImages) > 0 {
		rows = append(rows, styleDim.Render(fmt.Sprintf("Existing attached images: %d (manage/delete via 'i' modal)", len(e.existingImages))))
	}
	rows = append(rows, styleDim.Render("Add local image paths (≤15 MB: jpg/png/webp/avif/heic) or https:// URLs. Tab autocompletes local paths."), "")

	lbl := styleLabel.Render("Add image: ")
	if !e.imgListFocus {
		lbl = styleAccent.Render("Add image: ")
	}
	e.imgInput.Width = max(width-13, 16)
	rows = append(rows, lipgloss.JoinHorizontal(lipgloss.Left, lbl, e.imgInput.View()), "")

	if len(e.stagedImages) == 0 {
		rows = append(rows, styleDim.Render("No new images staged for upload."))
	} else {
		rows = append(rows, styleLabel.Render(fmt.Sprintf("Staged for upload (%d):", len(e.stagedImages))))
		maxRows := max(height-len(rows)-1, 3)
		start := 0
		if e.imgCursor >= maxRows {
			start = e.imgCursor - maxRows + 1
		}
		end := min(start+maxRows, len(e.stagedImages))
		for i := start; i < end; i++ {
			prefix := "  "
			if e.imgListFocus && i == e.imgCursor {
				prefix = "> "
			}
			line := fmt.Sprintf("%s[%d] %s", prefix, i+1, e.stagedImages[i])
			if e.imgListFocus && i == e.imgCursor {
				rows = append(rows, rowSelected.Render(truncateWidth(line, width)))
			} else {
				rows = append(rows, truncateWidth(line, width))
			}
		}
	}
	return lipgloss.JoinVertical(lipgloss.Left, rows...)
}

func (e listingEditorModel) viewReviewStep(width, height int) string {
	_, errs := e.buildWriteInput()

	var lines []string
	heading := "Review New Listing"
	if e.mode == editorEdit {
		heading = fmt.Sprintf("Review Changes for Listing #%d", e.listingID)
	}
	lines = append(lines, styleTitle.Render(heading), "")

	if len(errs) > 0 {
		lines = append(lines, styleError.Render("Validation issues:"))
		for _, er := range errs {
			lines = append(lines, styleError.Render("  • "+truncateWidth(er, width-4)))
		}
		lines = append(lines, "")
	} else {
		lines = append(lines, styleAccent.Render("✓ Ready to submit"), "")
	}

	if e.mode == editorEdit && e.wasDraft {
		for _, l := range wrapPlain("WARNING: "+domain.DraftAutoPublishWarning, width) {
			lines = append(lines, styleWarn.Bold(true).Render(l))
		}
		lines = append(lines, "")
	}

	catStr := "(none)"
	if e.categoryID > 0 {
		catStr = fmt.Sprintf("%s (#%d)", e.categoryName, e.categoryID)
	}
	lines = append(lines, kvRow("Category", catStr, width))
	lines = append(lines, kvRow("Title", strings.TrimSpace(e.title.Value()), width))
	if e.brandID > 0 {
		lines = append(lines, kvRow("Brand", e.brandName, width))
	}
	if e.modelID > 0 {
		lines = append(lines, kvRow("Model", e.modelName, width))
	}
	priceStr := strings.TrimSpace(e.price.Value())
	if priceStr != "" {
		priceStr += " KM"
	}
	if e.priceByAgreement {
		if priceStr != "" {
			priceStr += " (Po dogovoru)"
		} else {
			priceStr = "Po dogovoru"
		}
	}
	if priceStr == "" {
		priceStr = "(not set)"
	}
	lines = append(lines, kvRow("Price", priceStr, width))
	if e.condition != "" {
		lines = append(lines, kvRow("Condition", e.condition, width))
	}
	if e.listingType != "" {
		lines = append(lines, kvRow("Type", e.listingType, width))
	}
	if e.cityName != "" || e.cantonName != "" {
		loc := strings.Trim(strings.Join([]string{e.cityName, e.cantonName}, ", "), ", ")
		lines = append(lines, kvRow("Location", loc, width))
	}
	if q := strings.TrimSpace(e.quantity.Value()); q != "" {
		lines = append(lines, kvRow("Quantity", q, width))
	}
	if s := strings.TrimSpace(e.sku.Value()); s != "" {
		lines = append(lines, kvRow("SKU", s, width))
	}
	if e.freeDelivery {
		lines = append(lines, kvRow("Delivery", "Free delivery", width))
	}
	if d := strings.TrimSpace(e.description.Value()); d != "" {
		firstLine := strings.Split(d, "\n")[0]
		lines = append(lines, kvRow("Description", truncateWidth(firstLine, max(width-16, 16)), width))
	}
	if e.attrLoaded {
		attrs := e.attrEditor.writeAttributes()
		lines = append(lines, kvRow("Attributes", fmt.Sprintf("%d configured", len(attrs)), width))
	}
	if len(e.stagedImages) > 0 {
		names := make([]string, 0, len(e.stagedImages))
		for _, img := range e.stagedImages {
			names = append(names, filepath.Base(img))
		}
		lines = append(lines, kvRow("New Images", fmt.Sprintf("%d (%s)", len(e.stagedImages), strings.Join(names, ", ")), width))
	}

	// Reserve 2 lines at bottom for action buttons.
	listH := max(height-2, 2)
	scroll := e.reviewScroll
	if scroll > max(len(lines)-listH, 0) {
		scroll = max(len(lines)-listH, 0)
	}
	end := min(scroll+listH, len(lines))
	body := strings.Join(lines[scroll:end], "\n")

	// Buttons
	canPublish := e.mode == editorCreate || e.wasDraft
	saveLabel := "Save as Draft (ctrl+s)"
	if e.mode == editorEdit {
		saveLabel = "Save Changes (ctrl+s)"
	}
	saveBtn := buttonPlain.Render(saveLabel)
	if e.reviewBtn == 0 || !canPublish {
		saveBtn = buttonFocus.Render(saveLabel)
	}
	btnRow := saveBtn
	if canPublish {
		pubBtn := buttonPlain.Render("Save & Publish (ctrl+p)")
		if e.reviewBtn == 1 {
			pubBtn = buttonFocus.Render("Save & Publish (ctrl+p)")
		}
		btnRow = lipgloss.JoinHorizontal(lipgloss.Left, saveBtn, "  ", pubBtn)
	}

	return lipgloss.JoinVertical(lipgloss.Left, body, "", btnRow)
}
