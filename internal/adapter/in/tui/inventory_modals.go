package tui

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/mustafaGlobal/pik-mcp/internal/core/domain"
)

type invModalKind int

const (
	invModalNone invModalKind = iota
	invModalPrice
	invModalDiscount
	invModalImages
)

var discountDayOptions = []int{3, 7, 30}

type priceEditModal struct {
	ad         domain.Ad
	isDraft    bool
	priceInput textinput.Model
	marketHint *domain.PriceSuggestion
	err        string
}

func newPriceEditModal(ad domain.Ad, detail *domain.ListingDetail, state domain.ListingState, hint *domain.PriceSuggestion) priceEditModal {
	in := textinput.New()
	in.Placeholder = "new price in KM (e.g. 12500)"
	in.CharLimit = 16
	in.Width = 28
	styleInput(&in)
	if ad.Price > 0 {
		in.SetValue(trimNumber(ad.Price))
	}
	in.Focus() //nolint:errcheck

	isDraft := state == domain.ListingStateInactive ||
		strings.EqualFold(ad.Status, "inactive") ||
		strings.EqualFold(ad.Status, "draft")
	if detail != nil && (strings.EqualFold(detail.Status, "inactive") || strings.EqualFold(detail.Status, "draft")) {
		isDraft = true
	}

	return priceEditModal{
		ad:         ad,
		isDraft:    isDraft,
		priceInput: in,
		marketHint: hint,
	}
}

func (p priceEditModal) View(width, height int) string {
	innerW := max(width-4, 24)
	var rows []string
	rows = append(rows, styleTitle.Render(truncateWidth(fmt.Sprintf("Edit Price · #%d", p.ad.ID), innerW)))
	rows = append(rows, styleDim.Render(truncateWidth(p.ad.Title, innerW)))
	if p.ad.Price > 0 {
		rows = append(rows, styleValue.Render("Current: "+domain.FormatMoney(p.ad.Price, domain.CurrencyKM)))
	}
	if h := p.marketHint; h != nil && h.SampleSize > 0 && h.Stats != nil {
		var rec string
		if h.FastSalePriceKM != nil && h.CompetitivePriceKM != nil {
			rec = fmt.Sprintf(" · fast %s · comp %s",
				domain.FormatMoney(*h.FastSalePriceKM, domain.CurrencyKM),
				domain.FormatMoney(*h.CompetitivePriceKM, domain.CurrencyKM))
		}
		rows = append(rows, styleAccent.Render(truncateWidth(
			fmt.Sprintf("Market median: %s (%d peers)%s", domain.FormatMoney(h.Stats.Median, domain.CurrencyKM), h.SampleSize, rec),
			innerW)))
	}
	if p.isDraft {
		rows = append(rows, "")
		for _, line := range wrapPlain("WARNING: "+domain.DraftAutoPublishWarning, innerW) {
			rows = append(rows, styleWarn.Bold(true).Render(line))
		}
	}
	rows = append(rows, "")
	rows = append(rows, lipgloss.JoinHorizontal(lipgloss.Left, styleAccent.Render("New Price (KM): "), p.priceInput.View()))
	if p.err != "" {
		rows = append(rows, "", styleError.Render(truncateWidth(p.err, innerW)))
	}
	rows = append(rows, "", styleDim.Render("enter save · esc cancel"))
	return panel("Quick Price Update", lipgloss.JoinVertical(lipgloss.Left, rows...), width, height, true)
}

type discountEditModal struct {
	ad         domain.Ad
	detail     *domain.ListingDetail
	priceInput textinput.Model
	dayIndex   int
	focus      int // 0=price, 1=days, 2=apply, 3=end
	err        string
}

func newDiscountEditModal(ad domain.Ad, detail *domain.ListingDetail) discountEditModal {
	in := textinput.New()
	in.Placeholder = "new final price in KM (not delta)"
	in.CharLimit = 16
	in.Width = 28
	styleInput(&in)
	in.Focus() //nolint:errcheck

	return discountEditModal{
		ad:         ad,
		detail:     detail,
		priceInput: in,
		dayIndex:   1, // default 7 days
		focus:      0,
	}
}

