package tui

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/mustafaGlobal/pik-mcp/internal/core/domain"
	"github.com/mustafaGlobal/pik-mcp/internal/core/port"
	"github.com/mustafaGlobal/pik-mcp/internal/core/service"
)

type accountField int

const (
	accFieldUsername accountField = iota
	accFieldPassword
	accFieldLogin
	accFieldRefresh
	accFieldLogout
	accFieldInventory
)

type accountStatusMsg struct {
	status domain.AuthStatus
	err    string
}

type accountLoginMsg struct {
	status domain.AuthStatus
	err    string
}

type accountLogoutMsg struct {
	err string
}

// accountModel is the Account tab: live auth status, OLX credit balance,
// masked terminal sign-in form, logout control, and seller inventory browser.
type accountModel struct {
	ctx       context.Context
	gateway   port.OlxGateway
	authGw    port.OlxAuthGateway
	accountGw port.OlxAccountGateway
	writeGw   port.OlxWriteGateway
	hasAuth   bool
	hasAcct   bool
	hasWrite  bool

	status domain.AuthStatus
	focus  accountField

	username textinput.Model
	password textinput.Model
	inv      inventoryModel

	width   int
	height  int
	loading bool
	err     string
	info    string
}

func newAccountModel(ctx context.Context, gateway port.OlxGateway) accountModel {
	ag, hasAuth := port.AsAuthGateway(gateway)
	acg, hasAcct := port.AsAccountGateway(gateway)
	wg, hasWrite := port.AsWriteGateway(gateway)

	u := textinput.New()
	u.Placeholder = "username or email"
	u.CharLimit = 128
	u.Width = 32
	styleInput(&u)
	u.Focus() //nolint:errcheck // initial focus blink is cosmetic

	p := textinput.New()
	p.Placeholder = "password (never saved to disk)"
	p.CharLimit = 128
	p.Width = 32
	p.EchoMode = textinput.EchoPassword
	p.EchoCharacter = '•'
	styleInput(&p)

	m := accountModel{
		ctx:       ctx,
		gateway:   gateway,
		authGw:    ag,
		accountGw: acg,
		writeGw:   wg,
		hasAuth:   hasAuth,
		hasAcct:   hasAcct,
		hasWrite:  hasWrite,
		focus:     accFieldUsername,
		username:  u,
		password:  p,
		inv:       newInventoryModel(),
	}
	return m
}

func (m accountModel) loadStatusCmd(verify bool) tea.Cmd {
	if !m.hasAuth {
		return nil
	}
	return func() tea.Msg {
		st, err := m.authGw.AuthStatus(m.ctx, verify)
		if err != nil {
			return accountStatusMsg{status: st, err: err.Error()}
		}
		return accountStatusMsg{status: st}
	}
}

func (m accountModel) loginCmd(username, password string) tea.Cmd {
	if !m.hasAuth {
		return nil
	}
	return func() tea.Msg {
		st, err := m.authGw.Login(m.ctx, username, password, "olx-ba-tui")
		if err != nil {
			return accountLoginMsg{err: err.Error()}
		}
		if st.Profile == nil {
			if p, meErr := m.authGw.Me(m.ctx); meErr == nil {
				st.Profile = &p
				if p.Username != "" {
					st.Username = p.Username
				}
			}
		}
		return accountLoginMsg{status: st}
	}
}

func (m accountModel) logoutCmd() tea.Cmd {
	if !m.hasAuth {
		return nil
	}
	return func() tea.Msg {
		if err := m.authGw.Logout(m.ctx); err != nil {
			return accountLogoutMsg{err: err.Error()}
		}
		return accountLogoutMsg{}
	}
}

func (m *accountModel) resize(width, height int) {
	m.width = width
	m.height = height
	m.inv.resize(width, height)
}

func (m accountModel) loadInventoryCmd(state domain.ListingState, page int) tea.Cmd {
	if !m.hasAcct {
		return nil
	}
	return func() tea.Msg {
		res, err := m.accountGw.MyListings(m.ctx, state, page)
		if err != nil {
			return accountInventoryMsg{state: state, page: page, err: err.Error()}
		}
		return accountInventoryMsg{state: state, page: page, res: res}
	}
}

func (m accountModel) loadQuotasCmd() tea.Cmd {
	if !m.hasAcct {
		return nil
	}
	return func() tea.Msg {
		var msg accountQuotasMsg
		if ll, err := m.accountGw.ListingLimits(m.ctx); err == nil {
			msg.listing = &ll
		} else {
			msg.err = err.Error()
		}
		if rl, err := m.accountGw.RefreshLimits(m.ctx); err == nil {
			msg.refresh = &rl
		} else if msg.err == "" {
			msg.err = err.Error()
		}
		return msg
	}
}

func (m accountModel) loadDetailCmd(id int) tea.Cmd {
	return func() tea.Msg {
		d, err := m.gateway.Listing(m.ctx, id)
		if err != nil {
			return accountDetailMsg{id: id, err: err.Error()}
		}
		return accountDetailMsg{id: id, detail: d}
	}
}

