package tui

import (
	"context"
	"fmt"
	"strings"

	"github.com/charmbracelet/bubbles/key"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/mustafaGlobal/pik-mcp/internal/core/domain"
	"github.com/mustafaGlobal/pik-mcp/internal/core/port"
)

type invViewMode int

const (
	invViewList invViewMode = iota
	invViewDetail
	invViewEditor
)

var inventoryStates = []domain.ListingState{
	domain.ListingStateActive,
	domain.ListingStateFinished,
	domain.ListingStateInactive,
	domain.ListingStateExpired,
	domain.ListingStateHidden,
}

type accountInventoryMsg struct {
	state domain.ListingState
	page  int
	res   domain.SearchResult
	err   string
}

type accountQuotasMsg struct {
	listing *domain.ListingLimits
	refresh *domain.RefreshLimits
	err     string
}

type accountDetailMsg struct {
	id     int
	detail domain.ListingDetail
	err    string
}

type accountPriceHintMsg struct {
	id   int
	hint domain.PriceSuggestion
	err  string
}

type accountMutationMsg struct {
	action string
	id     int
	res    domain.ListingMutationResult
	err    string
}

type inventoryConfirm struct {
	action string
	id     int
	prompt string
	run    func(context.Context, port.PikWriteGateway, int) (domain.ListingMutationResult, error)
}

type inventoryActionSpec struct {
	key     string
	action  string
	label   string
	confirm bool
	states  []domain.ListingState
	run     func(context.Context, port.PikWriteGateway, int) (domain.ListingMutationResult, error)
}

var inventoryActions = []inventoryActionSpec{
	{
		key:     "b",
		action:  "refresh",
		label:   "b bump",
		confirm: true,
		states:  []domain.ListingState{domain.ListingStateActive},
		run:     func(ctx context.Context, wg port.PikWriteGateway, id int) (domain.ListingMutationResult, error) { return wg.RefreshListing(ctx, id) },
	},
	{
		key:     "v",
		action:  "hide",
		label:   "v hide",
		confirm: false,
		states:  []domain.ListingState{domain.ListingStateActive},
		run:     func(ctx context.Context, wg port.PikWriteGateway, id int) (domain.ListingMutationResult, error) { return wg.HideListing(ctx, id) },
	},
	{
		key:     "v",
		action:  "unhide",
		label:   "v unhide",
		confirm: false,
		states:  []domain.ListingState{domain.ListingStateHidden},
		run:     func(ctx context.Context, wg port.PikWriteGateway, id int) (domain.ListingMutationResult, error) { return wg.UnhideListing(ctx, id) },
	},
	{
		key:     "a",
		action:  "publish",
		label:   "a publish",
		confirm: true,
		states:  []domain.ListingState{domain.ListingStateInactive},
		run:     func(ctx context.Context, wg port.PikWriteGateway, id int) (domain.ListingMutationResult, error) { return wg.PublishListing(ctx, id) },
	},
	{
		key:     "x",
		action:  "finish",
		label:   "x finish",
		confirm: true,
		states:  []domain.ListingState{domain.ListingStateActive},
		run:     func(ctx context.Context, wg port.PikWriteGateway, id int) (domain.ListingMutationResult, error) { return wg.FinishListing(ctx, id) },
	},
	{
		key:     "d",
		action:  "delete",
		label:   "d delete",
		confirm: true,
		states:  inventoryStates,
		run:     func(ctx context.Context, wg port.PikWriteGateway, id int) (domain.ListingMutationResult, error) { return wg.DeleteListing(ctx, id) },
	},
}

// inventoryModel manages the authenticated seller's inventory browser across
// active, finished, inactive, expired, and hidden states, along with quotas,
// detail inspection, and quick lifecycle actions.
type inventoryModel struct {
	state    domain.ListingState
	page     int
	loaded   bool
	loading  bool
	mutating bool

	viewMode   invViewMode
	results    resultsModel
	detail     detailModel
	editor     listingEditorModel
	details    map[int]domain.ListingDetail
	priceHints map[int]domain.PriceSuggestion

	modal         invModalKind
	priceModal    priceEditModal
	discountModal discountEditModal
	imagesModal   imagesEditModal

	listingLimits *domain.ListingLimits
	refreshLimits *domain.RefreshLimits

	confirm *inventoryConfirm
	err     string
	info    string

	width  int
	height int
}