func (d *discountEditModal) applyFocus() {
	d.priceInput.Blur()
	if d.focus == 0 {
		d.priceInput.Focus() //nolint:errcheck
	}
}

func (d discountEditModal) selectedDays() int {
	if d.dayIndex < 0 || d.dayIndex >= len(discountDayOptions) {
		return 7
	}
	return discountDayOptions[d.dayIndex]
}

func (d discountEditModal) hasActiveDiscount() bool {
	if d.detail != nil && (d.detail.HasDiscount || d.detail.HasListingDiscount) {
		return true
	}
	return d.ad.HasDiscount
}

func (d discountEditModal) View(width, height int) string {
	innerW := max(width-4, 24)
	var rows []string
	rows = append(rows, styleTitle.Render(truncateWidth(fmt.Sprintf("Manage Discount · #%d", d.ad.ID), innerW)))
	rows = append(rows, styleDim.Render(truncateWidth(d.ad.Title, innerW)))
	if d.ad.Price > 0 {
		cur := "Current price: " + domain.FormatMoney(d.ad.Price, domain.CurrencyKM)
		if d.hasActiveDiscount() {
			if d.detail != nil && d.detail.RegularPrice != nil {
				cur += " (discount active; regular " + domain.FormatMoney(*d.detail.RegularPrice, domain.CurrencyKM) + ")"
			} else {
				cur += " (discount active)"
			}
		}
		rows = append(rows, styleValue.Render(truncateWidth(cur, innerW)))
	}
	rows = append(rows, "")

	lblPrice := styleLabel.Render("Final Price (KM): ")
	if d.focus == 0 {
		lblPrice = styleAccent.Render("Final Price (KM): ")
	}
	rows = append(rows, lipgloss.JoinHorizontal(lipgloss.Left, lblPrice, d.priceInput.View()))
	rows = append(rows, styleDim.Render("  Enter the new final discounted price in KM (not the discount delta)."))

	var dayPills []string
	for i, days := range discountDayOptions {
		lbl := fmt.Sprintf("%d days", days)
		if i == d.dayIndex {
			if d.focus == 1 {
				dayPills = append(dayPills, pillSelected.Render(lbl))
			} else {
				dayPills = append(dayPills, styleAccent.Padding(0, 1).Render(lbl))
			}
		} else {
			dayPills = append(dayPills, pillPlain.Render(lbl))
		}
	}
	lblDays := styleLabel.Render("Duration:         ")
	if d.focus == 1 {
		lblDays = styleAccent.Render("Duration:         ")
	}
	rows = append(rows, lipgloss.JoinHorizontal(lipgloss.Left, append([]string{lblDays}, dayPills...)...))

	rows = append(rows, "")
	applyBtn := buttonPlain.Render("Apply Discount")
	if d.focus == 2 {
		applyBtn = buttonFocus.Render("Apply Discount")
	}
	endBtn := buttonPlain.Render("End Discount")
	if d.focus == 3 {
		endBtn = buttonFocus.Render("End Discount")
	}
	rows = append(rows, lipgloss.JoinHorizontal(lipgloss.Left, applyBtn, "  ", endBtn))

	if d.err != "" {
		rows = append(rows, "", styleError.Render(truncateWidth(d.err, innerW)))
	}
	rows = append(rows, "", styleDim.Render("↑/↓ field · ←/→ cycle days/action · enter submit · esc cancel"))
	return panel("Listing Discount", lipgloss.JoinVertical(lipgloss.Left, rows...), width, height, true)
}

type imagesEditModal struct {
	ad              domain.Ad
	images          []string
	cursor          int
	loading         bool
	customMode      bool
	idInput         textinput.Model
	uploadMode      bool
	uploadInput     textinput.Model
	confirmDelete   bool
	deleteID        string
	err             string
	imgEngine       *imagePreviewEngine
	imgProto        ImageProtocol
	previewOpen     bool
	previewURL      string
	previewRendered string
	previewLoading  bool
	previewErr      string
}