func (m accountModel) loadPriceHintCmd(id int) tea.Cmd {
	return func() tea.Msg {
		hint, err := service.SuggestListingPrice(m.ctx, m.gateway, service.PriceSuggestRequest{
			IDOrURL:       strconv.Itoa(id),
			MaxPages:      1,
			MaxCandidates: 15,
		})
		if err != nil {
			return accountPriceHintMsg{id: id, err: err.Error()}
		}
		return accountPriceHintMsg{id: id, hint: hint}
	}
}

func (m accountModel) runMutationCmd(spec inventoryActionSpec, id int) tea.Cmd {
	if !m.hasWrite {
		return nil
	}
	return func() tea.Msg {
		res, err := spec.run(m.ctx, m.writeGw, id)
		if err != nil {
			return accountMutationMsg{action: spec.action, id: id, err: err.Error()}
		}
		return accountMutationMsg{action: spec.action, id: id, res: res}
	}
}

func (m accountModel) Update(msg tea.Msg) (accountModel, tea.Cmd) {
	switch msg := msg.(type) {
	case accountStatusMsg:
		m.loading = false
		m.status = msg.status
		if msg.err != "" {
			m.err = msg.err
		} else if msg.status.Error != "" {
			m.err = msg.status.Error
		} else {
			m.err = ""
		}
		m.syncFocusForState()
		if !m.status.Authenticated {
			m.inv.reset()
			return m, nil
		}
		if m.hasAcct && !m.inv.loaded && !m.inv.loading {
			m.inv.loading = true
			return m, tea.Batch(m.loadInventoryCmd(m.inv.state, m.inv.page), m.loadQuotasCmd())
		}
		return m, nil

	case accountLoginMsg:
		m.loading = false
		if msg.err != "" {
			m.err = msg.err
			m.info = ""
			return m, nil
		}
		m.err = ""
		m.status = msg.status
		m.password.SetValue("")
		m.info = "signed in as " + m.displayUsername()
		m.syncFocusForState()
		if m.hasAcct {
			m.inv.reset()
			m.inv.loading = true
			return m, tea.Batch(m.loadInventoryCmd(m.inv.state, 1), m.loadQuotasCmd())
		}
		return m, nil

	case accountLogoutMsg:
		m.loading = false
		if msg.err != "" {
			m.err = msg.err
			return m, nil
		}
		m.err = ""
		if p := m.activeProfile(); p != "" && p != "default" {
			m.info = fmt.Sprintf("logged out (profile %q cleared)", p)
		} else {
			m.info = "logged out (local auth.json cleared)"
		}
		m.inv.reset()
		m.status = domain.AuthStatus{
			Authenticated: false,
			Source:        domain.AuthSourceNone,
			ActiveProfile: m.status.ActiveProfile,
			ConfigPath:    m.status.ConfigPath,
		}
		m.syncFocusForState()
		return m, m.loadStatusCmd(false)

	case accountInventoryMsg:
		if msg.state != m.inv.state || msg.page != m.inv.page {
			return m, nil
		}
		m.inv.loading = false
		if msg.err != "" {
			m.inv.err = msg.err
			return m, nil
		}
		m.inv.loaded = true
		m.inv.err = ""
		if len(msg.res.Ads) == 0 && msg.page > 1 && msg.res.Meta.LastPage > 0 && msg.page > msg.res.Meta.LastPage {
			m.inv.page = msg.res.Meta.LastPage
			m.inv.loading = true
			return m, m.loadInventoryCmd(m.inv.state, m.inv.page)
		}
		m.inv.results = newResults(msg.res, domain.SearchQuery{Page: msg.page}, max(m.width-2, 1), max(m.height-2, 1))
		return m, nil

	case accountQuotasMsg:
		if msg.listing != nil {
			m.inv.listingLimits = msg.listing
		}
		if msg.refresh != nil {
			m.inv.refreshLimits = msg.refresh
		}
		return m, nil

	case accountDetailMsg:
		var cmds []tea.Cmd
		if msg.err == "" {
			if m.inv.details == nil {
				m.inv.details = map[int]domain.ListingDetail{}
			}
			m.inv.details[msg.id] = msg.detail
			if m.inv.modal == invModalImages && m.inv.imagesModal.ad.ID == msg.id {
				m.inv.imagesModal.setDetail(msg.detail)
				if c := m.inv.imagesModal.fetchSelectedPreviewCmd(m.ctx); c != nil {
					cmds = append(cmds, c)
				}
			}
		} else if m.inv.modal == invModalImages && m.inv.imagesModal.ad.ID == msg.id {
			m.inv.imagesModal.loading = false
			m.inv.imagesModal.err = msg.err
		}
		if m.inv.viewMode != invViewDetail || m.inv.detail.ad.ID != msg.id {
			return m, tea.Batch(cmds...)
		}
		m.inv.detail.loading = false
		if msg.err != "" {
			m.inv.detail.fail(msg.err)
			return m, tea.Batch(cmds...)
		}
		m.inv.detail.setDetail(msg.detail)
		if c := m.inv.detail.fetchCurrentPreviewCmd(m.ctx, imageTargetAccountDetail); c != nil {
			cmds = append(cmds, c)
		}
		return m, tea.Batch(cmds...)

	case imagePreviewMsg:
		switch msg.target {
		case imageTargetAccountModal:
			if m.inv.modal == invModalImages {
				m.inv.imagesModal.applyImagePreview(msg)
			}
		case imageTargetAccountDetail:
			if m.inv.viewMode == invViewDetail {
				m.inv.detail.applyImagePreview(msg)
			}
		}
		return m, nil

	case imageResizeDebounceMsg:
		if msg.target == imageTargetAccountDetail && m.inv.viewMode == invViewDetail {
			return m, m.inv.detail.applyResizeDebounce(m.ctx, imageTargetAccountDetail, msg.seq)
		}
		return m, nil

	case accountPriceHintMsg:
		if msg.err == "" {
			if m.inv.priceHints == nil {
				m.inv.priceHints = map[int]domain.PriceSuggestion{}
			}
			m.inv.priceHints[msg.id] = msg.hint
			if m.inv.modal == invModalPrice && m.inv.priceModal.ad.ID == msg.id {
				m.inv.priceModal.marketHint = &msg.hint
			}
		}
		if m.inv.viewMode != invViewDetail || m.inv.detail.ad.ID != msg.id {
			return m, nil
		}
		if msg.err != "" {
			m.inv.detail.failPriceHint(msg.err)
			return m, nil
		}
		m.inv.detail.setPriceHint(msg.hint)
		return m, nil

	case accountMutationMsg:
		m.inv.mutating = false
		if msg.err != "" {
			m.inv.err = msg.err
			return m, nil
		}
		delete(m.inv.details, msg.id)
		delete(m.inv.priceHints, msg.id)
		m.inv.err = ""
		m.inv.info = strings.TrimSpace(msg.res.Message)
		if m.inv.info == "" {
			m.inv.info = fmt.Sprintf("%s completed on #%d", msg.action, msg.id)
		}
		cmds := []tea.Cmd{m.loadQuotasCmd()}
		if m.inv.viewMode == invViewDetail {
			stayInDetail := msg.action == "refresh" || msg.action == "discount" || msg.action == "discount_finish" ||
				msg.action == "image_main" || msg.action == "image_upload" || msg.action == "image_delete" ||
				(msg.action == "price" && m.inv.state != domain.ListingStateInactive)
			if stayInDetail {
				m.inv.detail.loading = true
				cmds = append(cmds, m.loadDetailCmd(msg.id))
				if msg.action == "price" {
					cmds = append(cmds, m.loadPriceHintCmd(msg.id))
				}
			} else {
				m.inv.viewMode = invViewList
			}
		}
		m.inv.loading = true
		cmds = append(cmds, m.loadInventoryCmd(m.inv.state, m.inv.page))
		return m, tea.Batch(cmds...)

	case editorDetailLoadedMsg, editorCategoryDetailMsg, editorCategorySearchMsg,
		editorCreateOrUpdateMsg, editorImageUploadedMsg, editorPublishedMsg,
		pickerFetchedMsg, attributesFetchedMsg:
		if m.inv.viewMode == invViewEditor {
			return m.updateEditor(msg)
		}
		return m, nil

	case tea.KeyMsg:
		if m.loading {
			return m, nil
		}
		if m.status.Authenticated {
			return m.updateAuthedKey(msg)
		}
		typing := m.isTyping()
		switch {
		case msg.Type == tea.KeyUp || (!typing && key.Matches(msg, keys.up)):
			m.focusPrev()
			return m, nil
		case msg.Type == tea.KeyDown || (!typing && key.Matches(msg, keys.down)):
			m.focusNext()
			return m, nil
		case !typing && key.Matches(msg, keys.retry):
			return m.refresh()
		case key.Matches(msg, keys.enter):
			return m.activateFocused()
		}
	}

	var cmd tea.Cmd
	switch m.focus {
	case accFieldUsername:
		m.username, cmd = m.username.Update(msg)
	case accFieldPassword:
		m.password, cmd = m.password.Update(msg)
	}
	return m, cmd
}

