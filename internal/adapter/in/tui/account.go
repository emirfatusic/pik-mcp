package tui

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/mustafaGlobal/pik-mcp/internal/core/domain"
	"github.com/mustafaGlobal/pik-mcp/internal/core/port"
)

type accountField int

const (
	accFieldUsername accountField = iota
	accFieldPassword
	accFieldLogin
	accFieldRefresh
	accFieldLogout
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
// masked terminal sign-in form, and logout control.
type accountModel struct {
	ctx     context.Context
	gateway port.OlxGateway
	authGw  port.OlxAuthGateway
	hasAuth bool

	status domain.AuthStatus
	focus  accountField

	username textinput.Model
	password textinput.Model

	loading bool
	err     string
	info    string
}

func newAccountModel(ctx context.Context, gateway port.OlxGateway) accountModel {
	ag, hasAuth := port.AsAuthGateway(gateway)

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
		ctx:      ctx,
		gateway:  gateway,
		authGw:   ag,
		hasAuth:  hasAuth,
		focus:    accFieldUsername,
		username: u,
		password: p,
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

func (m *accountModel) resize(int, int) {}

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
		return m, nil

	case accountLogoutMsg:
		m.loading = false
		if msg.err != "" {
			m.err = msg.err
			return m, nil
		}
		m.err = ""
		m.info = "logged out (local auth.json cleared)"
		m.status = domain.AuthStatus{
			Authenticated: false,
			Source:        domain.AuthSourceNone,
			ConfigPath:    m.status.ConfigPath,
		}
		m.syncFocusForState()
		return m, m.loadStatusCmd(false)

	case tea.KeyMsg:
		if m.loading {
			return m, nil
		}
		typing := m.isTyping()
		switch {
		case msg.Type == tea.KeyUp || (!typing && key.Matches(msg, keys.up)):
			m.focusPrev()
			return m, nil
		case msg.Type == tea.KeyDown || (!typing && key.Matches(msg, keys.down)):
			m.focusNext()
			return m, nil
		case !typing && key.Matches(msg, keys.left):
			if m.status.Authenticated {
				m.focus = accFieldRefresh
			}
			return m, nil
		case !typing && key.Matches(msg, keys.right):
			if m.status.Authenticated {
				m.focus = accFieldLogout
			}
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
	return m, m.loadStatusCmd(true)
}

func (m *accountModel) syncFocusForState() {
	if m.status.Authenticated {
		if m.focus != accFieldRefresh && m.focus != accFieldLogout {
			m.setFocus(accFieldRefresh)
		} else {
			m.applyTextFocus()
		}
		return
	}
	if m.focus == accFieldRefresh || m.focus == accFieldLogout {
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
	return !m.isTyping()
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

func (m accountModel) headerBadge() string {
	if m.status.Authenticated {
		return styleAccent.Render("● @" + m.displayUsername())
	}
	if m.status.Source != "" && m.status.Source != domain.AuthSourceNone && m.status.Error != "" {
		return styleWarn.Render("● auth error")
	}
	return styleDim.Render("○ guest")
}

func (m accountModel) hints() string {
	if m.isTyping() {
		return "↑/↓ field · enter submit · tab switch tab"
	}
	if m.status.Authenticated {
		return "←/→ or ↑/↓ select · enter activate · r refresh · ? help"
	}
	return "↑/↓ move · enter sign in · r refresh · ? help"
}

func (m accountModel) statusText() string {
	if m.loading {
		return styleAccent.Render("● contacting OLX.ba…")
	}
	if m.err != "" {
		return styleError.Render(truncateWidth(m.err, 90))
	}
	if m.info != "" {
		return styleDim.Render(truncateWidth(m.info, 90))
	}
	return ""
}

func (m accountModel) help() [][2]string {
	return [][2]string{
		{"account", "↑/↓ move · enter sign in / activate · r refresh /me · ? help"},
	}
}

func (m accountModel) View(width, height int) string {
	if !m.hasAuth {
		return panel("Account", styleDim.Render("Configured gateway does not support OLX.ba authentication."), width, height, true)
	}

	statusContent := m.statusView(width - 2)
	statusH := lipgloss.Height(statusContent) + 2
	if statusH > height-4 && !m.status.Authenticated {
		statusH = max(5, height/2)
	}

	if m.status.Authenticated {
		return panel("Account", statusContent, width, height, true)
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

	rows := []string{
		lipgloss.JoinHorizontal(lipgloss.Left, m.accLabel("Username", accFieldUsername), " ", m.username.View()),
		lipgloss.JoinHorizontal(lipgloss.Left, m.accLabel("Password", accFieldPassword), " ", m.password.View()),
		"",
		loginBtn,
		"",
		styleDim.Render(truncateWidth("Token is stored in auth.json (0600). Raw passwords are never saved.", width)),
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
