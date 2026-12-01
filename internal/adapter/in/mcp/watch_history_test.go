package mcp

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"
	"time"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/mustafaGlobal/pik-mcp/internal/core/domain"
	"github.com/mustafaGlobal/pik-mcp/internal/core/port"
	"github.com/mustafaGlobal/pik-mcp/internal/core/service"
)

func TestMCPWatchHistoryTool(t *testing.T) {
	t.Setenv("PIK_CONFIG_DIR", t.TempDir())

	hs, err := service.DefaultWatchHistoryStore()
	if err != nil {
		t.Fatalf("DefaultWatchHistoryStore: %v", err)
	}
	now := time.Now().UTC()
	if err := hs.AppendListing(
		domain.ListingHistoryPoint{
			Timestamp: now.Add(-48 * time.Hour).Format(time.RFC3339),
			Watch:     "cars",
			ListingID: 4242,
			Event:     domain.HistoryEventFirstSeen,
			Price:     15000,
			Title:     "Golf 7",
		},
		domain.ListingHistoryPoint{
			Timestamp: now.Add(-12 * time.Hour).Format(time.RFC3339),
			Watch:     "cars",
			ListingID: 4242,
			Event:     domain.HistoryEventPriceChanged,
			Price:     13500,
			PrevPrice: 15000,
			Title:     "Golf 7",
		},
	); err != nil {
		t.Fatalf("AppendListing: %v", err)
	}
	if _, err := hs.AppendMarket(domain.MarketHistoryPoint{
		Timestamp: now.Add(-24 * time.Hour).Format(time.RFC3339),
		Watch:     "cars", Count: 10, Min: 9000, P25: 11000, Median: 14000, Mean: 14200, P75: 17000, Max: 20000,
	}); err != nil {
		t.Fatalf("AppendMarket: %v", err)
	}

	srv := NewServer(&stubGateway{})
	ctx := context.Background()
	st, ct := mcpsdk.NewInMemoryTransports()
	ss, err := srv.Connect(ctx, st, nil)
	if err != nil {
		t.Fatalf("server connect: %v", err)
	}
	defer ss.Close()

	client := mcpsdk.NewClient(&mcpsdk.Implementation{Name: "watch-history-test", Version: "1.0.0"}, nil)
	cs, err := client.Connect(ctx, ct, nil)
	if err != nil {
		t.Fatalf("client connect: %v", err)
	}
	defer cs.Close()

	// 1. Query listing_id.
	res, err := cs.CallTool(ctx, &mcpsdk.CallToolParams{
		Name:      "watch_history",
		Arguments: map[string]any{"listing_id": 4242, "since": "7d"},
	})
	if err != nil || res.IsError {
		t.Fatalf("watch_history listing_id failed: err=%v res=%+v", err, res)
	}
	var lh domain.ListingPriceHistory
	raw, _ := json.Marshal(res.StructuredContent)
	if err := json.Unmarshal(raw, &lh); err != nil {
		t.Fatalf("unmarshal listing history: %v", err)
	}
	if lh.ListingID != 4242 || lh.InitialPrice != 15000 || lh.CurrentPrice != 13500 || lh.TotalDeltaKM != -1500 || len(lh.Points) != 2 {
		t.Errorf("unexpected listing history: %+v", lh)
	}

	// 2. Query watch market history.
	res2, err := cs.CallTool(ctx, &mcpsdk.CallToolParams{
		Name:      "watch_history",
		Arguments: map[string]any{"watch": "cars", "since": "30d"},
	})
	if err != nil || res2.IsError {
		t.Fatalf("watch_history watch failed: err=%v res=%+v", err, res2)
	}
	var mh domain.MarketHistoryReport
	raw2, _ := json.Marshal(res2.StructuredContent)
	if err := json.Unmarshal(raw2, &mh); err != nil {
		t.Fatalf("unmarshal market history: %v", err)
	}
	if mh.Watch != "cars" || mh.Runs != 1 || mh.LatestMedian != 14000 {
		t.Errorf("unexpected market history: %+v", mh)
	}

	// 3. Reject missing watch & listing_id.
	resErr, err := cs.CallTool(ctx, &mcpsdk.CallToolParams{
		Name:      "watch_history",
		Arguments: map[string]any{},
	})
	if err == nil && (resErr == nil || !resErr.IsError) {
		t.Fatalf("expected validation error when neither watch nor listing_id is set")
	}
}