func (m accountModel) updateAuthedKey(msg tea.KeyMsg) (accountModel, tea.Cmd) {
	if m.inv.modal != invModalNone {
		if m.inv.mutating {
			return m, nil
		}
		return m.updateModalKey(msg)
	}
	if m.inv.confirm != nil {
		if m.inv.mutating {
			return m, nil
		}
		c := m.inv.confirm
		switch strings.ToLower(msg.String()) {
		case "y", "enter":
			m.inv.confirm = nil
			m.inv.mutating = true
			m.inv.err = ""
			m.inv.info = fmt.Sprintf("running %s on #%d…", c.action, c.id)
			return m, func() tea.Msg {
				res, err := c.run(m.ctx, m.writeGw, c.id)
				if err != nil {
					return accountMutationMsg{action: c.action, id: c.id, err: err.Error()}
				}
				return accountMutationMsg{action: c.action, id: c.id, res: res}
			}
		default:
			m.inv.confirm = nil
			m.inv.info = "cancelled " + c.action
			return m, nil
		}
	}

	if m.inv.viewMode == invViewEditor {
		return m.updateEditor(msg)
	}
	if m.inv.viewMode == invViewDetail {
		return m.updateInventoryDetailKey(msg)
	}
	if m.focus == accFieldInventory {
		return m.updateInventoryListKey(msg)
	}

	switch {
	case key.Matches(msg, keys.left), key.Matches(msg, keys.right):
		if m.focus == accFieldRefresh {
			m.setFocus(accFieldLogout)
		} else {
			m.setFocus(accFieldRefresh)
		}
		return m, nil
	case msg.Type == tea.KeyDown || key.Matches(msg, keys.down):
		if m.hasAcct {
			m.setFocus(accFieldInventory)
		}
		return m, nil
	case key.Matches(msg, keys.retry):
		return m.refresh()
	case key.Matches(msg, keys.enter):
		return m.activateFocused()
	}
	return m, nil
}