func newInventoryModel() inventoryModel {
	return inventoryModel{
		state:      domain.ListingStateActive,
		page:       1,
		details:    map[int]domain.ListingDetail{},
		priceHints: map[int]domain.PriceSuggestion{},
	}
}

func (m *inventoryModel) reset() {
	w, h := m.width, m.height
	*m = newInventoryModel()
	m.width, m.height = w, h
}

func (m *inventoryModel) resize(width, height int) {
	m.width = width
	m.height = height
	m.results.width = max(width-2, 1)
	m.results.height = max(height-5, 1)
	if m.viewMode == invViewDetail {
		m.detail.width = max(width-2, 1)
		m.detail.height = max(height-4, 1)
		m.detail.clamp()
	}
	if m.viewMode == invViewEditor {
		m.editor.resize(width, height)
	}
}

func (m inventoryModel) stateIndex() int {
	for i, s := range inventoryStates {
		if s == m.state {
			return i
		}
	}
	return 0
}

func (m inventoryModel) hasActionForState(k string) (inventoryActionSpec, bool) {
	for _, spec := range inventoryActions {
		if spec.key != k {
			continue
		}
		for _, s := range spec.states {
			if s == m.state {
				return spec, true
			}
		}
	}
	return inventoryActionSpec{}, false
}

func (m inventoryModel) availableActionLabels() []string {
	var labels []string
	for _, spec := range inventoryActions {
		for _, s := range spec.states {
			if s == m.state {
				labels = append(labels, spec.label)
				break
			}
		}
	}
	labels = append(labels, "n new", "E edit", "e price", "c discount", "i images")
	return labels
}

func (m inventoryModel) confirmPrompt(spec inventoryActionSpec, ad domain.Ad) string {
	switch spec.action {
	case "delete":
		return fmt.Sprintf("Permanently delete #%d (%s)? This cannot be undone. [y/N]", ad.ID, truncateWidth(ad.Title, 32))
	case "finish":
		return fmt.Sprintf("Mark #%d as finished/sold? [y/N]", ad.ID)
	case "publish":
		return fmt.Sprintf("Publish #%d to active listings? [y/N]", ad.ID)
	case "refresh":
		if r := m.refreshLimits; r != nil {
			rem := max(r.FreeLimit-r.FreeCount, 0)
			if r.FreeLimit > 0 && rem > 0 {
				return fmt.Sprintf("Bump #%d (%d/%d free refreshes left)? [y/N]", ad.ID, rem, r.FreeLimit)
			}
			return fmt.Sprintf("Bump #%d (free quota exhausted; may spend credits)? [y/N]", ad.ID)
		}
		return fmt.Sprintf("Bump/refresh #%d? [y/N]", ad.ID)
	default:
		return fmt.Sprintf("Confirm %s on #%d? [y/N]", spec.action, ad.ID)
	}
}

func (m inventoryModel) quotaSummary() string {
	var parts []string
	if r := m.refreshLimits; r != nil {
		if r.FreeLimit > 0 {
			rem := max(r.FreeLimit-r.FreeCount, 0)
			parts = append(parts, fmt.Sprintf("refresh %d/%d free", rem, r.FreeLimit))
		} else {
			parts = append(parts, fmt.Sprintf("refresh %d free / %d paid", r.FreeCount, r.PaidCount))
		}
	}
	if l := m.listingLimits; l != nil {
		for _, seg := range []struct {
			name string
			lim  *domain.SegmentLimit
		}{
			{"cars", l.Cars},
			{"real-estate", l.RealEstate},
			{"other", l.Other},
		} {
			if seg.lim != nil && seg.lim.Limit > 0 {
				parts = append(parts, fmt.Sprintf("%s %d/%d", seg.name, seg.lim.Remaining, seg.lim.Limit))
			}
		}
	}
	return strings.Join(parts, " · ")
}

func (m inventoryModel) selectedListing() (domain.Ad, bool) {
	if m.viewMode == invViewDetail && m.detail.ad.ID > 0 {
		return m.detail.ad, true
	}
	return m.results.selectedAd()
}

