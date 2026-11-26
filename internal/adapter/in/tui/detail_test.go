package tui

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/mustafaGlobal/pik-mcp/internal/core/domain"
	"github.com/mustafaGlobal/pik-mcp/internal/core/service"
)

// detailGateway serves one canned listing and counts fetches so the detail
// flow can be driven without hitting the network.
type detailGateway struct {
	stubGateway
	detail domain.ListingDetail
	err    error
	calls  int
}

func (g *detailGateway) Listing(context.Context, int) (domain.ListingDetail, error) {
	g.calls++
	return g.detail, g.err
}

func testListingDetail() domain.ListingDetail {
	return domain.ListingDetail{
		ID:          42,
		Title:       "VW Golf 7 1.6 TDI",
		Price:       12000,
		Available:   true,
		Status:      "active",
		ListingType: "sell",
		Views:       321,
		Additional: domain.Additional{
			Description: "<p>Prvi vlasnik, redovno servisiran.</p><p>Bez ulaganja.</p>",
			UpdatedAt:   1700003600,
		},
		Attributes: []domain.Attribute{
			{Code: "godiste", Name: "Godište", GroupName: "Osnovno", Type: "number", Value: float64(2017)},
			{Code: "kilometra-a", Name: "Kilometraža", GroupName: "Osnovno", Type: "number", Value: float64(120000)},
			{Code: "gorivo", Name: "Gorivo", GroupName: "Osnovno", Value: "dizel"},
			{Code: "kubikaza", Name: "Kubikaža", GroupName: "Osnovno", Value: "1.6"},
			{Code: "kilovata-kw", Name: "Snaga", GroupName: "Osnovno", Value: float64(85)},
			{Code: "transmisija", Name: "Transmisija", GroupName: "Osnovno", Value: "manuelni"},
			{Code: "tip", Name: "Tip", GroupName: "Osnovno", Value: "hečbek"},
			{Code: "broj-vrata", Name: "Broj vrata", GroupName: "Osnovno", Value: "5"},
			{Code: "registrovan-do", Name: "Registrovan do", GroupName: "Osnovno", Value: "2027-03-01"},
			{Code: "registrovan", Name: "Registrovan", GroupName: "Osnovno", Value: true},
			{Code: "ocarinjen", Name: "Ocarinjen", GroupName: "Osnovno", Value: true},
			{Code: "strane-tablice", Name: "Strane tablice", GroupName: "Osnovno", Value: false},
			{Code: "klima", Name: "Klima", GroupName: "Oprema", Value: "digitalna"},
			{Code: "abs", Name: "ABS", GroupName: "Oprema", Value: true},
			{Code: "esp", Name: "ESP", GroupName: "Oprema", Value: true},
			{Code: "tempomat", Name: "Tempomat", GroupName: "Oprema", Value: false},
			{Code: "boja", Name: "Boja", GroupName: "Ostalo", Value: "siva"},
		},
		User: domain.User{
			ID:              7,
			Type:            "shop",
			Username:        "garaza",
			AvgResponseTime: 2,
			Medals:          []domain.Medal{{Type: "trust", Text: "Provjeren"}},
		},
		Cities:    []domain.City{{ID: 3, Name: "Sarajevo"}},
		Category:  domain.Ref{Name: "Vozila"},
		Brand:     domain.Ref{Name: "Volkswagen"},
		Model:     domain.Ref{Name: "Golf 7"},
		Images:    []string{"https://img.example/1.jpg"},
		CreatedAt: 1700000000,
	}
}

func resultsWithOneAd() searchModel {
	m := newSearchModel(context.Background(), stubGateway{})
	m.width, m.height = 100, 24
	m.results = newResults(domain.SearchResult{
		Ads: []domain.Ad{{
			ID:           42,
			Title:        "VW Golf 7 1.6 TDI",
			Price:        12000,
			DisplayPrice: "12.000 KM",
			Available:    true,
			Status:       "active",
			ListingType:  "sell",
		}},
		Meta: domain.SearchMeta{CurrentPage: 1, LastPage: 1, Total: 1},
	}, domain.SearchQuery{}, 98, 22)
	m.state = stateResults
	return m
}

func openAndLoadDetail(t *testing.T, m searchModel, gw *detailGateway) searchModel {
	t.Helper()
	m, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if m.state != stateDetail {
		t.Fatalf("enter on a result should open the detail view, state=%v", m.state)
	}
	if cmd == nil {
		t.Fatal("opening an uncached detail should return a fetch command")
	}

	loaded, ok := cmd().(detailLoadedMsg)
	if !ok {
		t.Fatalf("expected detailLoadedMsg, got %T", cmd())
	}
	if loaded.err != "" {
		t.Fatalf("fetch error: %s", loaded.err)
	}
	m, _ = m.Update(loaded)
	if m.detail.detail == nil {
		t.Fatal("detail was not hydrated")
	}
	return m
}