func TestMCPWatchPruneToolAndDryRun(t *testing.T) {
	t.Setenv("PIK_CONFIG_DIR", t.TempDir())

	hs, err := service.DefaultWatchHistoryStore()
	if err != nil {
		t.Fatalf("DefaultWatchHistoryStore: %v", err)
	}
	now := time.Now().UTC()
	oldTS := now.Add(-120 * 24 * time.Hour).Format(time.RFC3339)
	recentTS := now.Add(-5 * 24 * time.Hour).Format(time.RFC3339)

	if err := hs.AppendListing(
		domain.ListingHistoryPoint{Timestamp: oldTS, Watch: "cars", ListingID: 9001, Event: domain.HistoryEventFirstSeen, Price: 12000, Title: "Old Golf"},
		domain.ListingHistoryPoint{Timestamp: recentTS, Watch: "cars", ListingID: 9001, Event: domain.HistoryEventPriceChanged, Price: 11000, PrevPrice: 12000, Title: "Old Golf"},
	); err != nil {
		t.Fatalf("AppendListing: %v", err)
	}
	if _, err := hs.AppendMarket(domain.MarketHistoryPoint{Timestamp: oldTS, Watch: "cars", Count: 5, Median: 12000}); err != nil {
		t.Fatalf("AppendMarket old: %v", err)
	}
	if _, err := hs.AppendMarket(domain.MarketHistoryPoint{Timestamp: recentTS, Watch: "cars", Count: 6, Median: 11000}); err != nil {
		t.Fatalf("AppendMarket recent: %v", err)
	}

	srv := NewServer(&stubGateway{})
	ctx := context.Background()
	st, ct := mcpsdk.NewInMemoryTransports()
	ss, err := srv.Connect(ctx, st, nil)
	if err != nil {
		t.Fatalf("server connect: %v", err)
	}
	defer ss.Close()

	client := mcpsdk.NewClient(&mcpsdk.Implementation{Name: "watch-prune-test", Version: "1.0.0"}, nil)
	cs, err := client.Connect(ctx, ct, nil)
	if err != nil {
		t.Fatalf("client connect: %v", err)
	}
	defer cs.Close()

	// 1. Dry-run reports counts without deleting anything.
	dryRes, err := cs.CallTool(ctx, &mcpsdk.CallToolParams{
		Name:      "watch_prune",
		Arguments: map[string]any{"older_than": "90d", "dry_run": true},
	})
	if err != nil || dryRes.IsError {
		t.Fatalf("watch_prune dry_run: err=%v res=%+v", err, dryRes)
	}
	var dryOut domain.WatchHistoryPruneResult
	rawDry, _ := json.Marshal(dryRes.StructuredContent)
	if err := json.Unmarshal(rawDry, &dryOut); err != nil {
		t.Fatalf("unmarshal dry_run: %v", err)
	}
	if !dryOut.DryRun || dryOut.ListingsRemoved != 1 || dryOut.ListingsKept != 1 || dryOut.MarketsRemoved != 1 || dryOut.MarketsKept != 1 {
		t.Fatalf("unexpected dry_run result: %+v", dryOut)
	}

	lhBefore, err := hs.QueryListing(9001, nil)
	if err != nil || len(lhBefore.Points) != 2 {
		t.Fatalf("expected 2 points intact after dry_run, got %+v (err=%v)", lhBefore, err)
	}

	// 2. Real prune removes old entries and keeps recent ones.
	pruneRes, err := cs.CallTool(ctx, &mcpsdk.CallToolParams{
		Name:      "watch_prune",
		Arguments: map[string]any{"older_than": "90d"},
	})
	if err != nil || pruneRes.IsError {
		t.Fatalf("watch_prune: err=%v res=%+v", err, pruneRes)
	}
	var pruneOut domain.WatchHistoryPruneResult
	rawPrune, _ := json.Marshal(pruneRes.StructuredContent)
	if err := json.Unmarshal(rawPrune, &pruneOut); err != nil {
		t.Fatalf("unmarshal prune: %v", err)
	}
	if pruneOut.DryRun || pruneOut.ListingsRemoved != 1 || pruneOut.ListingsKept != 1 || pruneOut.MarketsRemoved != 1 || pruneOut.MarketsKept != 1 {
		t.Fatalf("unexpected prune result: %+v", pruneOut)
	}

	lhAfter, err := hs.QueryListing(9001, nil)
	if err != nil || len(lhAfter.Points) != 1 || lhAfter.Points[0].Price != 11000 {
		t.Fatalf("expected only recent point after prune, got %+v (err=%v)", lhAfter, err)
	}

	// 3. Invalid older_than returns an error.
	badRes, err := cs.CallTool(ctx, &mcpsdk.CallToolParams{
		Name:      "watch_prune",
		Arguments: map[string]any{"older_than": "not-a-duration"},
	})
	if err == nil && (badRes == nil || !badRes.IsError) {
		t.Fatalf("expected error for invalid older_than")
	}
}

