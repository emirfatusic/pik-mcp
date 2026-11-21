package service

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mustafaGlobal/pik-mcp/internal/core/domain"
	"github.com/mustafaGlobal/pik-mcp/internal/core/port"
)

type mockAutoRefreshGateway struct {
	*mockBulkGateway
	refreshLimitsErr error
	myListingsErr    error
	limitsCalls      int
	myListingsCalls  int
}

func newMockAutoRefreshGateway() *mockAutoRefreshGateway {
	return &mockAutoRefreshGateway{
		mockBulkGateway: newMockBulkGateway(),
	}
}

func (m *mockAutoRefreshGateway) RefreshLimits(ctx context.Context) (domain.RefreshLimits, error) {
	m.limitsCalls++
	if m.refreshLimitsErr != nil {
		return domain.RefreshLimits{}, m.refreshLimitsErr
	}
	return m.mockBulkGateway.RefreshLimits(ctx)
}

func (m *mockAutoRefreshGateway) MyListings(ctx context.Context, state domain.ListingState, page int) (domain.SearchResult, error) {
	m.myListingsCalls++
	if m.myListingsErr != nil {
		return domain.SearchResult{}, m.myListingsErr
	}
	return m.mockBulkGateway.MyListings(ctx, state, page)
}

func noopSleep(context.Context, time.Duration) error { return nil }

func TestComputeAutoRefreshBudget(t *testing.T) {
	tests := []struct {
		name        string
		limits      domain.RefreshLimits
		reserveFree int
		maxPerRun   int
		want        int
	}{
		{
			name:   "normal remaining quota",
			limits: domain.RefreshLimits{FreeLimit: 10, FreeCount: 3},
			want:   7,
		},
		{
			name:        "respects reserve-free",
			limits:      domain.RefreshLimits{FreeLimit: 10, FreeCount: 3},
			reserveFree: 2,
			want:        5,
		},
		{
			name:        "respects max-per-run cap",
			limits:      domain.RefreshLimits{FreeLimit: 10, FreeCount: 1},
			reserveFree: 2,
			maxPerRun:   3,
			want:        3,
		},
		{
			name:        "reserve exceeds remaining fails closed to zero",
			limits:      domain.RefreshLimits{FreeLimit: 5, FreeCount: 3},
			reserveFree: 3,
			want:        0,
		},
		{
			name:   "free count equals free limit fails closed",
			limits: domain.RefreshLimits{FreeLimit: 5, FreeCount: 5},
			want:   0,
		},
		{
			name:   "free count exceeds free limit fails closed",
			limits: domain.RefreshLimits{FreeLimit: 5, FreeCount: 7},
			want:   0,
		},
		{
			name:   "zero free limit fails closed",
			limits: domain.RefreshLimits{FreeLimit: 0, FreeCount: 0},
			want:   0,
		},
		{
			name:   "negative free limit fails closed",
			limits: domain.RefreshLimits{FreeLimit: -1, FreeCount: 0},
			want:   0,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := ComputeAutoRefreshBudget(tc.limits, tc.reserveFree, tc.maxPerRun)
			if got != tc.want {
				t.Fatalf("ComputeAutoRefreshBudget(%+v, reserve=%d, max=%d) = %d, want %d",
					tc.limits, tc.reserveFree, tc.maxPerRun, got, tc.want)
			}
		})
	}
}

func TestTimeWindowParsingAndBoundaries(t *testing.T) {
	loc := time.FixedZone("CET", 3600)
	mkTime := func(h, m int) time.Time {
		return time.Date(2026, 11, 21, h, m, 0, 0, loc)
	}

	start, end, err := ParseTimeWindow("08:00-21:00")
	if err != nil || start != "08:00" || end != "21:00" {
		t.Fatalf("ParseTimeWindow(08:00-21:00) = (%q, %q, %v)", start, end, err)
	}

	if _, _, err := ParseTimeWindow("25:00-21:00"); err == nil {
		t.Fatal("expected error for invalid hour 25:00")
	}
	if _, _, err := ParseTimeWindow("08:00"); err == nil {
		t.Fatal("expected error for missing end time")
	}

	tests := []struct {
		name  string
		now   time.Time
		start string
		end   string
		want  bool
	}{
		{"empty window always allowed", mkTime(3, 0), "", "", true},
		{"daytime start boundary inclusive", mkTime(8, 0), "08:00", "21:00", true},
		{"daytime middle", mkTime(14, 30), "08:00", "21:00", true},
		{"daytime end boundary inclusive", mkTime(21, 0), "08:00", "21:00", true},
		{"daytime before start", mkTime(7, 59), "08:00", "21:00", false},
		{"daytime after end", mkTime(21, 1), "08:00", "21:00", false},
		{"overnight late evening", mkTime(23, 30), "22:00", "06:00", true},
		{"overnight early morning", mkTime(5, 59), "22:00", "06:00", true},
		{"overnight boundary start", mkTime(22, 0), "22:00", "06:00", true},
		{"overnight boundary end", mkTime(6, 0), "22:00", "06:00", true},
		{"overnight outside daytime", mkTime(12, 0), "22:00", "06:00", false},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := InTimeWindow(tc.now, tc.start, tc.end)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != tc.want {
				t.Fatalf("InTimeWindow(%s, %s-%s) = %v, want %v", tc.now.Format("15:04"), tc.start, tc.end, got, tc.want)
			}
		})
	}
}

