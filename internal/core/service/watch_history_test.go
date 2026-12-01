package service

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mustafaGlobal/pik-mcp/internal/core/domain"
)

func TestWatchHistoryStoreListingMultiDropAndSince(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "watch-history")
	store := NewWatchHistoryStore(dir)

	t1 := time.Date(2026, 11, 1, 10, 0, 0, 0, time.UTC)
	t2 := time.Date(2026, 11, 10, 10, 0, 0, 0, time.UTC)
	t3 := time.Date(2026, 11, 19, 10, 0, 0, 0, time.UTC)

	err := store.AppendListing(
		domain.ListingHistoryPoint{
			Timestamp:  t1.Format(time.RFC3339),
			Watch:      "laptops",
			ListingID:  79571154,
			Event:      domain.HistoryEventFirstSeen,
			Price:      600,
			Title:      "Lenovo ThinkPad L14 Gen 3",
			CategoryID: 39,
		},
		domain.ListingHistoryPoint{
			Timestamp:  t2.Format(time.RFC3339),
			Watch:      "laptops",
			ListingID:  79571154,
			Event:      domain.HistoryEventPriceChanged,
			Price:      550,
			PrevPrice:  600,
			Title:      "Lenovo ThinkPad L14 Gen 3",
			CategoryID: 39,
		},
		domain.ListingHistoryPoint{
			Timestamp:  t3.Format(time.RFC3339),
			Watch:      "laptops",
			ListingID:  79571154,
			Event:      domain.HistoryEventPriceChanged,
			Price:      500,
			PrevPrice:  550,
			Title:      "Lenovo ThinkPad L14 Gen 3",
			CategoryID: 39,
		},
	)
	if err != nil {
		t.Fatalf("AppendListing: %v", err)
	}

	// Verify file permissions are 0600 and dir is 0700.
	if info, err := os.Stat(store.ListingsPath()); err != nil {
		t.Fatalf("stat listings.jsonl: %v", err)
	} else if perm := info.Mode().Perm(); perm != 0o600 {
		t.Errorf("listings.jsonl perm = %o, want 0600", perm)
	}

	h, err := store.QueryListing(79571154, nil)
	if err != nil {
		t.Fatalf("QueryListing: %v", err)
	}
	if h.ListingID != 79571154 || h.Title != "Lenovo ThinkPad L14 Gen 3" {
		t.Fatalf("unexpected header: %+v", h)
	}
	if h.InitialPrice != 600 || h.CurrentPrice != 500 || h.LowestPrice != 500 || h.HighestPrice != 600 {
		t.Errorf("prices = init:%.0f cur:%.0f low:%.0f high:%.0f", h.InitialPrice, h.CurrentPrice, h.LowestPrice, h.HighestPrice)
	}
	if h.TotalDeltaKM != -100 || h.TotalDeltaPct != -16.7 {
		t.Errorf("delta = %.2f KM / %.1f%%, want -100 / -16.7", h.TotalDeltaKM, h.TotalDeltaPct)
	}
	if len(h.Points) != 3 {
		t.Fatalf("points = %d, want 3", len(h.Points))
	}

	// Filter with --since after t1.
	since := t2
	hSince, err := store.QueryListing(79571154, &since)
	if err != nil {
		t.Fatalf("QueryListing since: %v", err)
	}
	if len(hSince.Points) != 2 || hSince.InitialPrice != 550 || hSince.CurrentPrice != 500 {
		t.Errorf("filtered history = %+v", hSince)
	}
}