func TestMCPWatchPruneMultiUserIsolation(t *testing.T) {
	cfgDir := t.TempDir()
	t.Setenv("PIK_CONFIG_DIR", cfgDir)

	now := time.Now().UTC()
	oldTS := now.Add(-60 * 24 * time.Hour).Format(time.RFC3339)
	recentTS := now.Add(-2 * 24 * time.Hour).Format(time.RFC3339)

	// Seed per-user watch-history stores under <cfgDir>/users/<uid>/watch-history/.
	aliceHist := service.NewWatchHistoryStore(filepath.Join(cfgDir, "users", "pik-101", "watch-history"))
	bobHist := service.NewWatchHistoryStore(filepath.Join(cfgDir, "users", "pik-202", "watch-history"))

	for _, hs := range []*service.WatchHistoryStore{aliceHist, bobHist} {
		if err := hs.AppendListing(
			domain.ListingHistoryPoint{Timestamp: oldTS, Watch: "cars", ListingID: 777, Event: domain.HistoryEventFirstSeen, Price: 9000},
			domain.ListingHistoryPoint{Timestamp: recentTS, Watch: "cars", ListingID: 777, Event: domain.HistoryEventPriceChanged, Price: 8500, PrevPrice: 9000},
		); err != nil {
			t.Fatalf("AppendListing: %v", err)
		}
	}

	srv := NewServer(&stubGateway{})
	srv.AddReceivingMiddleware(func(next mcpsdk.MethodHandler) mcpsdk.MethodHandler {
		return func(ctx context.Context, method string, req mcpsdk.Request) (mcpsdk.Result, error) {
			if ss, ok := req.GetSession().(*mcpsdk.ServerSession); ok && ss != nil {
				if ip := ss.InitializeParams(); ip != nil && ip.ClientInfo != nil {
					switch ip.ClientInfo.Name {
					case "alice":
						ctx = port.WithRequestAuth(ctx, port.RequestAuth{Strict: true, UserID: "pik-101"})
					case "bob":
						ctx = port.WithRequestAuth(ctx, port.RequestAuth{Strict: true, UserID: "pik-202"})
					}
				}
			}
			return next(ctx, method, req)
		}
	})

	ctx := context.Background()
	st, ct := mcpsdk.NewInMemoryTransports()
	ss, err := srv.Connect(ctx, st, nil)
	if err != nil {
		t.Fatalf("server connect: %v", err)
	}
	defer ss.Close()

	aliceClient := mcpsdk.NewClient(&mcpsdk.Implementation{Name: "alice", Version: "1.0.0"}, nil)
	aliceCS, err := aliceClient.Connect(ctx, ct, nil)
	if err != nil {
		t.Fatalf("alice connect: %v", err)
	}
	defer aliceCS.Close()

	// Alice prunes her own history older than 30d.
	pruneRes, err := aliceCS.CallTool(ctx, &mcpsdk.CallToolParams{
		Name:      "watch_prune",
		Arguments: map[string]any{"older_than": "30d"},
	})
	if err != nil || pruneRes.IsError {
		t.Fatalf("alice watch_prune: err=%v res=%+v", err, pruneRes)
	}

	aliceAfter, err := aliceHist.QueryListing(777, nil)
	if err != nil || len(aliceAfter.Points) != 1 {
		t.Fatalf("expected alice to have 1 point left after prune, got %+v (err=%v)", aliceAfter, err)
	}
	bobAfter, err := bobHist.QueryListing(777, nil)
	if err != nil || len(bobAfter.Points) != 2 {
		t.Fatalf("expected bob's history to remain untouched (2 points), got %+v (err=%v)", bobAfter, err)
	}
}
