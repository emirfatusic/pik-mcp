package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mustafaGlobal/pik-mcp/internal/core/domain"
	"github.com/mustafaGlobal/pik-mcp/internal/core/service"
)

func TestWatchAddRmJSON(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	var add bytes.Buffer
	if err := (&WatchAddCmd{Name: "json", Search: "-c 18", OutputFlags: OutputFlags{JSON: true}}).Run(context.Background(), &fakeGateway{}, &add); err != nil {
		t.Fatalf("add: %v", err)
	}
	var added map[string]any
	if err := json.Unmarshal(add.Bytes(), &added); err != nil {
		t.Fatalf("add JSON: %v\n%s", err, add.String())
	}
	if added["name"] != "json" || added["search"] != "-c 18" || added["schema_version"] != float64(domain.SchemaVersion) {
		t.Errorf("add = %+v", added)
	}

	var rm bytes.Buffer
	if err := (&WatchRmCmd{Name: "json", OutputFlags: OutputFlags{JSON: true}}).Run(context.Background(), &fakeGateway{}, &rm); err != nil {
		t.Fatalf("rm: %v", err)
	}
	var removed map[string]any
	if err := json.Unmarshal(rm.Bytes(), &removed); err != nil {
		t.Fatalf("rm JSON: %v\n%s", err, rm.String())
	}
	if removed["removed"] != "json" {
		t.Errorf("rm = %+v", removed)
	}
}

func TestWatchDiff(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	gw := &fakeGateway{result: domain.SearchResult{
		Ads:  []domain.Ad{{ID: 42, Title: "tracked", Price: 1000, Available: true, Status: "active"}},
		Meta: domain.SearchMeta{Total: 1, LastPage: 1, CurrentPage: 1, PerPage: 40},
	}}
	if err := (&WatchAddCmd{Name: "test", Search: "keyword"}).Run(context.Background(), gw, &bytes.Buffer{}); err != nil {
		t.Fatalf("add: %v", err)
	}

	var first bytes.Buffer
	if err := (&WatchRunCmd{Name: "test"}).Run(context.Background(), gw, &first); err != nil {
		t.Fatalf("first run: %v", err)
	}
	if !strings.Contains(first.String(), "NEW") || !strings.Contains(first.String(), "tracked") {
		t.Errorf("first output = %q", first.String())
	}

	var second bytes.Buffer
	if err := (&WatchRunCmd{Name: "test"}).Run(context.Background(), gw, &second); err != nil {
		t.Fatalf("second run: %v", err)
	}
	if !strings.Contains(second.String(), "no changes") {
		t.Errorf("second output = %q", second.String())
	}

	gw.result.Ads[0].Price = 900
	var third bytes.Buffer
	cmd := &WatchRunCmd{Name: "test", OutputFlags: OutputFlags{JSON: true}}
	if err := cmd.Run(context.Background(), gw, &third); err != nil {
		t.Fatalf("third run: %v", err)
	}
	var payload struct {
		Events []domain.WatchEvent `json:"events"`
	}
	if err := json.Unmarshal(third.Bytes(), &payload); err != nil {
		t.Fatalf("JSON: %v\n%s", err, third.String())
	}
	if len(payload.Events) != 1 || payload.Events[0].Type != "price_changed" || payload.Events[0].OldPrice != 1000 || payload.Events[0].Price != 900 {
		t.Errorf("events = %+v", payload.Events)
	}
}

func TestWatchRunAllAndAlertSinks(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	gw := &fakeGateway{result: domain.SearchResult{
		Ads:  []domain.Ad{{ID: 10, Title: "ThinkPad X1", Price: 950, Available: true, Status: "active"}},
		Meta: domain.SearchMeta{Total: 1, LastPage: 1, CurrentPage: 1, PerPage: 40},
	}}
	if err := (&WatchAddCmd{Name: "w1", Search: "thinkpad"}).Run(context.Background(), gw, &bytes.Buffer{}); err != nil {
		t.Fatalf("add w1: %v", err)
	}
	if err := (&WatchAddCmd{Name: "w2", Search: "laptop"}).Run(context.Background(), gw, &bytes.Buffer{}); err != nil {
		t.Fatalf("add w2: %v", err)
	}

	var webhookHits atomic.Int32
	var lastWebhookBody string
	hookSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		lastWebhookBody = string(b)
		webhookHits.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer hookSrv.Close()

	var execCount int
	var desktopCount int
	var out bytes.Buffer
	cmd := &WatchRunCmd{
		All:         true,
		OutputFlags: OutputFlags{JSON: true},
		Webhook:     []string{hookSrv.URL},
		Exec:        "true",
		Desktop:     true,
		sinkOverrides: &service.AlertSinkConfig{
			ExecRunner: func(context.Context, string, []string, []byte) error {
				execCount++
				return nil
			},
			DesktopNotifier: func(context.Context, string, string) error {
				desktopCount++
				return nil
			},
		},
	}
	if err := cmd.Run(context.Background(), gw, &out); err != nil {
		t.Fatalf("watch run --all: %v", err)
	}

	var allDoc domain.WatchRunAllResult
	if err := json.Unmarshal(out.Bytes(), &allDoc); err != nil {
		t.Fatalf("decode WatchRunAllResult: %v\n%s", err, out.String())
	}
	if len(allDoc.Watches) != 2 || len(allDoc.Events) != 2 {
		t.Fatalf("expected 2 watches and 2 events, got %+v", allDoc)
	}
	if webhookHits.Load() != 2 || execCount != 2 || desktopCount != 2 {
		t.Fatalf("expected 2 webhook/exec/desktop alerts, got hook=%d exec=%d desktop=%d (body=%s)",
			webhookHits.Load(), execCount, desktopCount, lastWebhookBody)
	}
}