func (m accountModel) updateInventoryListKey(msg tea.KeyMsg) (accountModel, tea.Cmd) {
	switch msg.String() {
	case "1", "2", "3", "4", "5":
		idx := int(msg.String()[0] - '1')
		return m.switchInventoryState(inventoryStates[idx])
	}

	switch {
	case key.Matches(msg, keys.back):
		m.setFocus(accFieldRefresh)
		return m, nil
	case key.Matches(msg, keys.left):
		idx := (m.inv.stateIndex() + len(inventoryStates) - 1) % len(inventoryStates)
		return m.switchInventoryState(inventoryStates[idx])
	case key.Matches(msg, keys.right):
		idx := (m.inv.stateIndex() + 1) % len(inventoryStates)
		return m.switchInventoryState(inventoryStates[idx])
	case key.Matches(msg, keys.up) && m.inv.results.cursor == 0:
		m.setFocus(accFieldRefresh)
		return m, nil
	case key.Matches(msg, keys.invNextPage):
		if m.inv.results.hasNextPage() && !m.inv.loading {
			m.inv.page++
			m.inv.loading = true
			m.inv.err = ""
			return m, m.loadInventoryCmd(m.inv.state, m.inv.page)
		}
		return m, nil
	case key.Matches(msg, keys.invPrevPage):
		if m.inv.results.hasPrevPage() && !m.inv.loading {
			m.inv.page--
			m.inv.loading = true
			m.inv.err = ""
			return m, m.loadInventoryCmd(m.inv.state, m.inv.page)
		}
		return m, nil
	case key.Matches(msg, keys.retry):
		m.inv.loading = true
		m.inv.err = ""
		m.inv.info = ""
		return m, tea.Batch(m.loadInventoryCmd(m.inv.state, m.inv.page), m.loadQuotasCmd())
	case key.Matches(msg, keys.open):
		if ad, ok := m.inv.results.selectedAd(); ok {
			if err := openURL(ad.URL()); err != nil {
				m.inv.err = "open: " + err.Error()
			}
		}
		return m, nil
	case key.Matches(msg, keys.enter):
		return m.openInventoryDetail()
	case msg.String() == "n":
		if m.hasWrite {
			return m.openListingCreate()
		}
		return m, nil
	case msg.String() == "E":
		if m.hasWrite {
			return m.openListingEdit()
		}
		return m, nil
	case msg.String() == "e":
		if m.hasWrite {
			return m.openPriceEditModal()
		}
		return m, nil
	case msg.String() == "c" || msg.String() == "%":
		if m.hasWrite {
			return m.openDiscountModal()
		}
		return m, nil
	case msg.String() == "i":
		return m.openImagesModal()
	}

	if next, cmd, handled := m.maybeTriggerInventoryAction(msg); handled {
		return next, cmd
	}

	var cmd tea.Cmd
	m.inv.results, cmd = m.inv.results.Update(msg)
	return m, cmd
}

func (m accountModel) updateInventoryDetailKey(msg tea.KeyMsg) (accountModel, tea.Cmd) {
	if cmd, handled := m.inv.detail.handleImageKey(m.ctx, imageTargetAccountDetail, msg); handled {
		return m, cmd
	}
	switch {
	case key.Matches(msg, keys.back):
		m.inv.viewMode = invViewList
		m.inv.err = ""
		return m, nil
	case key.Matches(msg, keys.open):
		if err := openURL(m.inv.detail.ad.URL()); err != nil {
			m.inv.err = "open: " + err.Error()
		}
		return m, nil
	case key.Matches(msg, keys.retry):
		if !m.inv.detail.loading {
			m.inv.detail.loading = true
			m.inv.detail.err = ""
			return m, m.loadDetailCmd(m.inv.detail.ad.ID)
		}
		return m, nil
	case msg.String() == "m":
		if !m.inv.detail.priceLoading {
			m.inv.detail.priceLoading = true
			m.inv.detail.priceErr = ""
			return m, m.loadPriceHintCmd(m.inv.detail.ad.ID)
		}
		return m, nil
	case msg.String() == "E":
		if m.hasWrite {
			return m.openListingEdit()
		}
		return m, nil
	case msg.String() == "e":
		if m.hasWrite {
			return m.openPriceEditModal()
		}
		return m, nil
	case msg.String() == "c" || msg.String() == "%":
		if m.hasWrite {
			return m.openDiscountModal()
		}
		return m, nil
	case msg.String() == "i":
		return m.openImagesModal()
	}

	if next, cmd, handled := m.maybeTriggerInventoryAction(msg); handled {
		return next, cmd
	}
	scrollDetailKey(&m.inv.detail, msg)
	return m, nil
}