func TestAutoRefreshOutsideWindowMakesZeroAPICalls(t *testing.T) {
	gw := newMockAutoRefreshGateway()
	gw.refreshLimits = domain.RefreshLimits{FreeLimit: 10, FreeCount: 0}
	svc := NewAutoRefreshService(gw)

	loc := time.FixedZone("CET", 3600)
	now := time.Date(2026, 11, 21, 3, 15, 0, 0, loc) // 03:15 AM

	res, err := svc.RunOnce(context.Background(), AutoRefreshConfig{
		StatePath:   filepath.Join(t.TempDir(), "state.json"),
		WindowStart: "08:00",
		WindowEnd:   "21:00",
		Now:         func() time.Time { return now },
		Sleep:       noopSleep,
	})
	if err != nil {
		t.Fatalf("RunOnce error: %v", err)
	}
	if !res.OutsideWindow || res.Budget != 0 || len(res.Refreshed) != 0 {
		t.Fatalf("unexpected result: %+v", res)
	}
	if gw.limitsCalls != 0 || gw.myListingsCalls != 0 || len(gw.refreshedIDs) != 0 {
		t.Fatalf("expected 0 API calls outside window, got limits=%d listings=%d refreshed=%d",
			gw.limitsCalls, gw.myListingsCalls, len(gw.refreshedIDs))
	}
}