// TestDetailFlowHydratesAndScrolls guards Enter -> detail, async hydration,
// full detail content, scrolling, escape and the in-session cache.
func TestDetailFlowHydratesAndScrolls(t *testing.T) {
	t.Setenv("NO_COLOR", "1") // isolate detail cache assertion from async image preview fetches
	gw := &detailGateway{detail: testListingDetail()}
	m := resultsWithOneAd()
	m.gateway = gw

	m = openAndLoadDetail(t, m, gw)
	if gw.calls != 1 {
		t.Fatalf("expected one fetch, got %d", gw.calls)
	}
	if len(m.details) != 1 {
		t.Fatalf("expected the hydrated listing to be cached, cache=%d", len(m.details))
	}

	view := strings.Join(m.detail.contentLines(), "\n")
	for _, want := range []string{
		"VW Golf 7 1.6 TDI",
		"12.000 KM",
		"€6.136",
		"Prvi vlasnik, redovno servisiran.",
		"Description",
		"Equipment",
		"Klima: digitalna",
		"Kilometraža: 120.000",
		"Sarajevo",
		"garaza",
		"1 medal (Provjeren)",
		"Volkswagen · Golf 7 · Vozila",
		"registered to 2027-03-01",
		"321 views",
	} {
		if !strings.Contains(view, want) {
			t.Errorf("detail view missing %q:\n%s", want, view)
		}
	}

	if lines := m.detail.contentLines(); len(lines) > m.detail.height {
		m, _ = m.Update(tea.KeyMsg{Type: tea.KeyPgDown})
		if m.detail.offset == 0 {
			t.Fatal("pgdown should scroll a long detail view")
		}
		m, _ = m.Update(tea.KeyMsg{Type: tea.KeyHome})
		if m.detail.offset != 0 {
			t.Fatalf("home should return to the top, offset=%d", m.detail.offset)
		}
		m, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnd})
		if m.detail.offset == 0 {
			t.Fatal("end should jump to the bottom")
		}
	} else {
		t.Fatalf("test fixture should produce a scrollable detail view, got %d lines", len(lines))
	}

	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if m.state != stateResults {
		t.Fatalf("esc should return to results, state=%v", m.state)
	}

	m, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if m.state != stateDetail || cmd != nil {
		t.Fatalf("cached detail should open without another fetch, state=%v cmd=%v", m.state, cmd != nil)
	}
	if m.detail.detail == nil {
		t.Fatal("cached detail was not restored")
	}
	if gw.calls != 1 {
		t.Fatalf("cached detail refetched, calls=%d", gw.calls)
	}
}

// TestDetailFetchFailureCanRetry guards the error state and r retry binding.
func TestDetailFetchFailureCanRetry(t *testing.T) {
	gw := &detailGateway{err: errors.New("network down")}
	m := resultsWithOneAd()
	m.gateway = gw

	m, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if cmd == nil || !m.detail.loading {
		t.Fatal("opening a detail should start loading")
	}
	m, _ = m.Update(cmd())
	if m.detail.err == "" {
		t.Fatal("failed fetch should expose an error")
	}
	if !strings.Contains(m.detail.View(), "could not load details") {
		t.Fatalf("error is not rendered:\n%s", m.detail.View())
	}

	m, cmd = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("r")})
	if cmd == nil || !m.detail.loading {
		t.Fatal("r should retry a failed detail fetch")
	}
	_ = cmd()
	if gw.calls != 2 {
		t.Fatalf("expected a second fetch, calls=%d", gw.calls)
	}
}

// TestStaleDetailMessageIgnored guards against a late response replacing a
// different listing after the user navigated back and reopened.
func TestStaleDetailMessageIgnored(t *testing.T) {
	m := resultsWithOneAd()
	m.state = stateDetail
	m.detail = newDetail(m.results.res.Ads[0], 98, 22)
	m.detail.loading = true

	m, _ = m.Update(detailLoadedMsg{id: 999, detail: testListingDetail()})
	if m.detail.detail != nil {
		t.Fatal("a detail message for another id must be ignored")
	}
}

func TestDetailPriceHistoryBadge(t *testing.T) {
	t.Setenv("PIK_CONFIG_DIR", t.TempDir())

	hs, err := service.DefaultWatchHistoryStore()
	if err != nil {
		t.Fatalf("DefaultWatchHistoryStore: %v", err)
	}
	if err := hs.AppendListing(
		domain.ListingHistoryPoint{
			Timestamp: time.Date(2026, 11, 1, 10, 0, 0, 0, time.UTC).Format(time.RFC3339),
			Watch:     "laptops",
			ListingID: 79571154,
			Event:     domain.HistoryEventFirstSeen,
			Price:     600,
			Title:     "ThinkPad L14",
		},
		domain.ListingHistoryPoint{
			Timestamp: time.Date(2026, 11, 10, 10, 0, 0, 0, time.UTC).Format(time.RFC3339),
			Watch:     "laptops",
			ListingID: 79571154,
			Event:     domain.HistoryEventPriceChanged,
			Price:     550,
			PrevPrice: 600,
		},
		domain.ListingHistoryPoint{
			Timestamp: time.Date(2026, 11, 19, 10, 0, 0, 0, time.UTC).Format(time.RFC3339),
			Watch:     "laptops",
			ListingID: 79571154,
			Event:     domain.HistoryEventPriceChanged,
			Price:     500,
			PrevPrice: 550,
		},
		domain.ListingHistoryPoint{
			Timestamp: time.Date(2026, 11, 19, 10, 0, 0, 0, time.UTC).Format(time.RFC3339),
			Watch:     "laptops",
			ListingID: 88888,
			Event:     domain.HistoryEventFirstSeen,
			Price:     300,
		},
	); err != nil {
		t.Fatalf("AppendListing: %v", err)
	}

	d := newDetail(domain.Ad{ID: 79571154, Title: "ThinkPad L14", Price: 500}, 100, 30)
	view := d.View()
	want := "History: 600 → 550 → 500 KM (-16.7% over 18d)"
	if !strings.Contains(view, want) {
		t.Errorf("detail view missing price history badge %q:\n%s", want, view)
	}

	// Listing with only 1 price point should not show a History badge.
	dSingle := newDetail(domain.Ad{ID: 88888, Title: "Single Point", Price: 300}, 100, 30)
	if strings.Contains(dSingle.View(), "History:") {
		t.Errorf("single-point listing should not display History badge:\n%s", dSingle.View())
	}
}