func newImagesEditModal(ad domain.Ad, detail *domain.ListingDetail) imagesEditModal {
	imgs := append([]string(nil), ad.Images...)
	loading := true
	if detail != nil {
		imgs = append([]string(nil), detail.Images...)
		loading = false
	}
	if len(imgs) == 0 && ad.Image != "" {
		imgs = []string{ad.Image}
	}

	in := textinput.New()
	in.Placeholder = "image ID (e.g. 123456)"
	in.CharLimit = 128
	in.Width = 32
	styleInput(&in)

	up := textinput.New()
	up.Placeholder = "local image path or https:// URL (Tab autocompletes)"
	up.CharLimit = 512
	up.Width = 48
	styleInput(&up)

	proto := loadImagePreviewProtocol()
	return imagesEditModal{
		ad:          ad,
		images:      imgs,
		loading:     loading,
		idInput:     in,
		uploadInput: up,
		imgEngine:   defaultImagePreviewEngine(),
		imgProto:    proto,
		previewOpen: resolveInlineProtocol(proto) != ProtoOff,
	}
}

func (m *imagesEditModal) fetchSelectedPreviewCmd(ctx context.Context) tea.Cmd {
	proto := resolveInlineProtocol(m.imgProto)
	if proto == ProtoOff || !m.previewOpen {
		return nil
	}
	if m.cursor < 0 || m.cursor >= len(m.images) {
		return nil
	}
	u := m.images[m.cursor]
	if u == "" || (m.previewURL == u && (m.previewRendered != "" || m.previewLoading)) {
		return nil
	}
	const cols, rows = 34, 12
	m.previewURL = u
	m.previewErr = ""
	eng := m.imgEngine
	if eng == nil {
		eng = defaultImagePreviewEngine()
	}
	if cached, ok := eng.RenderCached(u, cols, rows, proto); ok {
		m.previewRendered = cached
		m.previewLoading = false
		return nil
	}
	m.previewLoading = true
	m.previewRendered = ""
	listingID := m.ad.ID
	idx := m.cursor
	return func() tea.Msg {
		rendered, err := eng.FetchAndRender(ctx, u, cols, rows, proto)
		if err != nil {
			return imagePreviewMsg{
				target:    imageTargetAccountModal,
				listingID: listingID,
				index:     idx,
				url:       u,
				cols:      cols,
				rows:      rows,
				err:       err.Error(),
			}
		}
		return imagePreviewMsg{
			target:    imageTargetAccountModal,
			listingID: listingID,
			index:     idx,
			url:       u,
			cols:      cols,
			rows:      rows,
			rendered:  rendered,
		}
	}
}

func (m *imagesEditModal) applyImagePreview(msg imagePreviewMsg) {
	if msg.listingID != m.ad.ID || msg.url != m.previewURL {
		return
	}
	m.previewLoading = false
	if msg.err != "" {
		m.previewErr = msg.err
		m.previewRendered = ""
		return
	}
	m.previewErr = ""
	m.previewRendered = msg.rendered
}

func (m *imagesEditModal) setDetail(d domain.ListingDetail) {
	m.loading = false
	if len(d.Images) > 0 {
		m.images = append([]string(nil), d.Images...)
	}
	if m.cursor >= len(m.images) {
		m.cursor = max(len(m.images)-1, 0)
	}
}

func (m imagesEditModal) selectedImageID() string {
	if m.customMode {
		return strings.TrimSpace(m.idInput.Value())
	}
	if m.cursor < 0 || m.cursor >= len(m.images) {
		return ""
	}
	return extractImageID(m.images[m.cursor])
}

func extractImageID(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if strings.Contains(s, "://") {
		if u, err := url.Parse(s); err == nil {
			base := path.Base(u.Path)
			if base != "" && base != "/" && base != "." {
				s = base
			}
		}
	} else if strings.Contains(s, "/") {
		base := path.Base(s)
		if base != "" && base != "/" && base != "." {
			s = base
		}
	}
	if dot := strings.LastIndexByte(s, '.'); dot > 0 {
		s = s[:dot]
	}
	return s
}

