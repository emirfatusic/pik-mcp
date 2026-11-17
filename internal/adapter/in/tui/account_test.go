package tui

import (
	"context"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/mustafaGlobal/pik-mcp/internal/core/domain"
)

type authStubGateway struct {
	stubGateway
	status      domain.AuthStatus
	profile     domain.UserProfile
	loginCalls  int
	logoutCalls int
	lastUser    string
	lastPass    string
}

func (g *authStubGateway) Login(_ context.Context, username, password, _ string) (domain.AuthStatus, error) {
	g.loginCalls++
	g.lastUser = username
	g.lastPass = password
	g.status = domain.AuthStatus{
		Authenticated: true,
		Source:        domain.AuthSourceMemory,
		Username:      username,
		Profile:       &g.profile,
	}
	return g.status, nil
}

func (g *authStubGateway) Logout(context.Context) error {
	g.logoutCalls++
	g.status = domain.AuthStatus{Authenticated: false, Source: domain.AuthSourceNone}
	return nil
}

func (g *authStubGateway) AuthStatus(_ context.Context, _ bool) (domain.AuthStatus, error) {
	return g.status, nil
}

func (g *authStubGateway) Me(context.Context) (domain.UserProfile, error) {
	return g.profile, nil
}

func typeRunes(m Model, s string) Model {
	for _, r := range s {
		next, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
		m = next.(Model)
	}
	return m
}

func runNonTickCmds(m Model, cmd tea.Cmd) Model {
	if cmd == nil {
		return m
	}
	msg := cmd()
	switch v := msg.(type) {
	case tea.BatchMsg:
		for _, sub := range v {
			m = runNonTickCmds(m, sub)
		}
		return m
	case accountStatusMsg, accountLoginMsg, accountLogoutMsg:
		next, nextCmd := m.Update(v)
		return runNonTickCmds(next.(Model), nextCmd)
	default:
		return m
	}
}

func TestTUIAccountTabLoginAndLogout(t *testing.T) {
	credit := 22.5
	gw := &authStubGateway{
		status: domain.AuthStatus{Authenticated: false, Source: domain.AuthSourceNone},
		profile: domain.UserProfile{
			ID:       9,
			Username: "qazjk",
			Type:     "private",
			Email:    "qaz@example.ba",
			Credit:   &credit,
		},
	}

	m := newModel(context.Background(), gw)
	updated, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	m = updated.(Model)

	// Guest badge in header.
	if v := m.View(); !strings.Contains(v, "guest") || !strings.Contains(v, "Account") {
		t.Fatalf("expected guest badge and Account tab in view:\n%s", v)
	}

	// Switch to Account tab via Tab.
	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyTab})
	m = updated.(Model)
	if m.tab != tabAccount {
		t.Fatalf("expected tabAccount, got %v", m.tab)
	}

	// Typing 'q', 'j', 'k', '?' into username/password must NOT quit or open help.
	m = typeRunes(m, "qazjk")
	if m.helpOpen {
		t.Fatal("typing into username should not open help")
	}
	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter}) // move to password
	m = updated.(Model)
	if gw.loginCalls != 0 || m.account.focus != accFieldPassword {
		t.Fatalf("expected Enter in username to focus password without submitting, calls=%d focus=%v", gw.loginCalls, m.account.focus)
	}

	m = typeRunes(m, "pass?qjk")
	if m.helpOpen {
		t.Fatal("typing '?' in password must not open help")
	}
	if v := m.View(); strings.Contains(v, "pass?qjk") {
		t.Fatalf("raw password must not appear in rendered view:\n%s", v)
	}

	// Submit login.
	updated, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = updated.(Model)
	if cmd == nil {
		t.Fatal("expected login command on Enter in password field")
	}
	m = runNonTickCmds(m, cmd)

	if gw.loginCalls != 1 || gw.lastUser != "qazjk" || gw.lastPass != "pass?qjk" {
		t.Fatalf("unexpected login call: calls=%d user=%q pass=%q", gw.loginCalls, gw.lastUser, gw.lastPass)
	}

	v := m.View()
	for _, want := range []string{"@qazjk", "22.50 KM", "qaz@example.ba", "Logout"} {
		if !strings.Contains(v, want) {
			t.Errorf("authenticated Account view missing %q:\n%s", want, v)
		}
	}

	// Move to Logout button and activate.
	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyRight})
	m = updated.(Model)
	updated, cmd = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = updated.(Model)
	if cmd == nil {
		t.Fatal("expected logout command")
	}
	m = runNonTickCmds(m, cmd)
	if gw.logoutCalls != 1 {
		t.Fatalf("expected 1 logout call, got %d", gw.logoutCalls)
	}
	if v := m.View(); !strings.Contains(v, "guest") || !strings.Contains(v, "Sign In") {
		t.Fatalf("expected guest state and Sign In form after logout:\n%s", v)
	}
}
