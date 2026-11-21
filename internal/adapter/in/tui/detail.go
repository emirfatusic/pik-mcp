package tui

import (
	"context"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/key"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/mustafaGlobal/pik-mcp/internal/core/domain"
	"github.com/mustafaGlobal/pik-mcp/internal/core/service"
)

// detailModel is the single-ad detail view. It starts with the search card,
// then swaps in the full listing once the async fetch finishes. Content is
// rendered as plain lines and scrolled inside the panel, so long descriptions
// and attribute lists stay readable.
type detailModel struct {
	ad      domain.Ad
	detail  *domain.ListingDetail
	loading bool
	err     string

	priceHint    *domain.PriceSuggestion
	priceLoading bool
	priceErr     string

	priceHistory *domain.ListingPriceHistory

	imgEngine        *imagePreviewEngine
	imgProto         ImageProtocol
	previewOpen      bool
	previewIndex     int
	previewURL       string
	previewRendered  string
	previewLoading   bool
	previewErr       string
	previewCols      int
	previewRows      int
	lightboxOpen     bool
	lightboxRendered string
	lightboxLoading  bool
	lightboxErr      string
	lightboxProto    ImageProtocol
	resizeSeq        int

	width  int
	height int
	offset int
}

func newDetail(ad domain.Ad, width, height int) detailModel {
	proto := loadImagePreviewProtocol()
	m := detailModel{
		ad:          ad,
		width:       max(width, 1),
		height:      max(height, 1),
		imgEngine:   defaultImagePreviewEngine(),
		imgProto:    proto,
		previewOpen: resolveInlineProtocol(proto) != ProtoOff,
	}
	if ad.ID > 0 {
		if hs, err := service.DefaultWatchHistoryStore(); err == nil {
			if h, err := hs.QueryListing(ad.ID, nil); err == nil && len(h.Points) >= 2 {
				m.priceHistory = &h
			}
		}
	}
	return m
}

func (m detailModel) imageEngine() *imagePreviewEngine {
	if m.imgEngine != nil {
		return m.imgEngine
	}
	return defaultImagePreviewEngine()
}

func (m detailModel) images() []string {
	if m.detail != nil && len(m.detail.Images) > 0 {
		return m.detail.Images
	}
	if len(m.ad.Images) > 0 {
		return m.ad.Images
	}
	if m.ad.Image != "" {
		return []string{m.ad.Image}
	}
	return nil
}

func (m detailModel) currentImageURL() string {
	imgs := m.images()
	if len(imgs) == 0 {
		return ""
	}
	idx := m.previewIndex
	if idx < 0 || idx >= len(imgs) {
		idx = 0
	}
	return imgs[idx]
}

func (m detailModel) inlinePreviewEnabled() bool {
	return m.previewOpen && resolveInlineProtocol(m.imgProto) != ProtoOff && len(m.images()) > 0
}

func (m detailModel) sideBySidePreview() bool {
	return m.width >= 100 && m.inlinePreviewEnabled()
}

func (m detailModel) sidePreviewBoxWidth() int {
	return min(max(m.width*38/100, 34), 52)
}

func (m detailModel) inlinePreviewSize() (cols, rows int) {
	if m.width >= 100 {
		boxW := m.sidePreviewBoxWidth()
		return max(boxW-4, 16), min(max(m.height-6, 8), 24)
	}
	return min(max(m.width-6, 16), 44), min(max(m.height/3, 6), 14)
}

func (m detailModel) lightboxPreviewSize() (cols, rows int) {
	return max(m.width-4, 20), max(m.height-5, 10)
}

