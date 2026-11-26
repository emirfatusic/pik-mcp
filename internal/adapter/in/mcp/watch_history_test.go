package mcp

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/mustafaGlobal/pik-mcp/internal/core/domain"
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