func (m inventoryModel) listView(width, height int) string {
	innerW := max(width-2, 10)
	innerH := max(height-2, 3)

	header := m.stateBarView(innerW)
	footerLines := m.listFooterLines(innerW)
	listH := max(innerH-1-len(footerLines), 1)

	m.results.width = innerW
	m.results.height = listH + 2

	var body string
	if len(m.results.res.Ads) == 0 {
		msg := fmt.Sprintf("no %s listings", m.state)
		if m.loading {
			msg = fmt.Sprintf("loading %s listings…", m.state)
		}
		body = lipgloss.Place(innerW, listH, lipgloss.Center, lipgloss.Center, styleDim.Render(msg))
	} else {
		body = m.results.View(false)
		// Ensure exact height so footer stays pinned at the bottom of the panel.
		if curH := lipgloss.Height(body); curH < listH {
			body += strings.Repeat("\n", listH-curH)
		}
	}

	parts := []string{header, body}
	parts = append(parts, footerLines...)
	return lipgloss.JoinVertical(lipgloss.Left, parts...)
}

func (m inventoryModel) stateBarView(width int) string {
	var pills []string
	for i, s := range inventoryStates {
		label := fmt.Sprintf("%d:%s", i+1, s)
		if s == m.state {
			pills = append(pills, pillSelected.Render(label))
		} else {
			pills = append(pills, pillPlain.Render(label))
		}
	}
	left := lipgloss.JoinHorizontal(lipgloss.Left, pills...)

	right := ""
	if m.loading {
		right = styleDim.Render("loading…")
	} else if m.results.res.Meta.LastPage > 0 || m.results.res.Meta.Total > 0 {
		right = styleDim.Render(m.results.pageInfo())
	}
	if right == "" {
		return truncateWidth(left, width)
	}
	gap := width - lipgloss.Width(left) - lipgloss.Width(right)
	if gap < 1 {
		return left
	}
	return lipgloss.JoinHorizontal(lipgloss.Left, left, strings.Repeat(" ", gap), right)
}

func (m inventoryModel) listFooterLines(width int) []string {
	var lines []string
	if m.confirm != nil {
		lines = append(lines, styleWarn.Bold(true).Render(truncateWidth(m.confirm.prompt, width)))
		return lines
	}
	if m.err != "" {
		lines = append(lines, styleError.Render(truncateWidth("Error: "+m.err, width)))
	} else if m.info != "" {
		lines = append(lines, styleAccent.Render(truncateWidth(m.info, width)))
	}
	return lines
}

func (m inventoryModel) detailPanelView(width, height int, hasWrite bool) string {
	innerW := max(width-2, 10)
	innerH := max(height-2, 3)

	footerLines := m.detailFooterLines(innerW, hasWrite)
	detailH := max(innerH-len(footerLines), 1)
	m.detail.width = innerW
	m.detail.height = detailH
	m.detail.clamp()

	parts := []string{m.detail.View()}
	if curH := lipgloss.Height(parts[0]); curH < detailH {
		parts[0] += strings.Repeat("\n", detailH-curH)
	}
	parts = append(parts, footerLines...)
	title := fmt.Sprintf("My Listing #%d (%s)", m.detail.ad.ID, m.state)
	return panel(title, lipgloss.JoinVertical(lipgloss.Left, parts...), width, height, true)
}

func (m inventoryModel) detailFooterLines(width int, hasWrite bool) []string {
	if m.confirm != nil {
		return []string{styleWarn.Bold(true).Render(truncateWidth(m.confirm.prompt, width))}
	}
	if m.err != "" {
		return []string{styleError.Render(truncateWidth("Error: "+m.err, width))}
	}
	if m.info != "" {
		return []string{styleAccent.Render(truncateWidth(m.info, width))}
	}
	hints := []string{"esc back", "p preview", "[/] photo", "P zoom", "o open", "m market"}
	if hasWrite {
		hints = append(hints, m.availableActionLabels()...)
	} else {
		hints = append(hints, "i images")
	}
	return []string{styleDim.Render(truncateWidth(strings.Join(hints, " · "), width))}
}

func scrollDetailKey(d *detailModel, msg tea.KeyMsg) bool {
	switch {
	case key.Matches(msg, keys.up):
		d.scroll(-1)
		return true
	case key.Matches(msg, keys.down):
		d.scroll(1)
		return true
	case key.Matches(msg, keys.pgUp):
		d.scroll(-max(d.height-1, 1))
		return true
	case key.Matches(msg, keys.pgDown):
		d.scroll(max(d.height-1, 1))
		return true
	case key.Matches(msg, keys.home):
		d.offset = 0
		return true
	case key.Matches(msg, keys.end):
		d.offset = len(d.contentLines())
		d.clamp()
		return true
	}
	return false
}