func (m accountModel) switchInventoryState(state domain.ListingState) (accountModel, tea.Cmd) {
	if !m.hasAcct {
		return m, nil
	}
	if state == m.inv.state && m.inv.loaded && !m.inv.loading {
		return m, nil
	}
	m.inv.state = state
	m.inv.page = 1
	m.inv.loading = true
	m.inv.err = ""
	m.inv.info = ""
	m.inv.confirm = nil
	m.inv.results = newResults(domain.SearchResult{}, domain.SearchQuery{Page: 1}, max(m.width-2, 1), max(m.height-2, 1))
	return m, m.loadInventoryCmd(state, 1)
}

func (m accountModel) openInventoryDetail() (accountModel, tea.Cmd) {
	ad, ok := m.inv.results.selectedAd()
	if !ok {
		return m, nil
	}
	m.inv.detail = newDetail(ad, max(m.width-2, 1), max(m.height-4, 1))
	m.inv.viewMode = invViewDetail
	m.inv.err = ""
	var cmds []tea.Cmd
	if cached, ok := m.inv.details[ad.ID]; ok {
		m.inv.detail.setDetail(cached)
		if imgCmd := m.inv.detail.fetchCurrentPreviewCmd(m.ctx, imageTargetAccountDetail); imgCmd != nil {
			cmds = append(cmds, imgCmd)
		}
	} else {
		m.inv.detail.loading = true
		cmds = append(cmds, m.loadDetailCmd(ad.ID))
		if imgCmd := m.inv.detail.fetchCurrentPreviewCmd(m.ctx, imageTargetAccountDetail); imgCmd != nil {
			cmds = append(cmds, imgCmd)
		}
	}
	if hint, ok := m.inv.priceHints[ad.ID]; ok {
		m.inv.detail.setPriceHint(hint)
	} else {
		cmds = append(cmds, m.loadPriceHintCmd(ad.ID))
	}
	if len(cmds) == 0 {
		return m, nil
	}
	return m, tea.Batch(cmds...)
}

func (m accountModel) openListingCreate() (accountModel, tea.Cmd) {
	if !m.hasWrite || m.inv.mutating {
		return m, nil
	}
	m.inv.err = ""
	m.inv.info = ""
	m.inv.editor = newListingEditorCreate(m.ctx, m.gateway, m.writeGw, invViewList, m.width, m.height)
	m.inv.viewMode = invViewEditor
	return m, m.inv.editor.initCmd()
}

func (m accountModel) openListingEdit() (accountModel, tea.Cmd) {
	if !m.hasWrite || m.inv.mutating {
		return m, nil
	}
	ad, ok := m.inv.selectedListing()
	if !ok || ad.ID <= 0 {
		return m, nil
	}
	var det *domain.ListingDetail
	if d, ok := m.inv.details[ad.ID]; ok {
		det = &d
	} else if m.inv.viewMode == invViewDetail && m.inv.detail.detail != nil && m.inv.detail.detail.ID == ad.ID {
		det = m.inv.detail.detail
	}
	retView := m.inv.viewMode
	if retView != invViewDetail {
		retView = invViewList
	}
	m.inv.err = ""
	m.inv.info = ""
	m.inv.editor = newListingEditorEdit(m.ctx, m.gateway, m.writeGw, ad, det, m.inv.state, retView, m.width, m.height)
	m.inv.viewMode = invViewEditor
	return m, m.inv.editor.initCmd()
}

func (m accountModel) updateEditor(msg tea.Msg) (accountModel, tea.Cmd) {
	var cmd tea.Cmd
	var outcome editorOutcome
	m.inv.editor, cmd, outcome = m.inv.editor.Update(msg)
	switch outcome.kind {
	case editorOutcomeClosed:
		m.inv.viewMode = m.inv.editor.returnView
		m.inv.info = "editor closed"
		return m, cmd
	case editorOutcomeSwitchTab:
		m.inv.viewMode = m.inv.editor.returnView
		m.inv.info = "editor closed"
		delta := outcome.tabDelta
		return m, func() tea.Msg { return switchTabMsg{delta: delta} }
	case editorOutcomeSaved:
		if outcome.savedID > 0 {
			delete(m.inv.details, outcome.savedID)
			delete(m.inv.priceHints, outcome.savedID)
		}
		m.inv.info = outcome.savedMsg
		m.inv.err = ""
		m.inv.viewMode = m.inv.editor.returnView
		cmds := []tea.Cmd{m.loadQuotasCmd(), m.loadInventoryCmd(m.inv.state, m.inv.page)}
		m.inv.loading = true
		if m.inv.viewMode == invViewDetail && outcome.savedID > 0 {
			m.inv.detail.loading = true
			cmds = append(cmds, m.loadDetailCmd(outcome.savedID))
		}
		return m, tea.Batch(cmds...)
	}
	return m, cmd
}

func (m accountModel) maybeTriggerInventoryAction(msg tea.KeyMsg) (accountModel, tea.Cmd, bool) {
	if !m.hasWrite || m.inv.mutating {
		return m, nil, false
	}
	spec, ok := m.inv.hasActionForState(msg.String())
	if !ok {
		return m, nil, false
	}
	ad, ok := m.inv.selectedListing()
	if !ok || ad.ID <= 0 {
		return m, nil, true
	}
	if spec.confirm {
		m.inv.err = ""
		m.inv.info = ""
		m.inv.confirm = &inventoryConfirm{
			action: spec.action,
			id:     ad.ID,
			prompt: m.inv.confirmPrompt(spec, ad),
			run:    spec.run,
		}
		return m, nil, true
	}
	m.inv.mutating = true
	m.inv.err = ""
	m.inv.info = fmt.Sprintf("running %s on #%d…", spec.action, ad.ID)
	return m, m.runMutationCmd(spec, ad.ID), true
}