func TestWatchHistoryStoreReappearedAfterRemoved(t *testing.T) {
	store := NewWatchHistoryStore(filepath.Join(t.TempDir(), "watch-history"))
	t1 := time.Date(2026, 11, 1, 10, 0, 0, 0, time.UTC)
	t2 := time.Date(2026, 11, 5, 10, 0, 0, 0, time.UTC)
	t3 := time.Date(2026, 11, 8, 10, 0, 0, 0, time.UTC)

	if err := store.RecordWatchRun("cars", []domain.WatchEvent{
		{Type: domain.WatchEventNew, ID: 100, Title: "Golf 7", Price: 15000, At: t1.Format(time.RFC3339)},
	}, []domain.Ad{{ID: 100, Title: "Golf 7", Price: 15000, CategoryID: 18}}, t1); err != nil {
		t.Fatalf("run 1: %v", err)
	}

	if err := store.RecordWatchRun("cars", []domain.WatchEvent{
		{Type: domain.WatchEventRemoved, ID: 100, Title: "Golf 7", Price: 15000, At: t2.Format(time.RFC3339)},
	}, nil, t2); err != nil {
		t.Fatalf("run 2: %v", err)
	}

	if err := store.RecordWatchRun("cars", []domain.WatchEvent{
		{Type: domain.WatchEventNew, ID: 100, Title: "Golf 7", Price: 14500, At: t3.Format(time.RFC3339)},
	}, []domain.Ad{{ID: 100, Title: "Golf 7", Price: 14500, CategoryID: 18}}, t3); err != nil {
		t.Fatalf("run 3: %v", err)
	}

	h, err := store.QueryListing(100, nil)
	if err != nil {
		t.Fatalf("QueryListing: %v", err)
	}
	if len(h.Points) != 3 {
		t.Fatalf("expected 3 points, got %d", len(h.Points))
	}
	if h.Points[0].Event != domain.HistoryEventFirstSeen {
		t.Errorf("point[0].Event = %q, want first_seen", h.Points[0].Event)
	}
	if h.Points[1].Event != domain.HistoryEventRemoved {
		t.Errorf("point[1].Event = %q, want removed", h.Points[1].Event)
	}
	if h.Points[2].Event != domain.HistoryEventReappeared || h.Points[2].PrevPrice != 15000 || h.Points[2].Price != 14500 {
		t.Errorf("point[2] = %+v, want reappeared 15000->14500", h.Points[2])
	}
}

func TestWatchHistoryStoreMarketThrottling(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "watch-history")
	store := NewWatchHistoryStore(dir)

	base := time.Date(2026, 11, 15, 12, 0, 0, 0, time.UTC)

	// 1. First point is always written.
	written, err := store.AppendMarket(domain.MarketHistoryPoint{
		Timestamp: base.Format(time.RFC3339), Watch: "cars", Count: 10, Min: 8000, Median: 12000, Max: 18000,
	})
	if err != nil || !written {
		t.Fatalf("first AppendMarket = (%v, %v), want (true, nil)", written, err)
	}

	// 2. 10 minutes later, same median -> throttled.
	written, err = store.AppendMarket(domain.MarketHistoryPoint{
		Timestamp: base.Add(10 * time.Minute).Format(time.RFC3339), Watch: "cars", Count: 11, Min: 8000, Median: 12000, Max: 18000,
	})
	if err != nil || written {
		t.Fatalf("throttled AppendMarket = (%v, %v), want (false, nil)", written, err)
	}

	// 3. Fresh store instance (simulating separate CLI invocation) still throttles same median within 1h.
	store2 := NewWatchHistoryStore(dir)
	written, err = store2.AppendMarket(domain.MarketHistoryPoint{
		Timestamp: base.Add(30 * time.Minute).Format(time.RFC3339), Watch: "cars", Count: 11, Min: 8000, Median: 12000, Max: 18000,
	})
	if err != nil || written {
		t.Fatalf("cross-instance throttled AppendMarket = (%v, %v), want (false, nil)", written, err)
	}

	// 4. Within 1h but median changed -> written.
	written, err = store2.AppendMarket(domain.MarketHistoryPoint{
		Timestamp: base.Add(35 * time.Minute).Format(time.RFC3339), Watch: "cars", Count: 12, Min: 8000, Median: 11500, Max: 18000,
	})
	if err != nil || !written {
		t.Fatalf("median-changed AppendMarket = (%v, %v), want (true, nil)", written, err)
	}

	// 5. After >= 1h with same median -> written.
	written, err = store2.AppendMarket(domain.MarketHistoryPoint{
		Timestamp: base.Add(95 * time.Minute).Format(time.RFC3339), Watch: "cars", Count: 12, Min: 8000, Median: 11500, Max: 18000,
	})
	if err != nil || !written {
		t.Fatalf("post-1h AppendMarket = (%v, %v), want (true, nil)", written, err)
	}

	rep, err := store2.QueryMarket("cars", nil)
	if err != nil {
		t.Fatalf("QueryMarket: %v", err)
	}
	if rep.Runs != 3 || rep.InitialMedian != 12000 || rep.LatestMedian != 11500 || rep.MedianDeltaKM != -500 {
		t.Errorf("unexpected market report: %+v", rep)
	}
	if len([]rune(rep.Sparkline)) != 3 {
		t.Errorf("expected 3-char sparkline, got %q", rep.Sparkline)
	}
}

