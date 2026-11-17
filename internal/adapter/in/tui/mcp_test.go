package tui

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

func TestMCPConfigEnableWritesArgsAndPersistence(t *testing.T) {
	path := filepath.Join(t.TempDir(), "olx-ba", "tui.json")
	cfg := mcpConfig{
		Transport:    "http",
		Address:      ":9090",
		Token:        "secret",
		OAuth:        true,
		Tunnel:       false,
		EnableWrites: true,
	}
	if err := saveConfigTo(path, cfg); err != nil {
		t.Fatalf("saveConfigTo: %v", err)
	}
	got, err := loadConfigFrom(path)
	if err != nil {
		t.Fatalf("loadConfigFrom: %v", err)
	}
	if !got.EnableWrites || got.Address != ":9090" || !got.OAuth {
		t.Fatalf("unexpected reloaded config: %+v", got)
	}

	wantHTTP := []string{"mcp", "--http", ":9090", "--token", "secret", "--oauth", "--enable-writes"}
	if args := got.args(); !slices.Equal(args, wantHTTP) {
		t.Fatalf("http args: want %v, got %v", wantHTTP, args)
	}

	stdio := mcpConfig{Transport: "stdio", EnableWrites: true}
	wantStdio := []string{"mcp", "--enable-writes"}
	if args := stdio.args(); !slices.Equal(args, wantStdio) {
		t.Fatalf("stdio args: want %v, got %v", wantStdio, args)
	}
}

func TestMCPModelEnableWritesToggleAndRender(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	m := newMCPModel()
	m.setFocus(mcpFieldEnableWrites)
	if m.cfg.EnableWrites {
		t.Fatal("expected EnableWrites false by default")
	}

	// Space toggles EnableWrites on.
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{' '}})
	if !m.cfg.EnableWrites {
		t.Fatal("expected Space to enable EnableWrites")
	}
	view := m.View(100, 30)
	if !strings.Contains(view, "Writes") || !strings.Contains(view, "[x]") {
		t.Fatalf("expected checked Writes row in MCP view:\n%s", view)
	}

	// Enter toggles EnableWrites back off.
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if m.cfg.EnableWrites {
		t.Fatal("expected Enter to disable EnableWrites")
	}

	// Left/right also toggles EnableWrites.
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyRight})
	if !m.cfg.EnableWrites {
		t.Fatal("expected Right to enable EnableWrites")
	}
}
