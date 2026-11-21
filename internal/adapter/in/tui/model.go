package tui

import (
	"context"
	"errors"
	"fmt"

	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/bubbles/spinner"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/mustafaGlobal/pik-mcp/internal/core/port"
)

// Run starts the interactive TUI and blocks until the user quits.
func Run(ctx context.Context, gateway port.OlxGateway) error {
	// Resolve the terminal's light/dark background once, before Bubble Tea
	// starts reading stdin, so adaptive colors are correct and termenv's
	// background query can't race the input loop.
	lipgloss.HasDarkBackground()

	p := tea.NewProgram(newModel(ctx, gateway), tea.WithAltScreen())
	_, err := p.Run()
	if err != nil && !errors.Is(err, tea.ErrProgramKilled) {
		return fmt.Errorf("tui: %w", err)
	}
	return nil
}

type tabID int

type switchTabMsg struct {
	delta int
}

const (
	tabSearch tabID = iota
	tabAccount
	tabMCP
	tabCount
)

func (t tabID) name() string {
	switch t {
	case tabSearch:
		return "Search"
	case tabAccount:
		return "Account"
	case tabMCP:
		return "MCP"
	}
	return "?"
}

// Model is the root Bubble Tea model: three tabs (Search, Account, MCP), a
// shared help overlay and a status bar.
type Model struct {
	ctx     context.Context
	gateway port.OlxGateway
	width   int
	height  int

	tab     tabID
	search  searchModel
	account accountModel
	mcp     mcpModel

	spinner  spinner.Model
	helpOpen bool
}

func newModel(ctx context.Context, gateway port.OlxGateway) Model {
	s := spinner.New()
	s.Spinner = spinner.Dot
	s.Style = styleAccent
	return Model{
		ctx:     ctx,
		gateway: gateway,
		search:  newSearchModel(ctx, gateway),
		account: newAccountModel(ctx, gateway),
		mcp:     newMCPModel(),
		spinner: s,
	}
}

func (m Model) Init() tea.Cmd {
	return tea.Batch(m.spinner.Tick, m.account.loadStatusCmd(true), loadWatchesCmd())
}

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.search.resize(msg.Width, msg.Height-2)
		m.account.resize(msg.Width, msg.Height-2)
		m.mcp.resize(msg.Width, msg.Height-2)
		var cmds []tea.Cmd
		if c := m.search.resizeDebounceCmd(); c != nil {
			cmds = append(cmds, c)
		}
		if c := m.account.resizeDebounceCmd(); c != nil {
			cmds = append(cmds, c)
		}
		return m, tea.Batch(cmds...)

	case imagePreviewMsg:
		var cmd tea.Cmd
		if msg.target == imageTargetSearchDetail {
			m.search, cmd = m.search.Update(msg)
		} else {
			m.account, cmd = m.account.Update(msg)
		}
		return m, cmd

	case imageResizeDebounceMsg:
		var cmd tea.Cmd
		if msg.target == imageTargetSearchDetail {
			m.search, cmd = m.search.Update(msg)
		} else {
			m.account, cmd = m.account.Update(msg)
		}
		return m, cmd

	case switchTabMsg:
		m.tab = (m.tab + tabID(msg.delta) + tabCount) % tabCount
		return m, nil

	case accountStatusMsg, accountLoginMsg, accountLogoutMsg,
		accountInventoryMsg, accountQuotasMsg, accountDetailMsg, accountPriceHintMsg, accountMutationMsg,
		editorDetailLoadedMsg, editorCategoryDetailMsg, editorCategorySearchMsg,
		editorCreateOrUpdateMsg, editorImageUploadedMsg, editorPublishedMsg:
		var cmd tea.Cmd
		m.account, cmd = m.account.Update(msg)
		m.mcp.profile = m.account.activeProfile()
		return m, cmd

	case watchesLoadedMsg, watchSavedMsg, watchRunOneMsg, watchRunAllMsg, watchSeenMsg, watchRemovedMsg, searchPriceHintMsg:
		var cmd tea.Cmd
		m.search, cmd = m.search.Update(msg)
		return m, cmd

	case tea.KeyMsg:
		if key.Matches(msg, keys.forceQuit) {
			return m.quit()
		}
		if m.helpOpen {
			if key.Matches(msg, keys.help, keys.back, keys.quit) {
				m.helpOpen = false
			}
			return m, nil
		}
		if key.Matches(msg, keys.help) && m.quittable() {
			m.helpOpen = true
			return m, nil
		}
		if key.Matches(msg, keys.tabNext) {
			if m.tab == tabAccount && m.account.capturesTab() {
				var cmd tea.Cmd
				m.account, cmd = m.account.Update(msg)
				return m, cmd
			}
			if m.tab == tabAccount && m.account.hasUnsavedEditorChanges() {
				m.account.inv.editor.requestTabSwitch(1)
				return m, nil
			}
			m.tab = (m.tab + 1) % tabCount
			return m, nil
		}
		if key.Matches(msg, keys.tabPrev) {
			if m.tab == tabAccount && m.account.hasUnsavedEditorChanges() {
				m.account.inv.editor.requestTabSwitch(-1)
				return m, nil
			}
			m.tab = (m.tab + tabCount - 1) % tabCount
			return m, nil
		}
		if key.Matches(msg, keys.quit) && m.quittable() {
			return m.quit()
		}

	case spinner.TickMsg:
		var cmd tea.Cmd
		m.spinner, cmd = m.spinner.Update(msg)
		return m, cmd
	}

	var cmd tea.Cmd
	switch m.tab {
	case tabSearch:
		m.search, cmd = m.search.Update(msg)
	case tabAccount:
		m.account, cmd = m.account.Update(msg)
	case tabMCP:
		m.mcp, cmd = m.mcp.Update(msg)
	}
	return m, tea.Batch(cmd, m.spinner.Tick)
}