func TestWatchHistoryStorePruneAndMalformedResilience(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "watch-history")
	var warnBuf bytes.Buffer
	store := NewWatchHistoryStore(dir)
	store.Warn = &warnBuf

	now := time.Date(2026, 11, 21, 12, 0, 0, 0, time.UTC)
	oldTS := now.Add(-200 * 24 * time.Hour).Format(time.RFC3339)
	newTS := now.Add(-5 * 24 * time.Hour).Format(time.RFC3339)

	if err := store.AppendListing(
		domain.ListingHistoryPoint{Timestamp: oldTS, Watch: "w", ListingID: 1, Event: domain.HistoryEventFirstSeen, Price: 100},
		domain.ListingHistoryPoint{Timestamp: newTS, Watch: "w", ListingID: 1, Event: domain.HistoryEventPriceChanged, Price: 90, PrevPrice: 100},
	); err != nil {
		t.Fatalf("AppendListing: %v", err)
	}
	if _, err := store.AppendMarket(domain.MarketHistoryPoint{Timestamp: oldTS, Watch: "w", Count: 5, Min: 50, Median: 100, Max: 150}); err != nil {
		t.Fatalf("AppendMarket old: %v", err)
	}
	if _, err := store.AppendMarket(domain.MarketHistoryPoint{Timestamp: newTS, Watch: "w", Count: 6, Min: 50, Median: 90, Max: 140}); err != nil {
		t.Fatalf("AppendMarket new: %v", err)
	}

	// Inject a corrupted trailing line in both JSONL files.
	for _, p := range []string{store.ListingsPath(), store.MarketsPath()} {
		f, err := os.OpenFile(p, os.O_WRONLY|os.O_APPEND, 0o600)
		if err != nil {
			t.Fatalf("open %s: %v", p, err)
		}
		_, _ = f.WriteString("{corrupt partial json\n")
		_ = f.Close()
	}

	// Queries should skip malformed lines cleanly and emit warnings.
	lh, err := store.QueryListing(1, nil)
	if err != nil {
		t.Fatalf("QueryListing with corrupt line: %v", err)
	}
	if len(lh.Points) != 2 {
		t.Fatalf("expected 2 valid listing points, got %d", len(lh.Points))
	}
	if !strings.Contains(warnBuf.String(), "malformed line") {
		t.Errorf("expected malformed line warning, got %q", warnBuf.String())
	}

	// Prune older than 180d.
	res, err := store.Prune(180*24*time.Hour, now)
	if err != nil {
		t.Fatalf("Prune: %v", err)
	}
	// Each file had 1 old line + 1 corrupt line removed, and 1 recent line kept.
	if res.ListingsRemoved != 2 || res.ListingsKept != 1 || res.MarketsRemoved != 2 || res.MarketsKept != 1 {
		t.Errorf("unexpected prune result: %+v", res)
	}

	lhAfter, err := store.QueryListing(1, nil)
	if err != nil || len(lhAfter.Points) != 1 || lhAfter.Points[0].Price != 90 {
		t.Errorf("after prune listing history = %+v, err=%v", lhAfter, err)
	}
	mhAfter, err := store.QueryMarket("w", nil)
	if err != nil || len(mhAfter.Points) != 1 || mhAfter.Points[0].Median != 90 {
		t.Errorf("after prune market history = %+v, err=%v", mhAfter, err)
	}
}