func (m imagesEditModal) View(width, height int, hasWrite bool) string {
	innerW := max(width-4, 24)
	var rows []string
	rows = append(rows, styleTitle.Render(truncateWidth(fmt.Sprintf("Images · #%d (%d)", m.ad.ID, len(m.images)), innerW)))
	rows = append(rows, styleDim.Render(truncateWidth(m.ad.Title, innerW)))
	rows = append(rows, "")

	showPreview := width >= 90 && m.previewOpen && resolveInlineProtocol(m.imgProto) != ProtoOff && len(m.images) > 0
	listW := innerW
	previewBoxW := 0
	if showPreview {
		previewBoxW = min(max(innerW*38/100, 30), 42)
		listW = max(innerW-previewBoxW-2, 24)
	}

	var listRows []string
	if m.loading && len(m.images) == 0 {
		listRows = append(listRows, styleDim.Render("loading listing images…"))
	} else if len(m.images) == 0 {
		listRows = append(listRows, styleDim.Render("No images attached to this listing."))
	} else {
		maxRows := max(height-11, 4)
		start := 0
		if m.cursor >= maxRows {
			start = m.cursor - maxRows + 1
		}
		end := min(start+maxRows, len(m.images))
		for i := start; i < end; i++ {
			prefix := "  "
			if i == m.cursor {
				prefix = "> "
			}
			tag := "      "
			if i == 0 {
				tag = "[MAIN]"
			}
			imgID := extractImageID(m.images[i])
			line := fmt.Sprintf("%s[%d] %s %s  (id:%s)", prefix, i+1, tag, m.images[i], imgID)
			if i == m.cursor {
				listRows = append(listRows, rowSelected.Render(truncateWidth(line, listW)))
			} else {
				listRows = append(listRows, truncateWidth(line, listW))
			}
		}
	}

	if showPreview {
		leftCol := lipgloss.NewStyle().Width(listW).Render(strings.Join(listRows, "\n"))
		var previewBody string
		switch {
		case m.previewLoading:
			previewBody = renderPreviewPlaceholder("[Loading photo…]", max(previewBoxW-4, 16), 10)
		case m.previewErr != "":
			previewBody = renderPreviewPlaceholder("[Image unavailable]", max(previewBoxW-4, 16), 10)
		case m.previewRendered != "":
			previewBody = m.previewRendered
		default:
			previewBody = renderPreviewPlaceholder("[Loading photo…]", max(previewBoxW-4, 16), 10)
		}
		cardTitle := fmt.Sprintf("Photo %d / %d", m.cursor+1, len(m.images))
		cardH := min(max(lipgloss.Height(previewBody)+2, 6), max(height-9, 8))
		rightCol := panel(cardTitle, previewBody, previewBoxW, cardH, false)
		rows = append(rows, lipgloss.JoinHorizontal(lipgloss.Top, leftCol, "  ", rightCol))
	} else {
		rows = append(rows, listRows...)
	}

	if m.customMode {
		rows = append(rows, "", lipgloss.JoinHorizontal(lipgloss.Left, styleAccent.Render("Custom Image ID: "), m.idInput.View()))
	}
	if m.uploadMode {
		m.uploadInput.Width = max(innerW-18, 20)
		rows = append(rows, "", lipgloss.JoinHorizontal(lipgloss.Left, styleAccent.Render("Upload path/URL: "), m.uploadInput.View()))
	}
	if m.confirmDelete {
		rows = append(rows, "", styleWarn.Bold(true).Render(truncateWidth(
			fmt.Sprintf("Delete image %s from #%d? This cannot be undone. [y/N]", m.deleteID, m.ad.ID), innerW)))
	}
	if m.err != "" {
		rows = append(rows, "", styleError.Render(truncateWidth(m.err, innerW)))
	}

	hint := "↑/↓ select · o open · esc close"
	if m.confirmDelete {
		hint = "y/enter delete · n/esc cancel"
	} else if m.uploadMode {
		hint = "tab autocomplete path · enter upload · esc cancel"
	} else if m.customMode {
		hint = "enter set main · esc cancel"
	} else if hasWrite {
		hint = "↑/↓ select · m/enter set main · u upload · d delete · o open · e custom ID · esc close"
	}
	rows = append(rows, "", styleDim.Render(truncateWidth(hint, innerW)))
	return panel("Listing Images", lipgloss.JoinVertical(lipgloss.Left, rows...), width, height, true)
}