func (m accountModel) activateFocused() (accountModel, tea.Cmd) {
	switch m.focus {
	case accFieldUsername:
		m.setFocus(accFieldPassword)
		return m, nil
	case accFieldPassword, accFieldLogin:
		return m.submitLogin()
	case accFieldRefresh:
		return m.refresh()
	case accFieldLogout:
		if m.status.Source == domain.AuthSourceEnvToken || m.status.Source == domain.AuthSourceEnvCreds || m.status.Source == domain.AuthSourceLegacy {
			m.info = "unset env vars to clear " + string(m.status.Source) + " (clearing auth.json if present)"
		}
		m.loading = true
		m.err = ""
		return m, m.logoutCmd()
	}
	return m, nil
}

func (m accountModel) submitLogin() (accountModel, tea.Cmd) {
	if !m.hasAuth {
		m.err = "gateway does not support authentication"
		return m, nil
	}
	u := strings.TrimSpace(m.username.Value())
	p := m.password.Value()
	if u == "" {
		m.err = "username or email is required"
		m.setFocus(accFieldUsername)
		return m, nil
	}
	if p == "" {
		m.err = "password is required"
		m.setFocus(accFieldPassword)
		return m, nil
	}
	m.loading = true
	m.err = ""
	m.info = "signing in…"
	return m, m.loginCmd(u, p)
}

func (m accountModel) refresh() (accountModel, tea.Cmd) {
	if !m.hasAuth {
		return m, nil
	}
	m.loading = true
	m.err = ""
	m.info = "verifying session…"
	if m.status.Authenticated && m.hasAcct {
		m.inv.loading = true
		return m, tea.Batch(m.loadStatusCmd(true), m.loadInventoryCmd(m.inv.state, m.inv.page), m.loadQuotasCmd())
	}
	return m, m.loadStatusCmd(true)
}

func (m *accountModel) syncFocusForState() {
	if m.status.Authenticated {
		if m.focus != accFieldRefresh && m.focus != accFieldLogout && (m.focus != accFieldInventory || !m.hasAcct) {
			m.setFocus(accFieldRefresh)
		} else {
			m.applyTextFocus()
		}
		return
	}
	if m.focus == accFieldRefresh || m.focus == accFieldLogout || m.focus == accFieldInventory {
		m.setFocus(accFieldUsername)
	} else {
		m.applyTextFocus()
	}
}

func (m *accountModel) focusNext() {
	if m.status.Authenticated {
		if m.focus == accFieldRefresh {
			m.setFocus(accFieldLogout)
		} else {
			m.setFocus(accFieldRefresh)
		}
		return
	}
	switch m.focus {
	case accFieldUsername:
		m.setFocus(accFieldPassword)
	case accFieldPassword:
		m.setFocus(accFieldLogin)
	default:
		m.setFocus(accFieldUsername)
	}
}

func (m *accountModel) focusPrev() {
	if m.status.Authenticated {
		m.focusNext()
		return
	}
	switch m.focus {
	case accFieldUsername:
		m.setFocus(accFieldLogin)
	case accFieldPassword:
		m.setFocus(accFieldUsername)
	default:
		m.setFocus(accFieldPassword)
	}
}

func (m *accountModel) setFocus(f accountField) {
	m.focus = f
	m.applyTextFocus()
}

func (m *accountModel) applyTextFocus() {
	m.username.Blur()
	m.password.Blur()
	if m.focus == accFieldUsername && !m.status.Authenticated {
		m.username.Focus() //nolint:errcheck
	}
	if m.focus == accFieldPassword && !m.status.Authenticated {
		m.password.Focus() //nolint:errcheck
	}
}

func (m accountModel) isTyping() bool {
	return !m.status.Authenticated && (m.focus == accFieldUsername || m.focus == accFieldPassword)
}

func (m accountModel) quittable() bool {
	if m.inv.viewMode == invViewDetail && m.inv.detail.lightboxOpen {
		return false
	}
	return !m.isTyping() && m.inv.confirm == nil && m.inv.modal == invModalNone && m.inv.viewMode != invViewEditor
}

func (m *accountModel) resizeDebounceCmd() tea.Cmd {
	if m.inv.viewMode == invViewDetail {
		return m.inv.detail.scheduleResizeDebounce(imageTargetAccountDetail)
	}
	return nil
}

func (m accountModel) capturesTab() bool {
	if !m.status.Authenticated {
		return false
	}
	if m.inv.modal == invModalImages && m.inv.imagesModal.uploadMode {
		return true
	}
	if m.inv.viewMode == invViewEditor && m.inv.editor.capturesTab() {
		return true
	}
	return false
}

func (m accountModel) hasUnsavedEditorChanges() bool {
	return m.status.Authenticated && m.inv.viewMode == invViewEditor && m.inv.editor.dirty
}

