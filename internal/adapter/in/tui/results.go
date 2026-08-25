package tui

import (
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/key"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/mustafaGlobal/pik-mcp/internal/core/domain"
)

// resultsModel is the scrollable list of search results plus pagination
// metadata. Rows are rendered as single lines; the cursor row is highlighted.
type resultsModel struct {
	res    domain.SearchResult
	query  domain.SearchQuery
	cursor int
	offset int
	width  int
	height int
}

func newResults(res domain.SearchResult, q domain.SearchQuery, width, height int) resultsModel {
	return resultsModel{res: res, query: q, width: width, height: height}
}

func (m *resultsModel) Update(msg tea.Msg) (resultsModel, tea.Cmd) {
	if msg, ok := msg.(tea.KeyMsg); ok {
		switch {
		case key.Matches(msg, keys.up):
			m.cursorUp()
		case key.Matches(msg, keys.down):
			m.cursorDown()
		case key.Matches(msg, keys.pgUp):
			m.pageUp()
		case key.Matches(msg, keys.pgDown):
			m.pageDown()
		case key.Matches(msg, keys.home):
			m.cursor, m.offset = 0, 0
		case key.Matches(msg, keys.end):
			m.cursor = len(m.res.Ads) - 1
			m.ensureVisible()
		}
	}
	return *m, nil
}

func (m *resultsModel) cursorUp() {
	if m.cursor > 0 {
		m.cursor--
		m.ensureVisible()
	}
}

func (m *resultsModel) cursorDown() {
	if m.cursor < len(m.res.Ads)-1 {
		m.cursor++
		m.ensureVisible()
	}
}

func (m *resultsModel) pageUp() {
	m.cursor -= m.pageHeight()
	if m.cursor < 0 {
		m.cursor = 0
	}
	m.ensureVisible()
}

func (m *resultsModel) pageDown() {
	m.cursor += m.pageHeight()
	if m.cursor >= len(m.res.Ads) {
		m.cursor = len(m.res.Ads) - 1
	}
	m.ensureVisible()
}

func (m *resultsModel) pageHeight() int {
	return max(m.height-2, 1)
}

// ensureVisible keeps the cursor inside the rendered window.
func (m *resultsModel) ensureVisible() {
	h := m.pageHeight()
	if m.cursor < m.offset {
		m.offset = m.cursor
	}
	if m.cursor >= m.offset+h {
		m.offset = m.cursor - h + 1
	}
	if m.offset < 0 {
		m.offset = 0
	}
}

func (m resultsModel) selectedAd() (domain.Ad, bool) {
	if m.cursor < 0 || m.cursor >= len(m.res.Ads) {
		return domain.Ad{}, false
	}
	return m.res.Ads[m.cursor], true
}

func (m resultsModel) hasNextPage() bool { return m.res.Meta.CurrentPage < m.res.Meta.LastPage }
func (m resultsModel) hasPrevPage() bool { return m.res.Meta.CurrentPage > 1 }

func (m resultsModel) pageInfo() string {
	meta := m.res.Meta
	return fmt.Sprintf("page %d/%d · %d results", meta.CurrentPage, meta.LastPage, meta.Total)
}

func (m resultsModel) View(loading bool) string {
	if len(m.res.Ads) == 0 {
		msg := "no results"
		if loading {
			msg = "searching…"
		}
		return lipgloss.Place(m.width, m.height, lipgloss.Center, lipgloss.Center,
			styleDim.Render(msg))
	}

	h := m.pageHeight()
	if m.offset > len(m.res.Ads)-1 {
		m.offset = len(m.res.Ads) - 1
	}
	end := min(m.offset+h, len(m.res.Ads))

	var lines []string
	for i := m.offset; i < end; i++ {
		lines = append(lines, m.rowView(i))
	}
	body := lipgloss.JoinVertical(lipgloss.Left, lines...)
	if loading {
		body = styleDim.Render("searching…\n") + body
	}
	return body
}

func (m resultsModel) rowView(i int) string {
	ad := m.res.Ads[i]

	idx := fmt.Sprintf("%3d.", i+1)
	title := truncateWidth(ad.Title, max(20, m.width-34))
	left := idx + " " + title

	state, price := "", ""
	if ad.State != "" {
		state = " " + ad.State
	}
	if ad.DisplayPrice != "" {
		price = " " + ad.DisplayPrice
	}

	if i == m.cursor {
		return rowSelected.Width(m.width).Render(left + state + price)
	}

	var st, pr string
	if ad.State != "" {
		s := styleBadgeUsed
		if ad.State == domain.StateNew {
			s = styleBadgeNew
		}
		st = " " + s.Render(ad.State)
	}
	if ad.DisplayPrice != "" {
		pr = " " + stylePrice.Render(ad.DisplayPrice)
	}
	return styleValue.Render(left) + st + pr
}

// detailModel is the single-ad detail view.
type detailModel struct {
	ad     domain.Ad
	width  int
	height int
}

func newDetail(ad domain.Ad, width, height int) detailModel {
	return detailModel{ad: ad, width: width, height: height}
}

func (m detailModel) View() string {
	ad := m.ad

	title := styleTitle.Render(truncateWidth(ad.Title, m.width))

	price := ""
	if ad.DisplayPrice != "" {
		price = stylePrice.Render(ad.DisplayPrice + "  ")
	}
	var metaParts []string
	if ad.State != "" {
		metaParts = append(metaParts, ad.State)
	}
	if ad.Date != 0 {
		metaParts = append(metaParts, time.Unix(ad.Date, 0).Format("02 Jan 2006"))
	}
	meta := styleDim.Render(strings.Join(metaParts, " · "))

	link := styleDim.Render(truncateWidth("https://olx.ba/artikal/"+fmt.Sprint(ad.ID), m.width))

	lines := []string{
		title,
		"",
		lipgloss.JoinHorizontal(lipgloss.Left, price, meta),
		"",
		link,
	}
	for i, img := range ad.Images {
		if i >= 3 {
			break
		}
		lines = append(lines, styleDim.Render(truncateWidth(img, m.width)))
	}
	lines = append(lines, "", styleHint.Render("o open in browser · esc back"))
	return lipgloss.JoinVertical(lipgloss.Left, lines...)
}