func (m accountModel) openPriceEditModal() (accountModel, tea.Cmd) {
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
	var hint *domain.PriceSuggestion
	if h, ok := m.inv.priceHints[ad.ID]; ok {
		hint = &h
	} else if m.inv.viewMode == invViewDetail && m.inv.detail.priceHint != nil {
		hint = m.inv.detail.priceHint
	}
	m.inv.err = ""
	m.inv.info = ""
	m.inv.modal = invModalPrice
	m.inv.priceModal = newPriceEditModal(ad, det, m.inv.state, hint)
	return m, nil
}

func (m accountModel) openDiscountModal() (accountModel, tea.Cmd) {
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
	m.inv.err = ""
	m.inv.info = ""
	m.inv.modal = invModalDiscount
	m.inv.discountModal = newDiscountEditModal(ad, det)
	return m, nil
}

func (m accountModel) openImagesModal() (accountModel, tea.Cmd) {
	if m.inv.mutating {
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
	m.inv.err = ""
	m.inv.info = ""
	m.inv.modal = invModalImages
	m.inv.imagesModal = newImagesEditModal(ad, det)
	previewCmd := m.inv.imagesModal.fetchSelectedPreviewCmd(m.ctx)
	if det == nil {
		if previewCmd != nil {
			return m, tea.Batch(m.loadDetailCmd(ad.ID), previewCmd)
		}
		return m, m.loadDetailCmd(ad.ID)
	}
	return m, previewCmd
}

func (m accountModel) updateModalKey(msg tea.KeyMsg) (accountModel, tea.Cmd) {
	switch m.inv.modal {
	case invModalPrice:
		return m.updatePriceModalKey(msg)
	case invModalDiscount:
		return m.updateDiscountModalKey(msg)
	case invModalImages:
		return m.updateImagesModalKey(msg)
	}
	m.inv.modal = invModalNone
	return m, nil
}

func (m accountModel) updatePriceModalKey(msg tea.KeyMsg) (accountModel, tea.Cmd) {
	switch {
	case key.Matches(msg, keys.back):
		m.inv.modal = invModalNone
		m.inv.info = "cancelled price edit"
		return m, nil
	case key.Matches(msg, keys.enter):
		raw := strings.TrimSpace(strings.ReplaceAll(m.inv.priceModal.priceInput.Value(), ",", "."))
		val, err := strconv.ParseFloat(raw, 64)
		if err != nil || val < 0 {
			m.inv.priceModal.err = "enter a valid non-negative price in KM"
			return m, nil
		}
		id := m.inv.priceModal.ad.ID
		m.inv.modal = invModalNone
		m.inv.mutating = true
		m.inv.err = ""
		m.inv.info = fmt.Sprintf("updating price on #%d to %.2f KM…", id, val)
		return m, func() tea.Msg {
			p := val
			res, err := m.writeGw.UpdateListing(m.ctx, id, domain.ListingWriteInput{Price: &p})
			if err != nil {
				return accountMutationMsg{action: "price", id: id, err: err.Error()}
			}
			return accountMutationMsg{action: "price", id: id, res: res}
		}
	}
	var cmd tea.Cmd
	m.inv.priceModal.priceInput, cmd = m.inv.priceModal.priceInput.Update(msg)
	m.inv.priceModal.err = ""
	return m, cmd
}

func (m accountModel) updateDiscountModalKey(msg tea.KeyMsg) (accountModel, tea.Cmd) {
	dm := &m.inv.discountModal
	switch {
	case key.Matches(msg, keys.back):
		m.inv.modal = invModalNone
		m.inv.info = "cancelled discount edit"
		return m, nil
	case msg.Type == tea.KeyUp || (dm.focus != 0 && key.Matches(msg, keys.up)):
		switch dm.focus {
		case 0:
			dm.focus = 2
		case 1:
			dm.focus = 0
		default:
			dm.focus = 1
		}
		dm.applyFocus()
		return m, nil
	case msg.Type == tea.KeyDown || (dm.focus != 0 && key.Matches(msg, keys.down)):
		switch dm.focus {
		case 0:
			dm.focus = 1
		case 1:
			dm.focus = 2
		default:
			dm.focus = 0
		}
		dm.applyFocus()
		return m, nil
	case dm.focus == 1 && (key.Matches(msg, keys.left) || key.Matches(msg, keys.right) || key.Matches(msg, keys.toggle)):
		if key.Matches(msg, keys.left) {
			dm.dayIndex = (dm.dayIndex + len(discountDayOptions) - 1) % len(discountDayOptions)
		} else {
			dm.dayIndex = (dm.dayIndex + 1) % len(discountDayOptions)
		}
		return m, nil
	case (dm.focus == 2 || dm.focus == 3) && (key.Matches(msg, keys.left) || key.Matches(msg, keys.right)):
		if dm.focus == 2 {
			dm.focus = 3
		} else {
			dm.focus = 2
		}
		return m, nil
	case key.Matches(msg, keys.enter):
		id := dm.ad.ID
		if dm.focus == 3 {
			m.inv.modal = invModalNone
			m.inv.mutating = true
			m.inv.err = ""
			m.inv.info = fmt.Sprintf("ending discount on #%d…", id)
			return m, func() tea.Msg {
				res, err := m.writeGw.FinishDiscount(m.ctx, id)
				if err != nil {
					return accountMutationMsg{action: "discount_finish", id: id, err: err.Error()}
				}
				return accountMutationMsg{action: "discount_finish", id: id, res: res}
			}
		}
		raw := strings.TrimSpace(strings.ReplaceAll(dm.priceInput.Value(), ",", "."))
		val, err := strconv.ParseFloat(raw, 64)
		if err != nil {
			dm.err = "enter a valid discounted final price in KM"
			return m, nil
		}
		dReq := domain.DiscountRequest{Price: val, Days: dm.selectedDays()}
		if vErr := dReq.Validate(); vErr != nil {
			dm.err = vErr.Error()
			return m, nil
		}
		m.inv.modal = invModalNone
		m.inv.mutating = true
		m.inv.err = ""
		m.inv.info = fmt.Sprintf("setting discount on #%d (%.2f KM / %d days)…", id, dReq.Price, dReq.Days)
		return m, func() tea.Msg {
			res, err := m.writeGw.SetDiscount(m.ctx, id, dReq)
			if err != nil {
				return accountMutationMsg{action: "discount", id: id, err: err.Error()}
			}
			return accountMutationMsg{action: "discount", id: id, res: res}
		}
	}

	if dm.focus == 0 {
		var cmd tea.Cmd
		dm.priceInput, cmd = dm.priceInput.Update(msg)
		dm.err = ""
		return m, cmd
	}
	return m, nil
}

func (m accountModel) updateImagesModalKey(msg tea.KeyMsg) (accountModel, tea.Cmd) {
	im := &m.inv.imagesModal
	if im.confirmDelete {
		switch strings.ToLower(msg.String()) {
		case "y", "enter":
			id := im.ad.ID
			imgID := im.deleteID
			im.confirmDelete = false
			im.deleteID = ""
			m.inv.modal = invModalNone
			m.inv.mutating = true
			m.inv.err = ""
			m.inv.info = fmt.Sprintf("deleting image %s on #%d…", imgID, id)
			return m, func() tea.Msg {
				res, err := m.writeGw.DeleteListingImage(m.ctx, id, imgID)
				if err != nil {
					return accountMutationMsg{action: "image_delete", id: id, err: err.Error()}
				}
				return accountMutationMsg{action: "image_delete", id: id, res: res}
			}
		default:
			im.confirmDelete = false
			im.deleteID = ""
			im.err = ""
			return m, nil
		}
	}
	if im.uploadMode {
		switch {
		case key.Matches(msg, keys.back):
			im.uploadMode = false
			im.uploadInput.Blur()
			im.err = ""
			return m, nil
		case msg.Type == tea.KeyTab:
			if completed, ok := autocompleteLocalPath(im.uploadInput.Value()); ok {
				im.uploadInput.SetValue(completed)
				im.uploadInput.CursorEnd()
			}
			return m, nil
		case key.Matches(msg, keys.enter):
			src, err := validateImageSource(im.uploadInput.Value())
			if err != nil {
				im.err = err.Error()
				return m, nil
			}
			id := im.ad.ID
			im.uploadMode = false
			im.uploadInput.Blur()
			im.uploadInput.SetValue("")
			m.inv.modal = invModalNone
			m.inv.mutating = true
			m.inv.err = ""
			m.inv.info = fmt.Sprintf("uploading image to #%d…", id)
			return m, func() tea.Msg {
				res, err := m.writeGw.UploadListingImages(m.ctx, id, []string{src})
				if err != nil {
					return accountMutationMsg{action: "image_upload", id: id, err: err.Error()}
				}
				msgText := strings.TrimSpace(res.Message)
				if msgText == "" {
					msgText = fmt.Sprintf("uploaded %d image(s) to #%d", max(res.Uploaded, 1), id)
				}
				return accountMutationMsg{
					action: "image_upload",
					id:     id,
					res:    domain.ListingMutationResult{ID: id, Message: msgText},
				}
			}
		}
		var cmd tea.Cmd
		im.uploadInput, cmd = im.uploadInput.Update(msg)
		im.err = ""
		return m, cmd
	}
	if im.customMode {
		switch {
		case key.Matches(msg, keys.back):
			im.customMode = false
			im.idInput.Blur()
			im.err = ""
			return m, nil
		case key.Matches(msg, keys.enter):
			return m.promoteSelectedImage()
		}
		var cmd tea.Cmd
		im.idInput, cmd = im.idInput.Update(msg)
		im.err = ""
		return m, cmd
	}

	switch {
	case key.Matches(msg, keys.back):
		m.inv.modal = invModalNone
		return m, nil
	case key.Matches(msg, keys.up):
		if im.cursor > 0 {
			im.cursor--
			return m, im.fetchSelectedPreviewCmd(m.ctx)
		}
		return m, nil
	case key.Matches(msg, keys.down):
		if im.cursor+1 < len(im.images) {
			im.cursor++
			return m, im.fetchSelectedPreviewCmd(m.ctx)
		}
		return m, nil
	case msg.String() == "p":
		if resolveInlineProtocol(im.imgProto) != ProtoOff {
			im.previewOpen = !im.previewOpen
			if im.previewOpen {
				return m, im.fetchSelectedPreviewCmd(m.ctx)
			}
		}
		return m, nil
	case key.Matches(msg, keys.open):
		if im.cursor >= 0 && im.cursor < len(im.images) {
			if err := openURL(im.images[im.cursor]); err != nil {
				im.err = "open: " + err.Error()
			}
		}
		return m, nil
	case msg.String() == "u" && m.hasWrite:
		im.uploadMode = true
		im.uploadInput.SetValue("")
		im.uploadInput.Focus() //nolint:errcheck
		im.err = ""
		return m, nil
	case msg.String() == "d" && m.hasWrite:
		imgID := im.selectedImageID()
		if imgID == "" {
			im.err = "select an image to delete"
			return m, nil
		}
		im.confirmDelete = true
		im.deleteID = imgID
		im.err = ""
		return m, nil
	case msg.String() == "e" && m.hasWrite:
		im.customMode = true
		im.idInput.SetValue(im.selectedImageID())
		im.idInput.Focus() //nolint:errcheck
		im.err = ""
		return m, nil
	case (key.Matches(msg, keys.enter) || msg.String() == "m") && m.hasWrite:
		return m.promoteSelectedImage()
	}
	return m, nil
}

func (m accountModel) promoteSelectedImage() (accountModel, tea.Cmd) {
	im := &m.inv.imagesModal
	imgID := im.selectedImageID()
	if imgID == "" {
		im.err = "select an image or enter an image ID"
		return m, nil
	}
	id := im.ad.ID
	m.inv.modal = invModalNone
	m.inv.mutating = true
	m.inv.err = ""
	m.inv.info = fmt.Sprintf("promoting image %s on #%d…", imgID, id)
	return m, func() tea.Msg {
		res, err := m.writeGw.SetMainListingImage(m.ctx, id, imgID)
		if err != nil {
			return accountMutationMsg{action: "image_main", id: id, err: err.Error()}
		}
		return accountMutationMsg{action: "image_main", id: id, res: res}
	}
}

const maxTUIImageBytes = 15 * 1024 * 1024 // matches OLX.ba 15 MB per-image limit

var allowedTUIImageExts = map[string]bool{
	".jpg":  true,
	".jpeg": true,
	".png":  true,
	".webp": true,
	".avif": true,
	".heic": true,
	".heif": true,
}

// validateImageSource validates a local file path (existence, non-dir, <=15 MB,
// supported extension) or HTTP/HTTPS image URL before staging or uploading.
func validateImageSource(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", fmt.Errorf("enter a local file path or http(s):// image URL")
	}
	lower := strings.ToLower(trimmed)
	if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") {
		u, err := url.Parse(trimmed)
		if err != nil || u.Host == "" {
			return "", fmt.Errorf("invalid image URL %q", trimmed)
		}
		return trimmed, nil
	}

	expanded := expandUserPath(trimmed)
	info, err := os.Stat(expanded)
	if err != nil {
		return "", fmt.Errorf("file not found: %s", trimmed)
	}
	if info.IsDir() {
		return "", fmt.Errorf("path %q is a directory, not an image file", trimmed)
	}
	if info.Size() == 0 {
		return "", fmt.Errorf("image file %q is empty", trimmed)
	}
	if info.Size() > maxTUIImageBytes {
		return "", fmt.Errorf("image %q is %.1f MB (exceeds 15 MB OLX limit)", filepath.Base(expanded), float64(info.Size())/(1024*1024))
	}
	ext := strings.ToLower(filepath.Ext(expanded))
	if !allowedTUIImageExts[ext] {
		return "", fmt.Errorf("unsupported image extension %q (use jpg, png, webp, avif, or heic)", ext)
	}
	return expanded, nil
}