func (m accountModel) displayUsername() string {
	if m.status.Profile != nil && m.status.Profile.Username != "" {
		return m.status.Profile.Username
	}
	if m.status.Username != "" {
		return m.status.Username
	}
	return "account"
}

func (m accountModel) activeProfile() string {
	return strings.TrimSpace(m.status.ActiveProfile)
}

func (m accountModel) headerBadge() string {
	if m.status.Authenticated {
		label := "● @" + m.displayUsername()
		if p := m.activeProfile(); p != "" {
			label += " [" + p + "]"
		}
		return styleAccent.Render(label)
	}
	if m.status.Source != "" && m.status.Source != domain.AuthSourceNone && m.status.Error != "" {
		label := "● auth error"
		if p := m.activeProfile(); p != "" && p != "default" {
			label += " [" + p + "]"
		}
		return styleWarn.Render(label)
	}
	label := "○ guest"
	if p := m.activeProfile(); p != "" && p != "default" {
		label += " [" + p + "]"
	}
	return styleDim.Render(label)
}

func (m accountModel) hints() string {
	if m.isTyping() {
		return "↑/↓ field · enter submit · tab switch tab"
	}
	switch m.inv.modal {
	case invModalPrice:
		return "enter save price · esc cancel"
	case invModalDiscount:
		return "↑/↓ field · ←/→ days/action · enter submit · esc cancel"
	case invModalImages:
		return "↑/↓ select · enter set main · o open · e custom ID · esc close"
	}
	if m.inv.confirm != nil {
		return "y/enter confirm · n/esc cancel"
	}
	if m.status.Authenticated {
		if m.inv.viewMode == invViewEditor {
			return m.inv.editor.hints()
		}
		if m.inv.viewMode == invViewDetail {
			return "↑/↓ scroll · esc back · o open · m market · r reload · ? help"
		}
		if m.focus == accFieldInventory {
			base := "1-5 or ←/→ state · ↑/↓ select · enter detail · [/] page · o open · r reload"
			if m.hasWrite {
				if labels := m.inv.availableActionLabels(); len(labels) > 0 {
					base += " · " + strings.Join(labels, " · ")
				}
			} else {
				base += " · i images"
			}
			return base
		}
		if m.hasAcct {
			return "←/→ button · ↓ listings · enter activate · r refresh · ? help"
		}
		return "←/→ or ↑/↓ select · enter activate · r refresh · ? help"
	}
	return "↑/↓ move · enter sign in · r refresh · ? help"
}

func (m accountModel) statusText() string {
	if m.loading || m.inv.mutating {
		return styleAccent.Render("● contacting OLX.ba…")
	}
	if m.err != "" {
		return styleError.Render(truncateWidth(m.err, 90))
	}
	if m.inv.err != "" {
		return styleError.Render(truncateWidth(m.inv.err, 90))
	}
	if m.inv.info != "" {
		return styleDim.Render(truncateWidth(m.inv.info, 90))
	}
	if m.info != "" {
		return styleDim.Render(truncateWidth(m.info, 90))
	}
	return ""
}

func (m accountModel) help() [][2]string {
	groups := [][2]string{
		{"account", "↑/↓ move · enter sign in / activate · r refresh /me · ? help"},
	}
	if m.hasAcct && m.status.Authenticated {
		groups = append(groups,
			[2]string{"my listings", "1-5 or ←/→ state · ↑/↓ move · [/] page · enter detail · o open · r reload · esc buttons"},
		)
		if m.hasWrite {
			groups = append(groups,
				[2]string{"listing actions", "n new listing · E full edit · e edit price · c/% discount · i images (u/d/m) · m market hint · b bump · v hide/unhide · a publish · x finish · d delete"},
			)
		} else {
			groups = append(groups,
				[2]string{"listing tools", "i view images · m market price hint"},
			)
		}
	}
	return groups
}

func (m accountModel) View(width, height int) string {
	if !m.hasAuth {
		return panel("Account", styleDim.Render("Configured gateway does not support OLX.ba authentication."), width, height, true)
	}

	if m.status.Authenticated {
		if m.hasAcct {
			switch m.inv.modal {
			case invModalPrice:
				return m.inv.priceModal.View(width, height)
			case invModalDiscount:
				return m.inv.discountModal.View(width, height)
			case invModalImages:
				return m.inv.imagesModal.View(width, height, m.hasWrite)
			}
			if m.inv.viewMode == invViewEditor {
				return m.inv.editor.View(width, height)
			}
			if m.inv.viewMode == invViewDetail {
				return m.inv.detailPanelView(width, height, m.hasWrite)
			}
		}
		statusContent := m.statusView(width - 2)
		if !m.hasAcct {
			return panel("Account", statusContent, width, height, true)
		}
		statusH := lipgloss.Height(statusContent) + 2
		headerH := min(statusH, max(6, height-8))
		invH := max(height-headerH, 5)
		headerActive := m.focus != accFieldInventory
		headerPanel := panel("Account", statusContent, width, headerH, headerActive)
		invPanel := panel(fmt.Sprintf("My Listings · %s", m.inv.state), m.inv.listView(width, invH), width, invH, !headerActive)
		return lipgloss.JoinVertical(lipgloss.Left, headerPanel, invPanel)
	}

	statusContent := m.statusView(width - 2)
	statusH := lipgloss.Height(statusContent) + 2
	if statusH > height-4 {
		statusH = max(5, height/2)
	}

	formH := height - statusH
	if formH < 5 {
		formH = 5
	}
	statusPanel := panel("Session", statusContent, width, statusH, false)
	loginPanel := panel("Sign In", m.loginFormView(width-2), width, formH, true)
	return lipgloss.JoinVertical(lipgloss.Left, statusPanel, loginPanel)
}