func (m *detailModel) fetchCurrentPreviewCmd(ctx context.Context, target imagePreviewTarget) tea.Cmd {
	proto := resolveInlineProtocol(m.imgProto)
	if proto == ProtoOff || !m.previewOpen {
		return nil
	}
	imgs := m.images()
	if len(imgs) == 0 {
		return nil
	}
	if m.previewIndex < 0 || m.previewIndex >= len(imgs) {
		m.previewIndex = 0
	}
	url := imgs[m.previewIndex]
	cols, rows := m.inlinePreviewSize()
	if m.previewURL == url && m.previewCols == cols && m.previewRows == rows && (m.previewRendered != "" || m.previewLoading) {
		return nil
	}
	m.previewURL = url
	m.previewCols = cols
	m.previewRows = rows
	m.previewErr = ""
	if cached, ok := m.imageEngine().RenderCached(url, cols, rows, proto); ok {
		m.previewRendered = cached
		m.previewLoading = false
		return nil
	}
	m.previewLoading = true
	m.previewRendered = ""
	listingID := m.ad.ID
	idx := m.previewIndex
	eng := m.imageEngine()
	return func() tea.Msg {
		rendered, err := eng.FetchAndRender(ctx, url, cols, rows, proto)
		if err != nil {
			return imagePreviewMsg{
				target:    target,
				listingID: listingID,
				index:     idx,
				url:       url,
				cols:      cols,
				rows:      rows,
				err:       err.Error(),
			}
		}
		return imagePreviewMsg{
			target:    target,
			listingID: listingID,
			index:     idx,
			url:       url,
			cols:      cols,
			rows:      rows,
			rendered:  rendered,
		}
	}
}

func (m *detailModel) fetchLightboxCmd(ctx context.Context, target imagePreviewTarget) tea.Cmd {
	imgs := m.images()
	if len(imgs) == 0 {
		m.lightboxErr = "no photos available for this listing"
		m.lightboxLoading = false
		return nil
	}
	if m.previewIndex < 0 || m.previewIndex >= len(imgs) {
		m.previewIndex = 0
	}
	proto := resolveLightboxProtocol(m.imgProto)
	if proto == ProtoOff {
		m.lightboxProto = ProtoOff
		m.lightboxLoading = false
		m.lightboxRendered = ""
		m.lightboxErr = "image preview disabled (NO_COLOR or image_preview=off)"
		return nil
	}
	url := imgs[m.previewIndex]
	cols, rows := m.lightboxPreviewSize()
	m.lightboxProto = proto
	m.lightboxErr = ""
	if cached, ok := m.imageEngine().RenderCached(url, cols, rows, proto); ok {
		m.lightboxRendered = cached
		m.lightboxLoading = false
		return nil
	}
	m.lightboxLoading = true
	m.lightboxRendered = ""
	listingID := m.ad.ID
	idx := m.previewIndex
	eng := m.imageEngine()
	return func() tea.Msg {
		rendered, err := eng.FetchAndRender(ctx, url, cols, rows, proto)
		if err != nil {
			return imagePreviewMsg{
				target:    target,
				listingID: listingID,
				index:     idx,
				url:       url,
				cols:      cols,
				rows:      rows,
				lightbox:  true,
				err:       err.Error(),
			}
		}
		return imagePreviewMsg{
			target:    target,
			listingID: listingID,
			index:     idx,
			url:       url,
			cols:      cols,
			rows:      rows,
			lightbox:  true,
			rendered:  rendered,
		}
	}
}