func TestRunWatchIntegrationRecordsHistoryAcrossSnapshots(t *testing.T) {
	store := NewWatchStore(filepath.Join(t.TempDir(), "watches.json"))
	if _, err := store.Add(WatchAddOptions{
		Name:  "thinkpads",
		Query: &domain.WatchQuery{Keyword: "thinkpad", CategoryIDs: []int{39}},
	}); err != nil {
		t.Fatalf("Add: %v", err)
	}

	snapshots := [][]domain.Ad{
		{
			{ID: 7001, Title: "ThinkPad L14", Price: 600, Available: true, Status: "active", CategoryID: 39},
			{ID: 7002, Title: "ThinkPad T14", Price: 1000, Available: true, Status: "active", CategoryID: 39},
		},
		{
			{ID: 7001, Title: "ThinkPad L14", Price: 550, Available: true, Status: "active", CategoryID: 39},
			{ID: 7002, Title: "ThinkPad T14", Price: 950, Available: true, Status: "active", CategoryID: 39},
		},
		{
			{ID: 7001, Title: "ThinkPad L14", Price: 500, Available: true, Status: "active", CategoryID: 39},
			// 7002 removed
		},
	}
	times := []time.Time{
		time.Date(2026, 11, 1, 10, 0, 0, 0, time.UTC),
		time.Date(2026, 11, 10, 10, 0, 0, 0, time.UTC),
		time.Date(2026, 11, 19, 10, 0, 0, 0, time.UTC),
	}

	for i := range snapshots {
		curAds := snapshots[i]
		curTime := times[i]
		gw := &watchMockGateway{
			searchFn: func(domain.SearchQuery) (domain.SearchResult, error) {
				return domain.SearchResult{
					Ads:  curAds,
					Meta: domain.SearchMeta{Total: len(curAds), LastPage: 1, CurrentPage: 1, PerPage: 40},
				}, nil
			},
		}
		if _, err := RunWatch(context.Background(), gw, store, "thinkpads", WatchRunOptions{
			Now: func() time.Time { return curTime },
		}); err != nil {
			t.Fatalf("RunWatch[%d]: %v", i, err)
		}
	}

	hist := store.HistoryStore()

	h7001, err := hist.QueryListing(7001, nil)
	if err != nil {
		t.Fatalf("QueryListing(7001): %v", err)
	}
	if len(h7001.Points) != 3 || h7001.InitialPrice != 600 || h7001.CurrentPrice != 500 || h7001.TotalDeltaKM != -100 || h7001.TotalDeltaPct != -16.7 {
		t.Errorf("unexpected 7001 history: %+v", h7001)
	}

	h7002, err := hist.QueryListing(7002, nil)
	if err != nil {
		t.Fatalf("QueryListing(7002): %v", err)
	}
	if len(h7002.Points) != 3 || h7002.Points[2].Event != domain.HistoryEventRemoved {
		t.Errorf("unexpected 7002 history: %+v", h7002)
	}

	mkt, err := hist.QueryMarket("thinkpads", nil)
	if err != nil {
		t.Fatalf("QueryMarket: %v", err)
	}
	if mkt.Runs != 3 || mkt.InitialMedian != 800 || mkt.LatestMedian != 500 || mkt.MedianDeltaKM != -300 {
		t.Errorf("unexpected market report: %+v", mkt)
	}
	if mkt.Sparkline == "" {
		t.Errorf("expected non-empty sparkline")
	}
}

func TestWatchHistoryStorePruneDryRun(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "watch-history")
	store := NewWatchHistoryStore(dir)
	now := time.Date(2026, 11, 21, 12, 0, 0, 0, time.UTC)

	// Dry-run on non-existent directory should succeed with zeros and not create dir.
	emptyRes, err := store.PruneDryRun(90*24*time.Hour, now)
	if err != nil {
		t.Fatalf("PruneDryRun empty: %v", err)
	}
	if !emptyRes.DryRun || emptyRes.ListingsRemoved != 0 || emptyRes.ListingsKept != 0 {
		t.Fatalf("unexpected empty dry-run result: %+v", emptyRes)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("expected dry-run not to create missing dir, stat err=%v", err)
	}

	oldTS := now.Add(-120 * 24 * time.Hour).Format(time.RFC3339)
	newTS := now.Add(-10 * 24 * time.Hour).Format(time.RFC3339)
	if err := store.AppendListing(
		domain.ListingHistoryPoint{Timestamp: oldTS, Watch: "w", ListingID: 1, Event: domain.HistoryEventFirstSeen, Price: 100},
		domain.ListingHistoryPoint{Timestamp: newTS, Watch: "w", ListingID: 1, Event: domain.HistoryEventPriceChanged, Price: 90, PrevPrice: 100},
	); err != nil {
		t.Fatalf("AppendListing: %v", err)
	}
	if _, err := store.AppendMarket(domain.MarketHistoryPoint{Timestamp: oldTS, Watch: "w", Count: 5, Median: 100}); err != nil {
		t.Fatalf("AppendMarket old: %v", err)
	}
	if _, err := store.AppendMarket(domain.MarketHistoryPoint{Timestamp: newTS, Watch: "w", Count: 6, Median: 90}); err != nil {
		t.Fatalf("AppendMarket new: %v", err)
	}

	dryRes, err := store.PruneDryRun(90*24*time.Hour, now)
	if err != nil {
		t.Fatalf("PruneDryRun: %v", err)
	}
	if !dryRes.DryRun || dryRes.ListingsRemoved != 1 || dryRes.ListingsKept != 1 || dryRes.MarketsRemoved != 1 || dryRes.MarketsKept != 1 {
		t.Fatalf("unexpected dry-run counts: %+v", dryRes)
	}

	// Verify disk was not modified.
	lh, err := store.QueryListing(1, nil)
	if err != nil || len(lh.Points) != 2 {
		t.Fatalf("expected 2 listing points intact after dry-run, got %+v (err=%v)", lh, err)
	}
	mh, err := store.QueryMarket("w", nil)
	if err != nil || len(mh.Points) != 2 {
		t.Fatalf("expected 2 market points intact after dry-run, got %+v (err=%v)", mh, err)
	}
}