// quit stops any running MCP server and exits.
func (m Model) quit() (tea.Model, tea.Cmd) {
	m.mcp.stop()
	return m, tea.Quit
}

// quittable reports whether pressing q should quit: never while typing in a
// text input (where q is a character).
func (m Model) quittable() bool {
	switch m.tab {
	case tabSearch:
		return m.search.quittable()
	case tabAccount:
		return m.account.quittable()
	default:
		return m.mcp.quittable()
	}
}

func (m Model) View() string {
	if m.width < 40 || m.height < 10 {
		return styleWarn.Render("terminal too small — resize to at least 40x10")
	}
	body := m.tabView()
	if m.helpOpen {
		body = m.helpView()
	}
	return lipgloss.JoinVertical(lipgloss.Left, m.tabBar(), body, m.statusBar())
}

func (m Model) tabView() string {
	switch m.tab {
	case tabSearch:
		return m.search.View(m.width, m.height-2)
	case tabAccount:
		return m.account.View(m.width, m.height-2)
	default:
		return m.mcp.View(m.width, m.height-2)
	}
}
func (m Model) tabBar() string {
	wordmark := styleAccent.Render("▚ OLX.ba")
	left := wordmark
	if m.account.hasAuth {
		left = lipgloss.JoinHorizontal(lipgloss.Left, wordmark, "  ", m.account.headerBadge())
	}
	var tabs []string
	for i := range int(tabCount) {
		t := tabID(i)
		if t == m.tab {
			tabs = append(tabs, pillSelected.Render(t.name()))
		} else {
			tabs = append(tabs, pillPlain.Render(t.name()))
		}
	}
	right := lipgloss.JoinHorizontal(lipgloss.Left, tabs...)
	gapW := m.width - lipgloss.Width(left) - lipgloss.Width(right)
	if gapW < 1 {
		gapW = 1
	}
	gap := lipgloss.NewStyle().Width(gapW).Render("")
	return lipgloss.JoinHorizontal(lipgloss.Left, left, gap, right)
}

func (m Model) statusBar() string {
	var left, right string
	switch m.tab {
	case tabSearch:
		left, right = m.search.hints(), m.search.status()
	case tabAccount:
		left, right = m.account.hints(), m.account.statusText()
	default:
		left, right = m.mcp.hints(), m.mcp.statusText()
	}
	if right == "" {
		return styleHint.Render(left)
	}
	gapW := m.width - lipgloss.Width(left) - lipgloss.Width(right)
	if gapW < 1 {
		gapW = 1
	}
	gap := lipgloss.NewStyle().Width(gapW).Render("")
	return lipgloss.JoinHorizontal(lipgloss.Left, styleHint.Render(left), gap, right)
}

// helpView lists the keybindings of the current context.
func (m Model) helpView() string {
	groups := [][2]string{
		{"global", "q quit · ctrl+c force quit · ? close · tab/shift+tab switch tab"},
	}
	switch m.tab {
	case tabSearch:
		groups = append(groups, m.search.help()...)
	case tabAccount:
		groups = append(groups, m.account.help()...)
	default:
		groups = append(groups, m.mcp.help()...)
	}
	var lines []string
	lines = append(lines, styleTitle.Render("Help"), "")
	for _, g := range groups {
		lines = append(lines, styleAccent.Render(g[0]))
		lines = append(lines, styleDim.Render("  "+truncateWidth(g[1], m.width-6)))
	}
	return panel("Help", lipgloss.JoinVertical(lipgloss.Left, lines...), m.width, m.height-2, true)
}