func (m accountModel) statusView(width int) string {
	var rows []string
	stateBadge := styleDim.Render("○ Not signed in")
	if m.status.Authenticated {
		stateBadge = styleAccent.Render("● Signed in as @" + m.displayUsername())
	} else if m.status.Error != "" {
		stateBadge = styleWarn.Render("● Session needs attention")
	}
	rows = append(rows, stateBadge, "")

	if p := m.activeProfile(); p != "" {
		rows = append(rows, kvRow("Profile", p, width))
	}
	src := string(m.status.Source)
	if src == "" {
		src = string(domain.AuthSourceNone)
	}
	rows = append(rows, kvRow("Source", src, width))
	if m.status.ConfigPath != "" {
		rows = append(rows, kvRow("Token file", m.status.ConfigPath, width))
	}
	if m.status.SavedAt != nil {
		rows = append(rows, kvRow("Saved", m.status.SavedAt.UTC().Format(time.RFC3339), width))
	}

	if p := m.status.Profile; p != nil {
		rows = append(rows, "")
		if p.Type != "" {
			rows = append(rows, kvRow("Account", fmt.Sprintf("%s (ID %d)", p.Type, p.ID), width))
		}
		if name := strings.TrimSpace(p.FirstName + " " + p.LastName); name != "" {
			rows = append(rows, kvRow("Name", name, width))
		}
		if p.Email != "" {
			rows = append(rows, kvRow("Email", p.Email, width))
		}
		if p.Credit != nil {
			rows = append(rows, lipgloss.JoinHorizontal(lipgloss.Left,
				styleLabel.Render(fmt.Sprintf("%-12s", "OLX Credit")),
				stylePrice.Render(fmt.Sprintf("%.2f KM", *p.Credit)),
			))
		}
		var verified []string
		if p.Verified != nil && *p.Verified {
			verified = append(verified, "account")
		}
		if p.PhoneVerified != nil && *p.PhoneVerified {
			verified = append(verified, "phone")
		}
		if p.EmailVerified != nil && *p.EmailVerified {
			verified = append(verified, "email")
		}
		if len(verified) > 0 {
			rows = append(rows, kvRow("Verified", strings.Join(verified, ", "), width))
		}
	}
	if q := m.inv.quotaSummary(); m.status.Authenticated && q != "" {
		rows = append(rows, kvRow("Quotas", q, width))
	}

	if m.status.Authenticated {
		rows = append(rows, "", m.authedButtonsRow())
	}
	if m.err != "" {
		rows = append(rows, "", styleError.Render(truncateWidth("Error: "+m.err, width)))
	}
	return lipgloss.JoinVertical(lipgloss.Left, rows...)
}

func (m accountModel) authedButtonsRow() string {
	refreshBtn := buttonPlain.Render("Refresh")
	if m.focus == accFieldRefresh {
		refreshBtn = buttonFocus.Render("Refresh")
	}
	logoutBtn := buttonPlain.Render("Logout")
	if m.focus == accFieldLogout {
		logoutBtn = buttonFocus.Render("Logout")
	}
	return lipgloss.JoinHorizontal(lipgloss.Left, refreshBtn, "  ", logoutBtn)
}

func (m accountModel) loginFormView(width int) string {
	m.username.Width = max(width-16, 16)
	m.password.Width = max(width-16, 16)

	loginBtn := buttonPlain.Render("Login")
	if m.focus == accFieldLogin {
		loginBtn = buttonFocus.Render("Login")
	}

	tokenHint := "Token is stored in auth.json (0600). Raw passwords are never saved."
	if p := m.activeProfile(); p != "" && p != "default" {
		tokenHint = fmt.Sprintf("Token is stored in profiles/%s.json (0600). Raw passwords are never saved.", p)
	}
	rows := []string{
		lipgloss.JoinHorizontal(lipgloss.Left, m.accLabel("Username", accFieldUsername), " ", m.username.View()),
		lipgloss.JoinHorizontal(lipgloss.Left, m.accLabel("Password", accFieldPassword), " ", m.password.View()),
		"",
		loginBtn,
		"",
		styleDim.Render(truncateWidth(tokenHint, width)),
	}
	return lipgloss.JoinVertical(lipgloss.Left, rows...)
}

func (m accountModel) accLabel(label string, f accountField) string {
	if m.focus == f {
		return styleAccent.Render(fmt.Sprintf("%-10s", label))
	}
	return styleLabel.Render(fmt.Sprintf("%-10s", label))
}

func kvRow(label, value string, width int) string {
	lbl := styleLabel.Render(fmt.Sprintf("%-12s", label))
	val := styleValue.Render(truncateWidth(value, max(10, width-14)))
	return lipgloss.JoinHorizontal(lipgloss.Left, lbl, val)
}