func expandUserPath(p string) string {
	if p == "~" || strings.HasPrefix(p, "~/") {
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			if p == "~" {
				return home
			}
			return filepath.Join(home, p[2:])
		}
	}
	return p
}

// autocompleteLocalPath completes a partial local filesystem path for image inputs.
func autocompleteLocalPath(raw string) (string, bool) {
	trimmed := strings.TrimSpace(raw)
	lower := strings.ToLower(trimmed)
	if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") {
		return "", false
	}
	expanded := expandUserPath(trimmed)
	if expanded == "" {
		expanded = "."
	}
	dir, prefix := filepath.Split(expanded)
	searchDir := dir
	if searchDir == "" {
		searchDir = "."
	}
	entries, err := os.ReadDir(searchDir)
	if err != nil {
		return "", false
	}
	var matches []string
	for _, e := range entries {
		name := e.Name()
		if prefix != "" && !strings.HasPrefix(name, prefix) {
			continue
		}
		if e.IsDir() {
			matches = append(matches, filepath.Join(dir, name)+string(os.PathSeparator))
			continue
		}
		if allowedTUIImageExts[strings.ToLower(filepath.Ext(name))] {
			matches = append(matches, filepath.Join(dir, name))
		}
	}
	if len(matches) == 0 {
		return "", false
	}
	sort.Strings(matches)
	if len(matches) == 1 {
		return matches[0], true
	}
	// Longest common prefix across matches.
	common := matches[0]
	for _, m := range matches[1:] {
		for !strings.HasPrefix(m, common) && len(common) > 0 {
			common = common[:len(common)-1]
		}
	}
	if len(common) > len(expanded) {
		return common, true
	}
	return matches[0], true
}