func (m *detailModel) applyImagePreview(msg imagePreviewMsg) {
	if msg.listingID != m.ad.ID {
		return
	}
	if msg.lightbox {
		if msg.url != m.currentImageURL() {
			return
		}
		m.lightboxLoading = false
		if msg.err != "" {
			m.lightboxErr = msg.err
			m.lightboxRendered = ""
			return
		}
		m.lightboxErr = ""
		m.lightboxRendered = msg.rendered
		return
	}
	if msg.url != m.previewURL {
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

func (m *detailModel) scheduleResizeDebounce(target imagePreviewTarget) tea.Cmd {
	if !m.inlinePreviewEnabled() && !m.lightboxOpen {
		return nil
	}
	m.resizeSeq++
	seq := m.resizeSeq
	return tea.Tick(120*time.Millisecond, func(time.Time) tea.Msg {
		return imageResizeDebounceMsg{target: target, seq: seq}
	})
}

func (m *detailModel) applyResizeDebounce(ctx context.Context, target imagePreviewTarget, seq int) tea.Cmd {
	if seq != m.resizeSeq {
		return nil
	}
	if m.lightboxOpen {
		return m.fetchLightboxCmd(ctx, target)
	}
	if m.inlinePreviewEnabled() {
		return m.fetchCurrentPreviewCmd(ctx, target)
	}
	return nil
}

func (m *detailModel) closeLightbox() tea.Cmd {
	wasKitty := m.lightboxOpen && m.lightboxProto == ProtoKitty
	m.lightboxOpen = false
	m.lightboxLoading = false
	m.lightboxRendered = ""
	m.lightboxErr = ""
	if wasKitty {
		return tea.Batch(kittyClearCmd(), tea.ClearScreen)
	}
	return nil
}

// handleImageKey processes image gallery and lightbox keybindings (`p`, `P`, `[`, `]`).
// Returns (cmd, true) when the key was consumed.
func (m *detailModel) handleImageKey(ctx context.Context, target imagePreviewTarget, msg tea.KeyMsg) (tea.Cmd, bool) {
	if m.lightboxOpen {
		switch {
		case key.Matches(msg, keys.back) || msg.String() == "P" || msg.String() == "q":
			return m.closeLightbox(), true
		case msg.String() == "[" || key.Matches(msg, keys.left):
			imgs := m.images()
			if len(imgs) > 1 {
				m.previewIndex = (m.previewIndex + len(imgs) - 1) % len(imgs)
				var cmds []tea.Cmd
				if m.lightboxProto == ProtoKitty {
					cmds = append(cmds, kittyClearCmd())
				}
				if c := m.fetchLightboxCmd(ctx, target); c != nil {
					cmds = append(cmds, c)
				}
				if c := m.fetchCurrentPreviewCmd(ctx, target); c != nil {
					cmds = append(cmds, c)
				}
				return tea.Batch(cmds...), true
			}
			return nil, true
		case msg.String() == "]" || key.Matches(msg, keys.right):
			imgs := m.images()
			if len(imgs) > 1 {
				m.previewIndex = (m.previewIndex + 1) % len(imgs)
				var cmds []tea.Cmd
				if m.lightboxProto == ProtoKitty {
					cmds = append(cmds, kittyClearCmd())
				}
				if c := m.fetchLightboxCmd(ctx, target); c != nil {
					cmds = append(cmds, c)
				}
				if c := m.fetchCurrentPreviewCmd(ctx, target); c != nil {
					cmds = append(cmds, c)
				}
				return tea.Batch(cmds...), true
			}
			return nil, true
		case key.Matches(msg, keys.open):
			if u := m.currentImageURL(); u != "" {
				_ = openURL(u)
			}
			return nil, true
		default:
			return nil, true
		}
	}

	switch msg.String() {
	case "p":
		if resolveInlineProtocol(m.imgProto) == ProtoOff {
			return nil, true
		}
		m.previewOpen = !m.previewOpen
		m.clamp()
		if m.previewOpen {
			return m.fetchCurrentPreviewCmd(ctx, target), true
		}
		return nil, true
	case "P":
		if len(m.images()) == 0 {
			return nil, true
		}
		m.lightboxOpen = true
		return m.fetchLightboxCmd(ctx, target), true
	case "[":
		if m.inlinePreviewEnabled() {
			imgs := m.images()
			if len(imgs) > 1 {
				m.previewIndex = (m.previewIndex + len(imgs) - 1) % len(imgs)
				return m.fetchCurrentPreviewCmd(ctx, target), true
			}
			return nil, true
		}
	case "]":
		if m.inlinePreviewEnabled() {
			imgs := m.images()
			if len(imgs) > 1 {
				m.previewIndex = (m.previewIndex + 1) % len(imgs)
				return m.fetchCurrentPreviewCmd(ctx, target), true
			}
			return nil, true
		}
	}
	return nil, false
}

func (m *detailModel) setPriceHistory(h domain.ListingPriceHistory) {
	m.priceHistory = &h
}

func (m *detailModel) setDetail(d domain.ListingDetail) {
	m.detail = &d
	m.loading = false
	m.err = ""
	m.offset = 0
	if m.previewIndex >= len(m.images()) {
		m.previewIndex = 0
	}
}

func (m *detailModel) fail(err string) {
	m.loading = false
	m.err = err
	m.offset = 0
}

func (m *detailModel) setPriceHint(s domain.PriceSuggestion) {
	m.priceHint = &s
	m.priceLoading = false
	m.priceErr = ""
}

func (m *detailModel) failPriceHint(err string) {
	m.priceLoading = false
	m.priceErr = err
}

func (m *detailModel) scroll(delta int) {
	m.offset += delta
	m.clamp()
}

func (m detailModel) textColumnWidth() int {
	if m.sideBySidePreview() {
		return max(m.width-m.sidePreviewBoxWidth()-2, 24)
	}
	return max(m.width, 12)
}

func (m *detailModel) clamp() {
	lines := m.contentLinesForWidth(m.textColumnWidth(), !m.sideBySidePreview() && m.inlinePreviewEnabled())
	maxOffset := len(lines) - max(m.height, 1)
	if maxOffset < 0 {
		maxOffset = 0
	}
	if m.offset > maxOffset {
		m.offset = maxOffset
	}
	if m.offset < 0 {
		m.offset = 0
	}
}

func (m detailModel) View() string {
	if m.lightboxOpen {
		return m.lightboxView()
	}
	h := max(m.height, 1)
	if m.sideBySidePreview() {
		leftW := m.textColumnWidth()
		lines := m.contentLinesForWidth(leftW, false)
		offset := m.offset
		if offset > len(lines) {
			offset = max(len(lines)-h, 0)
		}
		end := min(offset+h, len(lines))
		leftLines := make([]string, 0, h)
		for i := offset; i < end; i++ {
			leftLines = append(leftLines, padWidth(lines[i], leftW))
		}
		for len(leftLines) < h {
			leftLines = append(leftLines, strings.Repeat(" ", leftW))
		}
		leftBlock := strings.Join(leftLines, "\n")
		rightBlock := m.previewCardView(m.sidePreviewBoxWidth(), h)
		return lipgloss.JoinHorizontal(lipgloss.Top, leftBlock, "  ", rightBlock)
	}

	lines := m.contentLinesForWidth(max(m.width, 12), m.inlinePreviewEnabled())
	offset := m.offset
	if offset > len(lines) {
		offset = max(len(lines)-h, 0)
	}
	end := min(offset+h, len(lines))
	return strings.Join(lines[offset:end], "\n")
}

func (m detailModel) previewCardView(boxW, maxH int) string {
	imgs := m.images()
	total := len(imgs)
	idx := m.previewIndex
	if idx < 0 || idx >= total {
		idx = 0
	}
	cols, rows := m.inlinePreviewSize()
	title := fmt.Sprintf("Photo %d / %d", idx+1, total)

	var body string
	switch {
	case m.previewLoading:
		body = renderPreviewPlaceholder("[Loading photo…]", cols, rows)
	case m.previewErr != "":
		body = renderPreviewPlaceholder("[Image unavailable]", cols, rows)
	case m.previewRendered != "":
		body = m.previewRendered
	default:
		body = renderPreviewPlaceholder("[Loading photo…]", cols, rows)
	}

	footer := "[/] nav · P zoom · p hide"
	if total <= 1 {
		footer = "P zoom · p hide"
	}
	inner := lipgloss.JoinVertical(lipgloss.Left, body, "", styleDim.Render(truncateWidth(footer, max(boxW-4, 10))))
	cardH := min(max(lipgloss.Height(inner)+2, 6), maxH)
	return panel(title, inner, boxW, cardH, false)
}

func (m detailModel) lightboxView() string {
	w := max(m.width, 20)
	h := max(m.height, 8)
	imgs := m.images()
	total := len(imgs)
	idx := m.previewIndex
	if idx < 0 || idx >= total {
		idx = 0
	}

	title := m.ad.Title
	if m.detail != nil && m.detail.Title != "" {
		title = m.detail.Title
	}
	headerText := fmt.Sprintf("Photo %d / %d", idx+1, max(total, 1))
	if m.lightboxProto != "" && m.lightboxProto != ProtoOff {
		headerText += fmt.Sprintf(" (%s)", m.lightboxProto)
	}
	if title != "" {
		headerText += " · " + title
	}
	header := styleTitle.Render(truncateWidth(headerText, w))

	cols, rows := m.lightboxPreviewSize()
	var body string
	switch {
	case m.lightboxLoading:
		body = renderPreviewPlaceholder("[Loading high-res photo…]", cols, rows)
	case m.lightboxErr != "":
		body = renderPreviewPlaceholder("["+m.lightboxErr+"]", cols, rows)
	case m.lightboxRendered != "":
		body = m.lightboxRendered
	default:
		body = renderPreviewPlaceholder("[Image unavailable]", cols, rows)
	}

	footerText := "[/] prev/next · o open in browser · esc/P close"
	if total <= 1 {
		footerText = "o open in browser · esc/P close"
	}
	footer := styleDim.Render(truncateWidth(footerText, w))

	bodyH := max(h-2, 1)
	if m.lightboxProto == ProtoHalfBlock || m.lightboxLoading || m.lightboxErr != "" {
		body = lipgloss.Place(w, bodyH, lipgloss.Center, lipgloss.Center, body)
	}
	return lipgloss.JoinVertical(lipgloss.Left, header, body, footer)
}

func (m detailModel) contentLines() []string {
	return m.contentLinesForWidth(max(m.width, 12), false)
}

func (m detailModel) contentLinesForWidth(w int, includeTopPreview bool) []string {
	w = max(w, 12)
	item := domain.NewSearchItem(m.ad, m.detail)
	d := m.detail
	var attrs map[string]any
	if d != nil {
		attrs = d.TriStateAttributes()
	}

	var lines []string
	add := func(s string) {
		lines = append(lines, truncateWidth(s, w))
	}
	addStyled := func(style lipgloss.Style, s string) {
		lines = append(lines, style.Render(truncateWidth(s, w)))
	}
	blank := func() {
		if len(lines) > 0 && lines[len(lines)-1] != "" {
			lines = append(lines, "")
		}
	}

	if includeTopPreview && len(m.images()) > 0 {
		boxW := min(w, 48)
		card := m.previewCardView(boxW, min(max(m.height/2, 8), 18))
		lines = append(lines, strings.Split(card, "\n")...)
		blank()
	}

	if m.loading {
		addStyled(styleDim, "loading full details…")
		blank()
	}
	if m.err != "" {
		addStyled(styleError, "could not load details: "+m.err)
		addStyled(styleDim, "press r to retry · esc to go back")
		blank()
	}

	title := item.Title
	if title == "" {
		title = fmt.Sprintf("Listing %d", item.ID)
	}
	addStyled(styleTitle, title)
	blank()

	price := "price not shown"
	switch {
	case d != nil && d.PriceByAgreement:
		price = "price by agreement"
	case item.Price.Amount > 0:
		price = fmt.Sprintf("%s  (€%s)", domain.FormatMoney(item.Price.Amount, domain.CurrencyKM), groupInt(int(domain.KMToEUR(item.Price.Amount)+0.5)))
	case m.ad.DisplayPrice != "":
		price = m.ad.DisplayPrice
	}
	addStyled(stylePrice, price)

	if item.Price.HasDiscount && item.Price.Regular != nil {
		addStyled(styleDim, "was "+domain.FormatMoney(*item.Price.Regular, domain.CurrencyKM))
		if item.Price.DiscountEndsAt != nil {
			addStyled(styleDim, "discount ends "+shortDateTime(*item.Price.DiscountEndsAt))
		}
	}
	if m.priceHistory != nil {
		if badge := formatPriceHistoryBadge(*m.priceHistory); badge != "" {
			addStyled(styleAccent, badge)
		}
	}
	if m.priceLoading {
		addStyled(styleDim, "Market hint: benchmarking comparable listings…")
	} else if m.priceErr != "" {
		addStyled(styleDim, "Market hint unavailable: "+m.priceErr)
	} else if h := m.priceHint; h != nil && h.SampleSize > 0 && (h.Stats != nil || h.UnitStats != nil) {
		if h.UnitStats != nil {
			addStyled(styleAccent, fmt.Sprintf("Market: p25 %.0f · median %.0f · p75 %.0f KM/m² (%d peers, %s)",
				h.UnitStats.P25, h.UnitStats.Median, h.UnitStats.P75, h.SampleSize, h.Confidence))
		}
		if h.Stats != nil {
			addStyled(styleAccent, fmt.Sprintf("Market: p25 %s · median %s · p75 %s (%d peers, %s)",
				domain.FormatMoney(h.Stats.P25, domain.CurrencyKM),
				domain.FormatMoney(h.Stats.Median, domain.CurrencyKM),
				domain.FormatMoney(h.Stats.P75, domain.CurrencyKM),
				h.SampleSize, h.Confidence))
		}
		if h.FastSalePriceKM != nil && h.CompetitivePriceKM != nil {
			addStyled(styleDim, fmt.Sprintf("  Suggested: fast-sale %s · competitive %s",
				domain.FormatMoney(*h.FastSalePriceKM, domain.CurrencyKM),
				domain.FormatMoney(*h.CompetitivePriceKM, domain.CurrencyKM)))
		}
		if h.Comparison != nil {
			addStyled(styleDim, "  Position: "+h.Comparison.Summary)
		}
	}
	blank()

	var facts []string
	if item.Year != nil {
		facts = append(facts, strconv.Itoa(*item.Year))
	}
	if item.KM != nil {
		facts = append(facts, groupInt(*item.KM)+" km")
	}
	if item.Fuel != nil && *item.Fuel != "" {
		facts = append(facts, titleWord(*item.Fuel))
	}
	if item.EngineCC != nil {
		if *item.EngineCC >= 1000 {
			facts = append(facts, fmt.Sprintf("%.1f l", *item.EngineCC/1000))
		} else {
			facts = append(facts, fmt.Sprintf("%.0f cc", *item.EngineCC))
		}
	}
	if item.PowerKW != nil {
		facts = append(facts, fmt.Sprintf("%d kW", *item.PowerKW))
	}
	if hp, ok := attrs["konjskih-snaga"]; ok {
		facts = append(facts, formatTri(hp)+" hp")
	}
	if item.Transmission != nil && *item.Transmission != "" {
		facts = append(facts, titleWord(*item.Transmission))
	}
	if item.Body != nil && *item.Body != "" {
		facts = append(facts, titleWord(*item.Body))
	}
	if item.Doors != nil && *item.Doors != "" {
		facts = append(facts, *item.Doors+" doors")
	}
	if len(facts) > 0 {
		addWrapped(add, strings.Join(facts, " · "), w)
		blank()
	}

	if item.City != nil {
		city := item.City.Name
		if item.City.Canton != "" {
			city += " (" + item.City.Canton + ")"
		} else if item.City.CantonID != 0 {
			city += fmt.Sprintf(" · canton %d", item.City.CantonID)
		}
		if item.DistanceKM != nil {
			city += fmt.Sprintf(" · %.0f km away", *item.DistanceKM)
		}
		add("City: " + city)
	}

	registered := "—"
	if item.RegisteredUntil != nil {
		registered = "registered to " + *item.RegisteredUntil
	} else if item.Registered != nil {
		registered = triBool(*item.Registered, "registered", "not registered")
	}
	customs := triPtr(item.CustomsCleared, "cleared", "not cleared")
	plates := "—"
	if v, ok := attrs["strane-tablice"]; ok {
		plates = formatTri(v)
	}
	if registered != "—" || customs != "—" || plates != "—" {
		add(fmt.Sprintf("Papers: %s · customs: %s · plates: %s", registered, customs, plates))
	}

	availability := "available"
	if !item.Available {
		if strings.EqualFold(item.Status, "reserved") {
			availability = "RESERVED"
		} else {
			availability = "SOLD"
		}
	}
	status := item.Status
	if status == "" {
		status = "—"
	}
	listingType := item.ListingType
	if listingType == "" {
		listingType = "—"
	}
	add(fmt.Sprintf("Availability: %s · status: %s · type: %s", availability, status, listingType))

	var refs []string
	brandName := ""
	if item.Brand != nil {
		brandName = item.Brand.Name
	}
	if brandName == "" && d != nil {
		brandName = d.Brand.Name
	}
	if brandName != "" {
		refs = append(refs, brandName)
	}
	modelName := ""
	if item.Model != nil {
		modelName = item.Model.Name
	}
	if modelName == "" && d != nil {
		modelName = d.Model.Name
	}
	if modelName != "" {
		refs = append(refs, modelName)
	}
	if d != nil && d.Category.Name != "" {
		refs = append(refs, d.Category.Name)
	}
	if len(refs) > 0 {
		add("Listing: " + strings.Join(refs, " · "))
	}

	if item.Seller.Type != "" || item.Seller.Username != "" {
		var seller []string
		if item.Seller.Type != "" {
			seller = append(seller, item.Seller.Type)
		}
		if item.Seller.Username != "" {
			seller = append(seller, item.Seller.Username)
		}
		if len(item.Seller.Medals) > 0 {
			medal := fmt.Sprintf("%d medals", len(item.Seller.Medals))
			if len(item.Seller.Medals) == 1 {
				medal = "1 medal"
			}
			if text := item.Seller.Medals[0].Text; text != "" {
				medal += " (" + text + ")"
			}
			seller = append(seller, medal)
		}
		if item.Seller.AvgResponseTime != nil && *item.Seller.AvgResponseTime > 0 {
			seller = append(seller, fmt.Sprintf("responds in ~%dh", *item.Seller.AvgResponseTime))
		}
		add("Seller: " + strings.Join(seller, " · "))
	}

	dates := []string{}
	if item.CreatedAt != nil {
		dates = append(dates, "created "+shortDateTime(*item.CreatedAt))
	}
	if item.UpdatedAt != nil {
		dates = append(dates, "updated "+shortDateTime(*item.UpdatedAt))
	}
	if d != nil && d.Views > 0 {
		dates = append(dates, fmt.Sprintf("%d views", d.Views))
	}
	if len(dates) > 0 {
		add(strings.Join(dates, " · "))
	}
	blank()

	if d != nil {
		if desc := strings.TrimSpace(d.DescriptionText()); desc != "" {
			addStyled(styleAccent, "Description")
			for _, line := range wrapPlain(desc, max(w-2, 8)) {
				add("  " + line)
			}
			blank()
		}

		var equipment []string
		for _, code := range []string{"klima", "digitalna-klima", "tempomat", "abs", "esp", "airbag"} {
			if v, ok := attrs[code]; ok {
				equipment = append(equipment, attrLabel(code)+" "+formatTri(v))
			}
		}
		if len(equipment) > 0 {
			addStyled(styleAccent, "Equipment")
			addWrapped(add, strings.Join(equipment, " · "), max(w-2, 8))
			addStyled(styleDim, "  — = seller did not declare")
			blank()
		}

		groups := d.AttributeGroups()
		for _, group := range groups {
			if len(group.Attributes) == 0 {
				continue
			}
			addStyled(styleAccent, group.Name)
			for _, a := range group.Attributes {
				label := a.Name
				if label == "" {
					label = a.Code
				}
				key := a.Code
				if key == "" {
					key = domain.NormaliseText(a.Name)
				}
				value, ok := attrs[key]
				if !ok {
					value = a.Value
				}
				addLabeled(add, label, formatAttrValue(a, value), w)
			}
			blank()
		}
	}

	if len(item.Images) > 0 {
		if resolveInlineProtocol(m.imgProto) == ProtoOff {
			addStyled(styleDim, fmt.Sprintf("[Photos: %d — press 'o' to open in browser]", len(item.Images)))
		} else if !m.previewOpen {
			addStyled(styleDim, fmt.Sprintf("[Photos: %d — press 'p' to preview · 'o' to open in browser]", len(item.Images)))
		} else {
			add(fmt.Sprintf("Images: %d (viewing %d/%d)", len(item.Images), m.previewIndex+1, len(item.Images)))
		}
		if item.Images[0] != "" {
			addStyled(styleDim, "  "+item.Images[0])
		}
	}
	addStyled(styleDim, item.URL)
	if len(item.Images) > 0 && resolveInlineProtocol(m.imgProto) != ProtoOff {
		addStyled(styleDim, "p preview · [/] photo · P zoom · o open · esc back")
	} else {
		addStyled(styleDim, "o open · esc back")
	}
	return lines
}

func addWrapped(add func(string), text string, width int) {
	for _, line := range wrapPlain(text, width) {
		add(line)
	}
}

func addLabeled(add func(string), label, value string, width int) {
	prefix := "  " + label + ": "
	if len([]rune(prefix)) >= width {
		add(prefix + value)
		return
	}
	indent := strings.Repeat(" ", len([]rune(prefix)))
	for i, line := range wrapPlain(value, width-len([]rune(prefix))) {
		if i == 0 {
			add(prefix + line)
		} else {
			add(indent + line)
		}
	}
}

func wrapPlain(s string, width int) []string {
	width = max(width, 8)
	s = strings.ReplaceAll(s, "\r\n", "\n")
	var out []string
	for _, paragraph := range strings.Split(s, "\n") {
		words := strings.Fields(paragraph)
		if len(words) == 0 {
			out = append(out, "")
			continue
		}
		line := ""
		for _, word := range words {
			if line == "" {
				line = word
				continue
			}
			if len([]rune(line))+1+len([]rune(word)) <= width {
				line += " " + word
			} else {
				out = append(out, truncateWidth(line, width))
				line = word
			}
		}
		if line != "" {
			out = append(out, truncateWidth(line, width))
		}
	}
	return out
}

func formatAttrValue(a domain.Attribute, v any) string {
	if a.Type == "number" {
		if f, ok := v.(float64); ok {
			if f == float64(int64(f)) && (f >= 10000 || f <= -10000) {
				return groupInt(int(f))
			}
			return trimNumber(f)
		}
	}
	return formatTri(v)
}

func formatTri(v any) string {
	switch t := v.(type) {
	case nil:
		return "—"
	case bool:
		if t {
			return "✓"
		}
		return "—"
	case string:
		if strings.TrimSpace(t) == "" {
			return "—"
		}
		return t
	case float64:
		return trimNumber(t)
	case int:
		return strconv.Itoa(t)
	case int64:
		return strconv.FormatInt(t, 10)
	default:
		return fmt.Sprint(t)
	}
}

func triBool(v bool, yes, no string) string {
	if v {
		return yes
	}
	return no
}

func triPtr(v *bool, yes, no string) string {
	if v == nil {
		return "—"
	}
	return triBool(*v, yes, no)
}

func trimNumber(v float64) string {
	if v == float64(int64(v)) {
		return strconv.FormatInt(int64(v), 10)
	}
	return strconv.FormatFloat(v, 'f', -1, 64)
}

func groupInt(n int) string {
	neg := n < 0
	if neg {
		n = -n
	}
	s := strconv.Itoa(n)
	var parts []string
	for len(s) > 3 {
		parts = append([]string{s[len(s)-3:]}, parts...)
		s = s[:len(s)-3]
	}
	parts = append([]string{s}, parts...)
	out := strings.Join(parts, ".")
	if neg {
		return "-" + out
	}
	return out
}

func titleWord(s string) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) == 0 {
		return ""
	}
	return strings.ToUpper(string(r[0])) + strings.ToLower(string(r[1:]))
}

