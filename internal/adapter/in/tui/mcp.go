package tui

import (
	"bufio"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"strings"

	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

// mcpField identifies one focusable control of the MCP tab.
type mcpField int

const (
	mcpFieldTransport mcpField = iota
	mcpFieldAddress
	mcpFieldToken
	mcpFieldOAuth
	mcpFieldTunnel
	mcpFieldEnableWrites
	mcpFieldSave
	mcpFieldStart
	mcpFieldLogs
	mcpFieldCount
)

// mcpModel is the MCP tab: server settings, a start/stop control and a
// streaming console with the server's log output.
type mcpModel struct {
	cfg   mcpConfig
	focus mcpField

	addr  textinput.Model
	token textinput.Model

	running bool
	status  string
	err     string
	proc    *mcpProcess
	logs    []string
	logSel  int // index of the last visible log line; -1 = follow bottom
	profile string
}

// logLineMsg is one line of server output.
type logLineMsg struct{ text string }

// procDoneMsg signals that the server process has exited.
type procDoneMsg struct{}

func newMCPModel() mcpModel {
	cfg, err := loadConfig()
	m := mcpModel{cfg: cfg, focus: mcpFieldTransport, logSel: -1}

	m.addr = textinput.New()
	m.addr.Placeholder = ":8080"
	m.addr.CharLimit = 40
	m.addr.Width = 20
	styleInput(&m.addr)
	m.addr.SetValue(cfg.Address)

	m.token = textinput.New()
	m.token.Placeholder = "empty = auto-generate"
	m.token.CharLimit = 64
	m.token.Width = 32
	styleInput(&m.token)
	m.token.SetValue(cfg.Token)

	if err != nil {
		m.err = "config: " + err.Error()
	}
	return m
}

func (m mcpModel) Update(msg tea.Msg) (mcpModel, tea.Cmd) {
	switch msg := msg.(type) {
	case logLineMsg:
		m.logs = append(m.logs, msg.text)
		if len(m.logs) > 1000 {
			m.logs = m.logs[len(m.logs)-1000:]
		}
		if m.logSel == -1 {
			m.logSel = len(m.logs) - 1
		}
		var cmd tea.Cmd
		if m.proc != nil {
			cmd = m.proc.read()
		}
		return m, cmd

	case procDoneMsg:
		m.running = false
		m.proc = nil
		m.status = "stopped"
		return m, nil

	case tea.KeyMsg:
		switch {
		case key.Matches(msg, keys.up):
			if m.focus == mcpFieldLogs {
				m.logUp()
			} else {
				m.focusPrev()
			}
		case key.Matches(msg, keys.down):
			if m.focus == mcpFieldLogs {
				m.logDown()
			} else {
				m.focusNext()
			}
		case key.Matches(msg, keys.left):
			if m.cycle(-1) {
				return m, nil
			}
		case key.Matches(msg, keys.right):
			if m.cycle(1) {
				return m, nil
			}
		case key.Matches(msg, keys.toggle):
			if m.toggleFocused() {
				return m, nil
			}
		case key.Matches(msg, keys.save):
			return m.save()
		case key.Matches(msg, keys.stop) && m.running:
			m.stop()
			return m, nil
		case key.Matches(msg, keys.enter):
			switch m.focus {
			case mcpFieldTransport:
				m.cycleTransport(1)
				return m, nil
			case mcpFieldOAuth:
				m.cfg.OAuth = !m.cfg.OAuth
				return m, nil
			case mcpFieldTunnel:
				m.cfg.Tunnel = !m.cfg.Tunnel
				return m, nil
			case mcpFieldEnableWrites:
				m.cfg.EnableWrites = !m.cfg.EnableWrites
				return m, nil
			case mcpFieldAddress:
				m.focus = mcpFieldToken
				m.applyTextFocus()
				return m, nil
			case mcpFieldToken:
				m.focus = mcpFieldOAuth
				m.applyTextFocus()
				return m, nil
			case mcpFieldSave:
				return m.save()
			case mcpFieldStart:
				if m.running {
					m.stop()
					return m, nil
				}
				return m.start()
			case mcpFieldLogs:
				m.focus = mcpFieldStart
				m.applyTextFocus()
				return m, nil
			}
		}
	}

	var cmd tea.Cmd
	switch m.focus {
	case mcpFieldAddress:
		m.addr, cmd = m.addr.Update(msg)
		m.cfg.Address = m.addr.Value()
	case mcpFieldToken:
		m.token, cmd = m.token.Update(msg)
		m.cfg.Token = m.token.Value()
	}
	return m, cmd
}

func (m *mcpModel) focusNext() { m.setFocus((m.focus + 1) % mcpFieldCount) }
func (m *mcpModel) focusPrev() { m.setFocus((m.focus + mcpFieldCount - 1) % mcpFieldCount) }

func (m *mcpModel) setFocus(n mcpField) {
	m.focus = n
	m.applyTextFocus()
}

func (m *mcpModel) applyTextFocus() {
	m.addr.Blur()
	m.token.Blur()
	if m.focus == mcpFieldAddress {
		m.addr.Focus() //nolint:errcheck // blink cmd is cosmetic
	}
	if m.focus == mcpFieldToken {
		m.token.Focus() //nolint:errcheck
	}
}

// cycle handles left/right on the transport row and checkboxes.
func (m *mcpModel) cycle(dir int) bool {
	switch m.focus {
	case mcpFieldTransport:
		m.cycleTransport(dir)
		return true
	case mcpFieldOAuth:
		m.cfg.OAuth = !m.cfg.OAuth
		return true
	case mcpFieldTunnel:
		m.cfg.Tunnel = !m.cfg.Tunnel
		return true
	case mcpFieldEnableWrites:
		m.cfg.EnableWrites = !m.cfg.EnableWrites
		return true
	}
	return false
}

// resize keeps the MCP tab layout-independent; View derives sizes from its
// arguments, so nothing is stored here.
func (m *mcpModel) resize(int, int) {}

func (m *mcpModel) cycleTransport(dir int) {
	if m.cfg.Transport == "http" {
		if dir < 0 {
			m.cfg.Transport = "stdio"
		}
		return
	}
	if dir > 0 {
		m.cfg.Transport = "http"
	}
}

func (m *mcpModel) toggleFocused() bool {
	switch m.focus {
	case mcpFieldOAuth:
		m.cfg.OAuth = !m.cfg.OAuth
		return true
	case mcpFieldTunnel:
		m.cfg.Tunnel = !m.cfg.Tunnel
		return true
	case mcpFieldEnableWrites:
		m.cfg.EnableWrites = !m.cfg.EnableWrites
		return true
	}
	return false
}

func (m mcpModel) save() (mcpModel, tea.Cmd) {
	if err := saveConfig(m.cfg); err != nil {
		m.err = "save: " + err.Error()
		m.status = ""
		return m, nil
	}
	m.err = ""
	m.status = "settings saved to " + configPathString()
	return m, nil
}

func (m mcpModel) start() (mcpModel, tea.Cmd) {
	if m.cfg.Transport == "stdio" {
		m.err = "stdio can't run inside the TUI — run `pik mcp` in another terminal"
		m.logs = append(m.logs, "hint: stdio transport takes over this terminal; run `pik mcp` elsewhere")
		m.logSel = len(m.logs) - 1
		return m, nil
	}
	if msg := validateHTTP(m.cfg); msg != "" {
		m.err = msg
		return m, nil
	}
	if err := saveConfig(m.cfg); err != nil {
		m.err = "save: " + err.Error()
		return m, nil
	}
	args := m.cfg.args()
	if p := strings.TrimSpace(m.profile); p != "" && p != "default" {
		args = append(args, "--profile", p)
	}
	p, err := startMCPProcess(args)
	if err != nil {
		m.err = "start: " + err.Error()
		return m, nil
	}
	m.proc = p
	m.running = true
	m.err = ""
	m.status = "starting…"
	m.logs = nil
	m.logSel = -1
	return m, p.read()
}

// validateHTTP mirrors the checks of `pik mcp` for HTTP mode.
func validateHTTP(c mcpConfig) string {
	if c.Address == "" {
		return "http address required (e.g. :8080)"
	}
	if _, _, err := net.SplitHostPort(c.Address); err != nil {
		return "http address must be a listen address like :8080"
	}
	return ""
}

// stop kills the running server. The final state is reported asynchronously
// via procDoneMsg.
func (m *mcpModel) stop() {
	if m.proc == nil {
		return
	}
	m.proc.stop()
	m.status = "stopping…"
}

// quittable reports whether q may quit while the MCP tab is active.
func (m mcpModel) quittable() bool {
	return m.focus != mcpFieldAddress && m.focus != mcpFieldToken
}

func (m mcpModel) hints() string {
	if m.running {
		return "enter stop · s stop · ctrl+s save · ? help"
	}
	if m.focus == mcpFieldLogs {
		return "↑/↓ scroll · enter back to controls · ? help"
	}
	return "↑/↓ move · enter activate · space toggle · ctrl+s save · ? help"
}

func (m mcpModel) statusText() string {
	if m.err != "" {
		return styleError.Render(truncateWidth(m.err, 100))
	}
	if m.running {
		return styleAccent.Render("● running")
	}
	if m.status != "" {
		return styleDim.Render(m.status)
	}
	return ""
}

func (m mcpModel) help() [][2]string {
	return [][2]string{
		{"mcp", "↑/↓ move · enter activate · ←/→ or space toggle · ctrl+s save · s stop server"},
		{"console", "↑/↓ scroll · enter back to controls"},
	}
}

func (m mcpModel) View(width, height int) string {
	rows := []string{
		m.transportRow(width - 2),
		m.textRow("Address", &m.addr, mcpFieldAddress, width-2),
		m.textRow("Token", &m.token, mcpFieldToken, width-2),
		m.checkRow("OAuth", m.cfg.OAuth, mcpFieldOAuth, "OAuth 2.0 (PKCE) — clients authorize in the browser", width-2),
		m.checkRow("Tunnel", m.cfg.Tunnel, mcpFieldTunnel, "expose --http via cloudflared quick tunnel", width-2),
		m.checkRow("Writes", m.cfg.EnableWrites, mcpFieldEnableWrites, "expose seller write/mutation MCP tools (--enable-writes)", width-2),
		m.buttonsRow(width - 2),
	}
	settings := lipgloss.JoinVertical(lipgloss.Left, rows...)
	settingsH := lipgloss.Height(settings) + 2 // + border

	consoleH := height - settingsH
	if consoleH < 3 {
		consoleH = 3
	}

	settingsActive := m.focus != mcpFieldLogs
	consoleActive := m.focus == mcpFieldLogs
	settingsPanel := panel("Settings", settings, width, settingsH, settingsActive)
	consolePanel := panel("Console", m.consoleView(width-2, consoleH-2), width, consoleH, consoleActive)
	return lipgloss.JoinVertical(lipgloss.Left, settingsPanel, consolePanel)
}

func (m mcpModel) rowLabel(label string, field mcpField) string {
	if m.focus == field {
		return styleAccent.Render(fmt.Sprintf("%-10s", label))
	}
	return styleLabel.Render(fmt.Sprintf("%-10s", label))
}

func (m mcpModel) transportRow(width int) string {
	var cells []string
	for _, o := range []struct {
		label string
		value string
	}{{"stdio", "stdio"}, {"http", "http"}} {
		if m.cfg.Transport == o.value {
			cells = append(cells, pillSelected.Render(o.label))
		} else {
			cells = append(cells, pillPlain.Render(o.label))
		}
	}
	return lipgloss.JoinHorizontal(lipgloss.Left, m.rowLabel("Transport", mcpFieldTransport), " ", lipgloss.JoinHorizontal(lipgloss.Left, cells...))
}

func (m mcpModel) textRow(label string, in *textinput.Model, field mcpField, width int) string {
	dim := m.cfg.Transport != "http" && (field == mcpFieldAddress || field == mcpFieldToken)
	in.Width = max(width-16, 12)
	v := in.View()
	if dim {
		v = styleDim.Render(v)
	}
	return lipgloss.JoinHorizontal(lipgloss.Left, m.rowLabel(label, field), " ", v)
}

func (m mcpModel) checkRow(label string, checked bool, field mcpField, desc string, width int) string {
	dim := m.cfg.Transport != "http" && field != mcpFieldEnableWrites
	box := "[ ]"
	if checked {
		box = "[x]"
	}
	boxStyle := styleValue
	if dim {
		boxStyle = styleDim
	}
	d := styleDim.Render(desc)
	return lipgloss.JoinHorizontal(lipgloss.Left, m.rowLabel(label, field), " ", boxStyle.Render(box), "  ", d)
}

func (m mcpModel) buttonsRow(width int) string {
	var save, start string
	if m.focus == mcpFieldSave {
		save = buttonFocus.Render("Save")
	} else {
		save = buttonPlain.Render("Save")
	}
	label := "Start"
	if m.running {
		label = "Stop"
	}
	if m.focus == mcpFieldStart {
		start = buttonFocus.Render(label)
	} else if m.running {
		start = styleError.Render(" [" + label + "]")
	} else {
		start = buttonPlain.Render(label)
	}
	return lipgloss.JoinHorizontal(lipgloss.Left, save, "  ", start)
}

// logUp/logDown scroll the console. -1 means "follow the bottom".
func (m *mcpModel) logUp() {
	if len(m.logs) == 0 {
		return
	}
	if m.logSel == -1 {
		m.logSel = len(m.logs) - 2
		if m.logSel < 0 {
			m.logSel = 0
		}
		return
	}
	if m.logSel > 0 {
		m.logSel--
	}
}

func (m *mcpModel) logDown() {
	if len(m.logs) == 0 {
		return
	}
	if m.logSel == -1 {
		return
	}
	if m.logSel >= len(m.logs)-2 {
		m.logSel = -1
	} else {
		m.logSel++
	}
}

func (m mcpModel) consoleView(width, height int) string {
	if len(m.logs) == 0 {
		hint := "server logs appear here"
		if m.cfg.Transport == "stdio" {
			hint = "stdio can't run inside the TUI — run `pik mcp` in another terminal"
		}
		return lipgloss.Place(width, height, lipgloss.Center, lipgloss.Center, styleDim.Render(hint))
	}
	sel := m.logSel
	if sel < 0 {
		sel = len(m.logs) - 1
	}
	start := max(0, sel-height+1)
	lines := m.logs[start:min(sel+1, len(m.logs))]
	padded := make([]string, 0, height)
	for _, l := range lines {
		padded = append(padded, truncateWidth(l, width))
	}
	for len(padded) < height {
		padded = append(padded, "")
	}
	return lipgloss.JoinVertical(lipgloss.Left, padded...)
}

func configPathString() string {
	p, err := configPath()
	if err != nil {
		return "?"
	}
	return p
}

// mcpProcess is a running `pik mcp` subprocess with its combined output
// streamed line by line into ch.
type mcpProcess struct {
	cmd *exec.Cmd
	ch  chan logMsg
}

type logMsg struct {
	text string
	done bool
}

// startMCPProcess re-executes the current binary with the MCP server flags.
// Combined stdout/stderr flows into the returned channel; a final done entry
// is sent when the process exits, then the channel closes.
func startMCPProcess(args []string) (*mcpProcess, error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	cmd := exec.Command(exe, args...)
	pr, pw := io.Pipe()
	cmd.Stdout = pw
	cmd.Stderr = pw
	if err := cmd.Start(); err != nil {
		pr.Close()
		pw.Close()
		return nil, err
	}
	p := &mcpProcess{cmd: cmd, ch: make(chan logMsg, 256)}
	go func() {
		sc := bufio.NewScanner(pr)
		for sc.Scan() {
			p.ch <- logMsg{text: sc.Text()}
		}
		cmd.Wait() //nolint:errcheck // exit reason is carried by the done marker
		pw.Close()
		p.ch <- logMsg{done: true}
		close(p.ch)
	}()
	return p, nil
}

// read returns the command that consumes the next log entry.
func (p *mcpProcess) read() tea.Cmd {
	return func() tea.Msg {
		m, ok := <-p.ch
		if !ok || m.done {
			return procDoneMsg{}
		}
		return logLineMsg{text: m.text}
	}
}

// stop kills the process; the reader goroutine reports procDoneMsg.
func (p *mcpProcess) stop() {
	if p.cmd.Process != nil {
		_ = p.cmd.Process.Kill()
	}
}
