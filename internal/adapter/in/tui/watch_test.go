package tui

import (
	"context"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/mustafaGlobal/pik-mcp/internal/core/domain"
	"github.com/mustafaGlobal/pik-mcp/internal/core/service"
)

type watchTUIGateway struct {
	stubGateway
	ads    []domain.Ad
	detail domain.ListingDetail
}

func (g *watchTUIGateway) SearchAds(context.Context, domain.SearchQuery) (domain.SearchResult, error) {
	return domain.SearchResult{
		Ads:  g.ads,
		Meta: domain.SearchMeta{Total: len(g.ads), LastPage: 1, CurrentPage: 1, PerPage: 40},
	}, nil
}

func (g *watchTUIGateway) Listing(_ context.Context, id int) (domain.ListingDetail, error) {
	d := g.detail
	d.ID = id
	return d, nil
}

func runWatchCmds(m Model, cmd tea.Cmd) Model {
	if cmd == nil {
		return m
	}
	msg := cmd()
	switch v := msg.(type) {
	case tea.BatchMsg:
		for _, sub := range v {
			m = runWatchCmds(m, sub)
		}
		return m
	case watchesLoadedMsg, watchSavedMsg, watchRunOneMsg, watchRunAllMsg, watchSeenMsg, watchRemovedMsg, detailLoadedMsg:
		next, nextCmd := m.Update(v)
		return runWatchCmds(next.(Model), nextCmd)
	default:
		return m
	}
}

func TestTUISaveWatchFromSearchForm(t *testing.T) {
	t.Setenv("PIK_CONFIG_DIR", t.TempDir())
	gw := &watchTUIGateway{}
	m := newModel(context.Background(), gw)
	updated, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	m = updated.(Model)

	// Type keyword "audi q5" into search form.
	m = typeRunes(m, "audi q5")
	if m.search.form.keyword.Value() != "audi q5" {
		t.Fatalf("keyword = %q", m.search.form.keyword.Value())
	}

	// Open Save Watch modal via ctrl+w.
	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyCtrlW})
	m = updated.(Model)
	if m.search.state != stateWatchSave {
		t.Fatalf("expected stateWatchSave, got %v (err=%q)", m.search.state, m.search.err)
	}
	if m.quittable() {
		t.Fatal("quittable must be false while typing watch name")
	}

	// Append "-q" to verify 'q' does not quit.
	m = typeRunes(m, "-q")
	if m.search.watchSave.nameInput.Value() != "audi-q5-q" {
		t.Fatalf("watch name = %q", m.search.watchSave.nameInput.Value())
	}

	// Press Enter to save watch.
	updated, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = updated.(Model)
	if cmd == nil {
		t.Fatal("expected save watch command")
	}
	m = runWatchCmds(m, cmd)

	if m.search.state != stateForm {
		t.Fatalf("expected return to stateForm after save, got %v (err=%q)", m.search.state, m.search.watchSave.err)
	}
	if !strings.Contains(m.search.info, "saved watch audi-q5-q") {
		t.Fatalf("expected info confirmation, got %q", m.search.info)
	}

	store, err := service.DefaultWatchStore()
	if err != nil {
		t.Fatalf("DefaultWatchStore: %v", err)
	}
	entry, err := store.Get("audi-q5-q")
	if err != nil {
		t.Fatalf("Get saved watch: %v", err)
	}
	if entry.Query == nil || entry.Query.Keyword != "audi q5" {
		t.Fatalf("unexpected saved watch query: %+v", entry.Query)
	}
}

func TestTUIWatchOverlayUnseenRunMarkSeenAndDelete(t *testing.T) {
	t.Setenv("PIK_CONFIG_DIR", t.TempDir())
	store, err := service.DefaultWatchStore()
	if err != nil {
		t.Fatalf("DefaultWatchStore: %v", err)
	}
	if _, err := store.Add(service.WatchAddOptions{
		Name:  "golf-watch",
		Query: &domain.WatchQuery{Keyword: "golf"},
	}); err != nil {
		t.Fatalf("Add: %v", err)
	}

	gw := &watchTUIGateway{
		ads: []domain.Ad{
			{ID: 10, Title: "Golf 7 1.6 TDI", Price: 16500, Available: true, Status: "active"},
		},
		detail: domain.ListingDetail{Title: "Golf 7 1.6 TDI", Price: 16500, Additional: domain.Additional{Description: "Full detail"}},
	}

	// Pre-populate a run so unseen matches exist, then drop price for a live TUI check.
	if _, err := service.RunWatch(context.Background(), gw, store, "golf-watch", service.WatchRunOptions{}); err != nil {
		t.Fatalf("initial RunWatch: %v", err)
	}
	gw.ads[0].Price = 15000
	if _, err := service.RunWatch(context.Background(), gw, store, "golf-watch", service.WatchRunOptions{}); err != nil {
		t.Fatalf("second RunWatch: %v", err)
	}

	m := newModel(context.Background(), gw)
	updated, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	m = updated.(Model)

	// Open Watch overlay with ctrl+o.
	updated, cmd := m.Update(tea.KeyMsg{Type: tea.KeyCtrlO})
	m = updated.(Model)
	if m.search.state != stateWatches {
		t.Fatalf("expected stateWatches, got %v", m.search.state)
	}
	if cmd == nil {
		t.Fatal("expected loadWatchesCmd")
	}
	m = runWatchCmds(m, cmd)

	v := m.View()
	for _, want := range []string{"golf-watch", "2 unseen", "NEW", "DROP", "Golf 7 1.6 TDI"} {
		if !strings.Contains(v, want) {
			t.Errorf("watch overlay missing %q:\n%s", want, v)
		}
	}

	// Press Enter to drill into events, then Enter again to open listing detail.
	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = updated.(Model)
	if m.search.watches.mode != watchModeEvents {
		t.Fatalf("expected watchModeEvents, got %v", m.search.watches.mode)
	}
	updated, detailCmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = updated.(Model)
	if m.search.state != stateDetail || detailCmd == nil {
		t.Fatalf("expected stateDetail from watch event, state=%v", m.search.state)
	}
	m = runWatchCmds(m, detailCmd)
	if !strings.Contains(m.View(), "Full detail") {
		t.Fatalf("expected detail view content, got:\n%s", m.View())
	}

	// Esc returns to stateWatches, then 'c' marks unseen as seen.
	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	m = updated.(Model)
	if m.search.state != stateWatches {
		t.Fatalf("expected Esc from watch detail to return to stateWatches, got %v", m.search.state)
	}
	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyEsc}) // back to watchModeList
	m = updated.(Model)
	updated, seenCmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'c'}})
	m = updated.(Model)
	if seenCmd == nil {
		t.Fatal("expected markSeenCmd")
	}
	m = runWatchCmds(m, seenCmd)
	if m.search.unseenWatches != 0 {
		t.Fatalf("expected 0 unseen after mark seen, got %d", m.search.unseenWatches)
	}

	// Delete watch via 'd' then 'y'.
	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'d'}})
	m = updated.(Model)
	updated, rmCmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'y'}})
	m = updated.(Model)
	if rmCmd == nil {
		t.Fatal("expected removeWatchCmd")
	}
	m = runWatchCmds(m, rmCmd)
	if len(m.search.watches.entries) != 0 {
		t.Fatalf("expected 0 watches after delete, got %d", len(m.search.watches.entries))
	}
}
