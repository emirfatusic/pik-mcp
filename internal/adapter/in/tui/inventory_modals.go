package tui

import (
	"fmt"
	"net/url"
	"path"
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
	ad         domain.Ad
	images     []string
	cursor     int
	loading    bool
	customMode bool
	idInput    textinput.Model
	err        string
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

	return imagesEditModal{
		ad:      ad,
		images:  imgs,
		loading: loading,
		idInput: in,
	}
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

	if m.loading && len(m.images) == 0 {
		rows = append(rows, styleDim.Render("loading listing images…"))
	} else if len(m.images) == 0 {
		rows = append(rows, styleDim.Render("No images attached to this listing."))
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
				rows = append(rows, rowSelected.Render(truncateWidth(line, innerW)))
			} else {
				rows = append(rows, truncateWidth(line, innerW))
			}
		}
	}

	if m.customMode {
		rows = append(rows, "", lipgloss.JoinHorizontal(lipgloss.Left, styleAccent.Render("Custom Image ID: "), m.idInput.View()))
	}
	if m.err != "" {
		rows = append(rows, "", styleError.Render(truncateWidth(m.err, innerW)))
	}

	hint := "↑/↓ select · o open · esc close"
	if hasWrite {
		hint = "↑/↓ select · enter set main · o open · e custom ID · esc close"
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
	if det == nil {
		return m, m.loadDetailCmd(ad.ID)
	}
	return m, nil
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
		}
		return m, nil
	case key.Matches(msg, keys.down):
		if im.cursor+1 < len(im.images) {
			im.cursor++
		}
		return m, nil
	case key.Matches(msg, keys.open):
		if im.cursor >= 0 && im.cursor < len(im.images) {
			if err := openURL(im.images[im.cursor]); err != nil {
				im.err = "open: " + err.Error()
			}
		}
		return m, nil
	case msg.String() == "e" && m.hasWrite:
		im.customMode = true
		im.idInput.SetValue(im.selectedImageID())
		im.idInput.Focus() //nolint:errcheck
		im.err = ""
		return m, nil
	case key.Matches(msg, keys.enter) && m.hasWrite:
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