func TestWatchRunIntervalAndValidation(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	gw := &fakeGateway{result: domain.SearchResult{
		Ads:  []domain.Ad{{ID: 77, Title: "Monitor", Price: 300, Available: true, Status: "active"}},
		Meta: domain.SearchMeta{Total: 1, LastPage: 1, CurrentPage: 1, PerPage: 40},
	}}

	if err := (&WatchRunCmd{}).Run(context.Background(), gw, &bytes.Buffer{}); err == nil {
		t.Fatal("expected error when neither name nor --all is given")
	}
	if err := (&WatchRunCmd{Name: "a", All: true}).Run(context.Background(), gw, &bytes.Buffer{}); err == nil {
		t.Fatal("expected error when both name and --all are given")
	}

	if err := (&WatchAddCmd{Name: "mon", Search: "monitor"}).Run(context.Background(), gw, &bytes.Buffer{}); err != nil {
		t.Fatalf("add: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var out bytes.Buffer
	watchOut := &cancelOnSubstringWriter{
		buf:    &out,
		substr: "no changes",
		cancel: cancel,
	}
	cmd := &WatchRunCmd{
		Name:     "mon",
		Interval: 15 * time.Millisecond,
	}
	if err := cmd.Run(ctx, gw, watchOut); err != nil {
		t.Fatalf("watch run --interval: %v", err)
	}
	if !strings.Contains(out.String(), "NEW") || !strings.Contains(out.String(), "no changes") {
		t.Errorf("expected at least 2 interval passes (NEW then no changes), got:\n%s", out.String())
	}
}

type cancelOnSubstringWriter struct {
	buf    *bytes.Buffer
	substr string
	cancel context.CancelFunc
}

func (w *cancelOnSubstringWriter) Write(p []byte) (int, error) {
	n, err := w.buf.Write(p)
	if strings.Contains(w.buf.String(), w.substr) {
		w.cancel()
	}
	return n, err
}

func TestWatchHistoryAndPruneCLI(t *testing.T) {
	cfgDir := t.TempDir()
	t.Setenv("OLX_CONFIG_DIR", cfgDir)

	hs, err := service.DefaultWatchHistoryStore()
	if err != nil {
		t.Fatalf("DefaultWatchHistoryStore: %v", err)
	}

	now := time.Date(2026, 11, 21, 12, 0, 0, 0, time.UTC)
	if err := hs.AppendListing(
		domain.ListingHistoryPoint{
			Timestamp: time.Date(2026, 11, 1, 10, 0, 0, 0, time.UTC).Format(time.RFC3339),
			Watch:     "laptops",
			ListingID: 79571154,
			Event:     domain.HistoryEventFirstSeen,
			Price:     600,
			Title:     "Lenovo ThinkPad L14 Gen 3",
		},
		domain.ListingHistoryPoint{
			Timestamp: time.Date(2026, 11, 10, 10, 0, 0, 0, time.UTC).Format(time.RFC3339),
			Watch:     "laptops",
			ListingID: 79571154,
			Event:     domain.HistoryEventPriceChanged,
			Price:     550,
			PrevPrice: 600,
			Title:     "Lenovo ThinkPad L14 Gen 3",
		},
		domain.ListingHistoryPoint{
			Timestamp: time.Date(2026, 11, 19, 10, 0, 0, 0, time.UTC).Format(time.RFC3339),
			Watch:     "laptops",
			ListingID: 79571154,
			Event:     domain.HistoryEventPriceChanged,
			Price:     500,
			PrevPrice: 550,
			Title:     "Lenovo ThinkPad L14 Gen 3",
		},
		domain.ListingHistoryPoint{
			Timestamp: now.Add(-250 * 24 * time.Hour).Format(time.RFC3339),
			Watch:     "laptops",
			ListingID: 11111,
			Event:     domain.HistoryEventFirstSeen,
			Price:     400,
			Title:     "Old Listing",
		},
	); err != nil {
		t.Fatalf("AppendListing: %v", err)
	}
	if _, err := hs.AppendMarket(domain.MarketHistoryPoint{
		Timestamp: time.Date(2026, 11, 1, 10, 0, 0, 0, time.UTC).Format(time.RFC3339),
		Watch:     "tuzla-cars", Count: 20, Min: 8000, P25: 10000, Median: 12000, Mean: 12500, P75: 15000, Max: 20000,
	}); err != nil {
		t.Fatalf("AppendMarket 1: %v", err)
	}
	if _, err := hs.AppendMarket(domain.MarketHistoryPoint{
		Timestamp: time.Date(2026, 11, 15, 10, 0, 0, 0, time.UTC).Format(time.RFC3339),
		Watch:     "tuzla-cars", Count: 22, Min: 7500, P25: 9500, Median: 11500, Mean: 12000, P75: 14500, Max: 19500,
	}); err != nil {
		t.Fatalf("AppendMarket 2: %v", err)
	}

	// 1. Listing human output by numeric ID.
	var humanListing bytes.Buffer
	if err := (&WatchHistoryCmd{Target: "79571154", nowFn: func() time.Time { return now }}).Run(context.Background(), &fakeGateway{}, &humanListing); err != nil {
		t.Fatalf("history listing human: %v", err)
	}
	gotHuman := humanListing.String()
	for _, want := range []string{"Listing #79571154", "Lenovo ThinkPad L14 Gen 3", "first_seen", "price_changed", "-16.7%"} {
		if !strings.Contains(gotHuman, want) {
			t.Errorf("listing human output missing %q:\n%s", want, gotHuman)
		}
	}

	// 2. Listing JSON output by OLX.ba URL.
	var jsonListing bytes.Buffer
	if err := (&WatchHistoryCmd{
		Target:      "https://olx.ba/artikal/79571154",
		OutputFlags: OutputFlags{JSON: true},
		nowFn:       func() time.Time { return now },
	}).Run(context.Background(), &fakeGateway{}, &jsonListing); err != nil {
		t.Fatalf("history listing json: %v", err)
	}
	var parsedListing domain.ListingPriceHistory
	if err := json.Unmarshal(jsonListing.Bytes(), &parsedListing); err != nil {
		t.Fatalf("unmarshal listing json: %v\n%s", err, jsonListing.String())
	}
	if parsedListing.ListingID != 79571154 || parsedListing.TotalDeltaKM != -100 || len(parsedListing.Points) != 3 {
		t.Errorf("parsed listing = %+v", parsedListing)
	}

	// 3. Watch market human output with --since 30d.
	var humanWatch bytes.Buffer
	if err := (&WatchHistoryCmd{
		Target: "tuzla-cars",
		Since:  "30d",
		nowFn:  func() time.Time { return now },
	}).Run(context.Background(), &fakeGateway{}, &humanWatch); err != nil {
		t.Fatalf("history watch human: %v", err)
	}
	gotWatch := humanWatch.String()
	for _, want := range []string{"Watch: tuzla-cars", "Runs: 2", "Sparkline:", "30d Delta:"} {
		if !strings.Contains(gotWatch, want) {
			t.Errorf("watch human output missing %q:\n%s", want, gotWatch)
		}
	}

	// 4. Watch market CSV export via --out trend.csv.
	csvPath := filepath.Join(t.TempDir(), "trend.csv")
	if err := (&WatchHistoryCmd{
		Target:      "tuzla-cars",
		OutputFlags: OutputFlags{Out: csvPath},
		nowFn:       func() time.Time { return now },
	}).Run(context.Background(), &fakeGateway{}, &bytes.Buffer{}); err != nil {
		t.Fatalf("history watch csv: %v", err)
	}
	rawCSV, err := os.ReadFile(csvPath)
	if err != nil {
		t.Fatalf("read csv: %v", err)
	}
	if !strings.Contains(string(rawCSV), "ts,watch,count,min,p25,median,mean,p75,max") || !strings.Contains(string(rawCSV), "tuzla-cars,22,7500") {
		t.Errorf("unexpected csv:\n%s", string(rawCSV))
	}

	// 5. Prune --older-than 180d --json.
	var pruneOut bytes.Buffer
	if err := (&WatchPruneCmd{
		OlderThan:   "180d",
		OutputFlags: OutputFlags{JSON: true},
		nowFn:       func() time.Time { return now },
	}).Run(context.Background(), &fakeGateway{}, &pruneOut); err != nil {
		t.Fatalf("prune: %v", err)
	}
	var pruneRes domain.WatchHistoryPruneResult
	if err := json.Unmarshal(pruneOut.Bytes(), &pruneRes); err != nil {
		t.Fatalf("unmarshal prune: %v\n%s", err, pruneOut.String())
	}
	if pruneRes.ListingsRemoved != 1 || pruneRes.ListingsKept != 3 || pruneRes.MarketsRemoved != 0 || pruneRes.MarketsKept != 2 {
		t.Errorf("prune result = %+v", pruneRes)
	}
}