func TestAutoRefreshOrderingMinAgeAndFilters(t *testing.T) {
	now := time.Date(2026, 11, 21, 12, 0, 0, 0, time.UTC)
	gw := newMockAutoRefreshGateway()
	gw.refreshLimits = domain.RefreshLimits{FreeLimit: 10, FreeCount: 5} // 5 remaining
	gw.myListings[domain.ListingStateActive] = []domain.Ad{
		{ID: 103, Title: "Bumped 10h ago (too recent)", CategoryID: 18, Date: now.Add(-10 * time.Hour).Unix()},
		{ID: 105, Title: "Oldest tie B", CategoryID: 18, Date: now.Add(-72 * time.Hour).Unix()},
		{ID: 101, Title: "Oldest tie A", CategoryID: 18, Date: now.Add(-72 * time.Hour).Unix()},
		{ID: 102, Title: "Excluded listing", CategoryID: 18, Date: now.Add(-96 * time.Hour).Unix()},
		{ID: 104, Title: "Wrong category", CategoryID: 99, Date: now.Add(-100 * time.Hour).Unix()},
		{ID: 106, Title: "Third oldest", CategoryID: 18, Date: now.Add(-50 * time.Hour).Unix()},
	}

	statePath := filepath.Join(t.TempDir(), "state.json")
	svc := NewAutoRefreshService(gw)

	res, err := svc.RunOnce(context.Background(), AutoRefreshConfig{
		StatePath:   statePath,
		MinAge:      48 * time.Hour,
		ReserveFree: 2, // 5 - 2 = 3 budget
		MaxPerRun:   2, // capped to 2
		CategoryIDs: []int{18},
		ExcludeIDs:  []int{102},
		Now:         func() time.Time { return now },
		Sleep:       noopSleep,
	})
	if err != nil {
		t.Fatalf("RunOnce error: %v", err)
	}
	if res.Budget != 2 {
		t.Fatalf("Budget = %d, want 2", res.Budget)
	}
	if len(res.Refreshed) != 2 {
		t.Fatalf("Refreshed = %d, want 2 (%+v)", len(res.Refreshed), res.Refreshed)
	}
	// Tie-breaking by ID ascending: 101 before 105; 106 skipped due to budget cap.
	if res.Refreshed[0].ListingID != 101 || res.Refreshed[1].ListingID != 105 {
		t.Fatalf("unexpected refresh order: %+v", res.Refreshed)
	}
	if res.Skipped != 4 {
		t.Fatalf("Skipped = %d, want 4 (103 recent, 102 excluded, 104 wrong cat, 106 over budget)", res.Skipped)
	}

	// Verify state file exists with 0600 permissions and prevents immediate re-bump even if Ad.Date is stale.
	info, err := os.Stat(statePath)
	if err != nil {
		t.Fatalf("stat state file: %v", err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Fatalf("state file mode = %o, want 0600", perm)
	}

	// Second pass 1 hour later: 101 and 105 should be skipped due to local last_refreshed_at, so 106 gets bumped.
	res2, err := svc.RunOnce(context.Background(), AutoRefreshConfig{
		StatePath:   statePath,
		MinAge:      48 * time.Hour,
		ReserveFree: 2,
		MaxPerRun:   2,
		CategoryIDs: []int{18},
		ExcludeIDs:  []int{102},
		Now:         func() time.Time { return now.Add(1 * time.Hour) },
		Sleep:       noopSleep,
	})
	if err != nil {
		t.Fatalf("second RunOnce error: %v", err)
	}
	if len(res2.Refreshed) != 1 || res2.Refreshed[0].ListingID != 106 {
		t.Fatalf("expected only listing 106 on second pass, got %+v", res2.Refreshed)
	}
}

func TestAutoRefreshDryRunDoesNotMutateOrWriteState(t *testing.T) {
	now := time.Date(2026, 11, 21, 12, 0, 0, 0, time.UTC)
	gw := newMockAutoRefreshGateway()
	gw.refreshLimits = domain.RefreshLimits{FreeLimit: 5, FreeCount: 0}
	gw.myListings[domain.ListingStateActive] = []domain.Ad{
		{ID: 201, Title: "Item A", Date: now.Add(-48 * time.Hour).Unix()},
	}

	statePath := filepath.Join(t.TempDir(), "state.json")
	svc := NewAutoRefreshService(gw)

	res, err := svc.RunOnce(context.Background(), AutoRefreshConfig{
		StatePath: statePath,
		DryRun:    true,
		Now:       func() time.Time { return now },
		Sleep:     noopSleep,
	})
	if err != nil {
		t.Fatalf("RunOnce dry-run error: %v", err)
	}
	if !res.DryRun || len(res.Refreshed) != 1 || res.Refreshed[0].Status != "dry_run" {
		t.Fatalf("unexpected dry-run result: %+v", res)
	}
	if len(gw.refreshedIDs) != 0 {
		t.Fatalf("dry-run must not call RefreshListing, got %v", gw.refreshedIDs)
	}
	if _, err := os.Stat(statePath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("dry-run must not create state file, stat err=%v", err)
	}
}

func TestAutoRefreshPerListingBackoffAndQuotaHardStop(t *testing.T) {
	now := time.Date(2026, 11, 21, 12, 0, 0, 0, time.UTC)
	gw := newMockAutoRefreshGateway()
	gw.refreshLimits = domain.RefreshLimits{FreeLimit: 10, FreeCount: 0}
	gw.myListings[domain.ListingStateActive] = []domain.Ad{
		{ID: 301, Title: "Per-listing cooldown", Date: now.Add(-90 * time.Hour).Unix()},
		{ID: 302, Title: "Healthy listing", Date: now.Add(-80 * time.Hour).Unix()},
		{ID: 303, Title: "Triggers quota error", Date: now.Add(-70 * time.Hour).Unix()},
		{ID: 304, Title: "Should never be touched", Date: now.Add(-60 * time.Hour).Unix()},
	}
	gw.failRefreshIDs[301] = &port.APIError{Status: 422, Message: "listing cannot be refreshed yet"}
	gw.failRefreshIDs[303] = &port.APIError{Status: 402, Message: "free refresh quota exhausted"}

	statePath := filepath.Join(t.TempDir(), "state.json")
	svc := NewAutoRefreshService(gw)

	res, err := svc.RunOnce(context.Background(), AutoRefreshConfig{
		StatePath: statePath,
		Now:       func() time.Time { return now },
		Sleep:     noopSleep,
	})
	if err != nil {
		t.Fatalf("RunOnce error: %v", err)
	}
	if res.StoppedReason != "quota_exhausted" {
		t.Fatalf("StoppedReason = %q, want quota_exhausted", res.StoppedReason)
	}
	// 301 errored (per-listing), 302 succeeded, 303 errored (quota -> hard stop), 304 never attempted.
	if len(res.Refreshed) != 1 || res.Refreshed[0].ListingID != 302 {
		t.Fatalf("Refreshed = %+v, want only 302", res.Refreshed)
	}
	if len(res.Errors) != 2 {
		t.Fatalf("Errors = %+v, want 2 (301 and 303)", res.Errors)
	}
	for _, id := range gw.refreshedIDs {
		if id == 304 {
			t.Fatal("listing 304 must not be attempted after quota error")
		}
	}

	// 30 minutes later, 301 is still in 1h backoff and must be skipped.
	delete(gw.failRefreshIDs, 303)
	res2, err := svc.RunOnce(context.Background(), AutoRefreshConfig{
		StatePath:  statePath,
		IncludeIDs: []int{301},
		Now:        func() time.Time { return now.Add(30 * time.Minute) },
		Sleep:      noopSleep,
	})
	if err != nil {
		t.Fatalf("second pass error: %v", err)
	}
	if len(res2.Refreshed) != 0 || res2.Skipped != 4 {
		t.Fatalf("expected 301 skipped during backoff, got %+v", res2)
	}

	// 65 minutes later, 301 backoff expired; remove error and verify it succeeds and clears backoff.
	delete(gw.failRefreshIDs, 301)
	res3, err := svc.RunOnce(context.Background(), AutoRefreshConfig{
		StatePath:  statePath,
		IncludeIDs: []int{301},
		Now:        func() time.Time { return now.Add(65 * time.Minute) },
		Sleep:      noopSleep,
	})
	if err != nil {
		t.Fatalf("third pass error: %v", err)
	}
	if len(res3.Refreshed) != 1 || res3.Refreshed[0].ListingID != 301 {
		t.Fatalf("expected 301 refreshed after backoff expiry, got %+v", res3)
	}
}

func TestAutoRefreshAuthExpiredStopsImmediately(t *testing.T) {
	now := time.Date(2026, 11, 21, 12, 0, 0, 0, time.UTC)
	gw := newMockAutoRefreshGateway()
	gw.refreshLimitsErr = &port.APIError{Status: 401, Err: port.ErrUnauthorized, Message: "Unauthenticated"}

	svc := NewAutoRefreshService(gw)
	res, err := svc.RunOnce(context.Background(), AutoRefreshConfig{
		StatePath: filepath.Join(t.TempDir(), "state.json"),
		Now:       func() time.Time { return now },
		Sleep:     noopSleep,
	})
	if err == nil {
		t.Fatal("expected error on 401")
	}
	if !res.AuthExpired {
		t.Fatalf("expected AuthExpired=true, got %+v", res)
	}
}

func TestDefaultAutoRefreshStatePathProfileIsolation(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("OLX_CONFIG_DIR", dir)

	defPath, err := DefaultAutoRefreshStatePath("")
	if err != nil {
		t.Fatalf("default path err: %v", err)
	}
	if defPath != filepath.Join(dir, "autorefresh-state.json") {
		t.Fatalf("default path = %q", defPath)
	}

	shopPath, err := DefaultAutoRefreshStatePath("shop")
	if err != nil {
		t.Fatalf("shop path err: %v", err)
	}
	if shopPath != filepath.Join(dir, "autorefresh-state-shop.json") {
		t.Fatalf("shop path = %q", shopPath)
	}

	if _, err := DefaultAutoRefreshStatePath("../escape"); err == nil {
		t.Fatal("expected error for invalid profile name")
	}
}

func TestDispatchAutoRefreshWebhook(t *testing.T) {
	var gotContentType, gotTitle, gotBody string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotContentType = r.Header.Get("Content-Type")
		gotTitle = r.Header.Get("Title")
		b, _ := io.ReadAll(r.Body)
		gotBody = string(b)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	res := AutoRefreshRunResult{
		SchemaVersion:  domain.SchemaVersion,
		Profile:        "shop",
		FreeLimit:      10,
		FreeUsedBefore: 2,
		Budget:         2,
		Refreshed: []AutoRefreshOutcome{
			{ListingID: 555, Title: "Golf 7", URL: "https://olx.ba/artikal/555", Status: "refreshed"},
		},
	}

	// Test ntfy format
	if err := DispatchAutoRefreshWebhook(context.Background(), srv.URL, WebhookFormatNtfy, res, "", srv.Client()); err != nil {
		t.Fatalf("ntfy webhook err: %v", err)
	}
	if !strings.HasPrefix(gotContentType, "text/plain") {
		t.Fatalf("ntfy content-type = %q", gotContentType)
	}
	if !strings.Contains(gotTitle, "1 listing(s) bumped") || !strings.Contains(gotBody, "#555") {
		t.Fatalf("unexpected ntfy payload: title=%q body=%q", gotTitle, gotBody)
	}

	// Test json format for auth expiry
	resAuth := AutoRefreshRunResult{Profile: "shop", AuthExpired: true}
	if err := DispatchAutoRefreshWebhook(context.Background(), srv.URL, WebhookFormatJSON, resAuth, "401 Unauthorized", srv.Client()); err != nil {
		t.Fatalf("json auth webhook err: %v", err)
	}
	var payload map[string]any
	if err := json.Unmarshal([]byte(gotBody), &payload); err != nil {
		t.Fatalf("invalid json webhook body: %v (%s)", err, gotBody)
	}
	if payload["event"] != "auth_expired" {
		t.Fatalf("event = %v, want auth_expired", payload["event"])
	}
}
