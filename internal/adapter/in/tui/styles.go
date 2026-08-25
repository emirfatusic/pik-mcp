package tui

import (
	"strings"

	"github.com/charmbracelet/bubbles/list"
	"github.com/charmbracelet/bubbles/textinput"
	"github.com/charmbracelet/lipgloss"
)

// Palette — adaptive dual-theme colors (GitHub Primer-inspired). Each color
// carries a Light variant for light terminals and a Dark variant for dark
// ones; lipgloss picks the right one from the detected terminal background.
// The terminal's own background shows through, so no background is forced.
var (
	accent = lipgloss.AdaptiveColor{Light: "#1A7F37", Dark: "#3FB950"} // green: active border, focus, wordmark
	priceC = lipgloss.AdaptiveColor{Light: "#0F766E", Dark: "#56D4DD"} // teal: prices
	warnC  = lipgloss.AdaptiveColor{Light: "#9A6700", Dark: "#E3B341"} // amber: used badge, warnings
	errC   = lipgloss.AdaptiveColor{Light: "#C62828", Dark: "#F85149"} // red: errors, stop
	textC  = lipgloss.AdaptiveColor{Light: "#1A1D21", Dark: "#E6EDF3"} // primary text
	dimC   = lipgloss.AdaptiveColor{Light: "#6E7781", Dark: "#8B949E"} // dim text / inactive chrome

	borderActive   = accent
	borderInactive = lipgloss.AdaptiveColor{Light: "#D0D7DE", Dark: "#30363D"}

	selBg = lipgloss.AdaptiveColor{Light: "#1A7F37", Dark: "#238636"} // green fill: selection, pills, buttons
	selFg = lipgloss.Color("#FFFFFF")                                 // text on green fills
)

// Component styles.
var (
	styleTitle     = lipgloss.NewStyle().Bold(true).Foreground(textC)
	styleAccent    = lipgloss.NewStyle().Foreground(accent).Bold(true)
	styleDim       = lipgloss.NewStyle().Foreground(dimC)
	styleError     = lipgloss.NewStyle().Foreground(errC).Bold(true)
	styleWarn      = lipgloss.NewStyle().Foreground(warnC)
	stylePrice     = lipgloss.NewStyle().Foreground(priceC).Bold(true)
	styleLabel     = lipgloss.NewStyle().Foreground(dimC)
	styleValue     = lipgloss.NewStyle().Foreground(textC)
	styleHint      = lipgloss.NewStyle().Foreground(dimC)
	styleBadgeNew  = lipgloss.NewStyle().Foreground(accent).Bold(true)
	styleBadgeUsed = lipgloss.NewStyle().Foreground(warnC).Bold(true)

	pillSelected = lipgloss.NewStyle().Background(selBg).Foreground(selFg).Bold(true).Padding(0, 1)
	pillPlain    = lipgloss.NewStyle().Foreground(dimC).Padding(0, 1)
	buttonFocus  = lipgloss.NewStyle().Background(selBg).Foreground(selFg).Bold(true).Padding(0, 2)
	buttonPlain  = lipgloss.NewStyle().Foreground(textC).Border(lipgloss.RoundedBorder()).BorderForeground(borderInactive).Padding(0, 2)
	rowSelected  = lipgloss.NewStyle().Background(selBg).Foreground(selFg).Bold(true)
)

// styleInput applies the shared look to a textinput.
func styleInput(in *textinput.Model) {
	in.PromptStyle = styleAccent
	in.TextStyle = styleValue
	in.PlaceholderStyle = styleDim
	in.Cursor.Style = styleAccent
}

// newPickerDelegate returns a single-line, gap-free list delegate in the
// app's colors.
func newPickerDelegate() list.DefaultDelegate {
	d := list.NewDefaultDelegate()
	d.SetSpacing(0)
	d.ShowDescription = false
	st := d.Styles
	st.NormalTitle = lipgloss.NewStyle().Foreground(textC).Padding(0, 0, 0, 1)
	st.SelectedTitle = lipgloss.NewStyle().Foreground(selFg).Background(selBg).Padding(0, 0, 0, 1)
	st.DimmedTitle = lipgloss.NewStyle().Foreground(dimC).Padding(0, 0, 0, 1)
	d.Styles = st
	return d
}

// panel wraps content in a single-line border with the title embedded in the
// top border, filling exactly width×height cells (lazydocker-style). The
// active panel gets the green border; inactive panels get a dim one.
func panel(title, content string, width, height int, active bool) string {
	if width < 3 {
		width = 3
	}
	if height < 2 {
		height = 2
	}
	innerW := width - 2
	innerH := height - 2

	border := borderInactive
	if active {
		border = borderActive
	}
	bc := lipgloss.NewStyle().Foreground(border)
	side := bc.Render("│")

	t := " " + title + " "
	if lipgloss.Width(t) > innerW {
		t = truncateWidth(t, innerW)
	}
	top := bc.Render("┌" + t + strings.Repeat("─", innerW-lipgloss.Width(t)) + "┐")
	bottom := bc.Render("└" + strings.Repeat("─", innerW) + "┘")
	lines := strings.Split(content, "\n")
	rows := make([]string, 0, innerH)
	for i := range innerH {
		if i < len(lines) {
			rows = append(rows, side+padWidth(lines[i], innerW)+side)
		} else {
			rows = append(rows, side+strings.Repeat(" ", innerW)+side)
		}
	}
	return top + "\n" + strings.Join(rows, "\n") + "\n" + bottom
}

// padWidth pads s with trailing spaces to w display columns. Callers size
// content to fit, so wider lines are left untouched rather than truncated
// (truncation would corrupt ANSI styling).
func padWidth(s string, w int) string {
	if n := lipgloss.Width(s); n < w {
		return s + strings.Repeat(" ", w-n)
	}
	return s
}