func shortDateTime(v string) string {
	for _, layout := range []string{time.RFC3339, "2006-01-02"} {
		if t, err := time.Parse(layout, v); err == nil {
			if layout == "2006-01-02" {
				return t.Format("02 Jan 2006")
			}
			return t.Local().Format("02 Jan 2006 15:04")
		}
	}
	return v
}

func attrLabel(code string) string {
	switch code {
	case "klima", "digitalna-klima":
		return "AC"
	case "tempomat":
		return "tempomat"
	case "abs":
		return "ABS"
	case "esp":
		return "ESP"
	case "airbag":
		return "airbag"
	}
	return code
}

func formatPriceHistoryBadge(h domain.ListingPriceHistory) string {
	var prices []float64
	for _, p := range h.Points {
		if p.Event == domain.HistoryEventRemoved || p.Price <= 0 {
			continue
		}
		if len(prices) > 0 && prices[len(prices)-1] == p.Price {
			continue
		}
		prices = append(prices, p.Price)
	}
	if len(prices) < 2 {
		return ""
	}

	var parts []string
	if len(prices) <= 5 {
		for _, v := range prices {
			parts = append(parts, trimNumber(v))
		}
	} else {
		parts = append(parts, trimNumber(prices[0]), "…", trimNumber(prices[len(prices)-2]), trimNumber(prices[len(prices)-1]))
	}

	first, last := prices[0], prices[len(prices)-1]
	pct := ((last - first) / first) * 100
	pctStr := fmt.Sprintf("%+.1f%%", pct)

	spanStr := ""
	tFirst, errFirst := time.Parse(time.RFC3339, h.FirstSeen)
	tLast, errLast := time.Parse(time.RFC3339, h.LastSeen)
	if errFirst == nil && errLast == nil && tLast.After(tFirst) {
		dur := tLast.Sub(tFirst)
		days := int(math.Round(dur.Hours() / 24))
		if days >= 1 {
			spanStr = fmt.Sprintf(" over %dd", days)
		} else if hours := int(math.Round(dur.Hours())); hours >= 1 {
			spanStr = fmt.Sprintf(" over %dh", hours)
		}
	}

	return fmt.Sprintf("History: %s KM (%s%s)", strings.Join(parts, " → "), pctStr, spanStr)
}
