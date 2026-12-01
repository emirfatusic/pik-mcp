package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/mustafaGlobal/pik-mcp/internal/adapter/out/pik"
	"github.com/mustafaGlobal/pik-mcp/internal/core/domain"
	"github.com/mustafaGlobal/pik-mcp/internal/core/port"
)

type progressStubGateway struct {
	stubGateway
	searchFn  func(context.Context, domain.SearchQuery) (domain.SearchResult, error)
	listingFn func(context.Context, int) (domain.ListingDetail, error)
}

func (g *progressStubGateway) SearchAds(ctx context.Context, q domain.SearchQuery) (domain.SearchResult, error) {
	if g.searchFn != nil {
		return g.searchFn(ctx, q)
	}
	return g.stubGateway.SearchAds(ctx, q)
}

func (g *progressStubGateway) Listing(ctx context.Context, id int) (domain.ListingDetail, error) {
	if g.listingFn != nil {
		return g.listingFn(ctx, id)
	}
	return g.stubGateway.Listing(ctx, id)
}

type progressCollector struct {
	mu     sync.Mutex
	events []*mcpsdk.ProgressNotificationParams
	notify chan struct{}
}

func (c *progressCollector) handler(_ context.Context, req *mcpsdk.ProgressNotificationClientRequest) {
	c.mu.Lock()
	cp := *req.Params
	c.events = append(c.events, &cp)
	ch := c.notify
	c.mu.Unlock()
	if ch != nil {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
}

func (c *progressCollector) snapshot() []*mcpsdk.ProgressNotificationParams {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]*mcpsdk.ProgressNotificationParams, len(c.events))
	copy(out, c.events)
	return out
}

// waitForCount waits until at least n notifications have been delivered to the
// async client handler (or until timeout expires), then returns a snapshot.
func (c *progressCollector) waitForCount(n int, timeout time.Duration) []*mcpsdk.ProgressNotificationParams {
	deadline := time.NewTimer(timeout)
	defer deadline.Stop()
	for {
		out := c.snapshot()
		if len(out) >= n {
			return out
		}
		select {
		case <-c.notify:
		case <-deadline.C:
			return c.snapshot()
		}
	}
}

func (c *progressCollector) reset() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.events = nil
}

func assertMonotonicProgress(t *testing.T, events []*mcpsdk.ProgressNotificationParams, wantToken any) {
	t.Helper()
	if len(events) == 0 {
		t.Fatalf("expected progress notifications, got none")
	}
	var prev float64
	for i, ev := range events {
		if ev.ProgressToken != wantToken {
			t.Errorf("event[%d]: ProgressToken = %#v, want %#v", i, ev.ProgressToken, wantToken)
		}
		if ev.Progress <= prev {
			t.Errorf("event[%d]: progress %v is not strictly greater than previous %v (events=%+v)", i, ev.Progress, prev, events)
		}
		if ev.Total > 0 && ev.Progress > ev.Total {
			t.Errorf("event[%d]: progress %v exceeds total %v", i, ev.Progress, ev.Total)
		}
		prev = ev.Progress
	}
}

func connectProgressClient(t *testing.T, server *mcpsdk.Server) (*mcpsdk.ClientSession, *progressCollector) {
	t.Helper()
	ctx := context.Background()
	t1, t2 := mcpsdk.NewInMemoryTransports()
	ss, err := server.Connect(ctx, t1, nil)
	if err != nil {
		t.Fatalf("server connect: %v", err)
	}
	t.Cleanup(func() { _ = ss.Close() })

	collector := &progressCollector{notify: make(chan struct{}, 32)}
	client := mcpsdk.NewClient(
		&mcpsdk.Implementation{Name: "progress-test-client", Version: "1.0.0"},
		&mcpsdk.ClientOptions{
			ProgressNotificationHandler: collector.handler,
		},
	)
	cs, err := client.Connect(ctx, t2, nil)
	if err != nil {
		t.Fatalf("client connect: %v", err)
	}
	t.Cleanup(func() { _ = cs.Close() })
	return cs, collector
}

func TestProgressReporterNilSafety(t *testing.T) {
	var p *progressReporter
	if p.Enabled() {
		t.Fatalf("nil reporter should not be enabled")
	}
	if p.Current() != 0 {
		t.Fatalf("nil reporter Current() = %v, want 0", p.Current())
	}
	p.Report(context.Background(), 1, 5, "noop")
	if got := p.Step(context.Background(), 5, "noop"); got != 0 {
		t.Fatalf("nil reporter Step() = %v, want 0", got)
	}
	if got := p.StepFunc(context.Background(), 5, func(float64) string { return "noop" }); got != 0 {
		t.Fatalf("nil reporter StepFunc() = %v, want 0", got)
	}
	if newProgressReporter(nil) != nil {
		t.Fatalf("newProgressReporter(nil) should return nil")
	}
	if bulkProgressCallback(context.Background(), nil, "refresh") != nil {
		t.Fatalf("bulkProgressCallback(nil) should return nil")
	}
}

func TestMCPProgressSearchListingsMultiPageAndHydrate(t *testing.T) {
	t.Setenv("PIK_CONFIG_DIR", t.TempDir())
	gw := &progressStubGateway{
		searchFn: func(_ context.Context, q domain.SearchQuery) (domain.SearchResult, error) {
			page := q.Page
			if page <= 0 {
				page = 1
			}
			id := page*100 + 1
			return domain.SearchResult{
				Ads: []domain.Ad{
					{ID: id, Title: fmt.Sprintf("Laptop page %d", page), Price: 1200 + float64(page*50), CategoryID: 39, State: "used"},
				},
				Meta: domain.SearchMeta{Total: 3, LastPage: 3, CurrentPage: page, PerPage: 1},
			}, nil
		},
		listingFn: func(_ context.Context, id int) (domain.ListingDetail, error) {
			return domain.ListingDetail{
				ID:               id,
				Title:            fmt.Sprintf("Laptop %d", id),
				Price:            1250,
				CategoryID:       39,
				Status:           "active",
				ShortDescription: "Clean laptop in great condition",
			}, nil
		},
	}

	cs, collector := connectProgressClient(t, NewServer(gw))
	ctx := context.Background()

	// 1. Multi-page search WITH progressToken: expects 3 monotonic notifications with total=3.
	params := &mcpsdk.CallToolParams{
		Name: "search_listings",
		Arguments: map[string]any{
			"keyword":   "laptop",
			"all_pages": true,
			"max_pages": 5,
		},
	}
	params.SetProgressToken("tok-search-pages")
	res, err := cs.CallTool(ctx, params)
	if err != nil || res.IsError {
		t.Fatalf("search_listings all_pages failed: err=%v res=%+v", err, res)
	}
	events := collector.snapshot()
	assertMonotonicProgress(t, events, "tok-search-pages")
	if len(events) != 3 {
		t.Fatalf("expected 3 page progress notifications, got %d: %+v", len(events), events)
	}
	if events[len(events)-1].Progress != 3 || events[len(events)-1].Total != 3 {
		t.Fatalf("final page progress = %v/%v, want 3/3", events[len(events)-1].Progress, events[len(events)-1].Total)
	}

	// 2. Multi-page search WITHOUT progressToken: expects zero notifications and zero errors.
	collector.reset()
	res, err = cs.CallTool(ctx, &mcpsdk.CallToolParams{
		Name: "search_listings",
		Arguments: map[string]any{
			"keyword":   "laptop",
			"all_pages": true,
			"max_pages": 5,
		},
	})
	if err != nil || res.IsError {
		t.Fatalf("search_listings without token failed: err=%v res=%+v", err, res)
	}
	if got := collector.snapshot(); len(got) != 0 {
		t.Fatalf("expected 0 progress notifications without progressToken, got %d", len(got))
	}

	// 3. Combined all_pages=true + verify_details=true: expects 3 page + 3 detail = 6 monotonic notifications.
	collector.reset()
	paramsCombined := &mcpsdk.CallToolParams{
		Name: "search_listings",
		Arguments: map[string]any{
			"keyword":        "laptop",
			"all_pages":      true,
			"max_pages":      5,
			"verify_details": true,
		},
	}
	paramsCombined.SetProgressToken("tok-search-combined")
	res, err = cs.CallTool(ctx, paramsCombined)
	if err != nil || res.IsError {
		t.Fatalf("search_listings combined failed: err=%v res=%+v", err, res)
	}
	events = collector.snapshot()
	assertMonotonicProgress(t, events, "tok-search-combined")
	if len(events) != 6 {
		t.Fatalf("expected 6 progress notifications (3 pages + 3 hydrated), got %d: %+v", len(events), events)
	}
	if events[len(events)-1].Progress != 6 || events[len(events)-1].Total != 6 {
		t.Fatalf("final combined progress = %v/%v, want 6/6", events[len(events)-1].Progress, events[len(events)-1].Total)
	}

	// 4. Single page with include_snippets=true: expects 1 hydration progress notification with total=1.
	collector.reset()
	paramsSnippets := &mcpsdk.CallToolParams{
		Name: "search_listings",
		Arguments: map[string]any{
			"keyword":          "laptop",
			"include_snippets": true,
		},
	}
	paramsSnippets.SetProgressToken("tok-search-snippets")
	res, err = cs.CallTool(ctx, paramsSnippets)
	if err != nil || res.IsError {
		t.Fatalf("search_listings include_snippets failed: err=%v res=%+v", err, res)
	}
	events = collector.snapshot()
	assertMonotonicProgress(t, events, "tok-search-snippets")
	if len(events) != 1 || events[0].Progress != 1 || events[0].Total != 1 {
		t.Fatalf("expected 1/1 snippet hydration progress, got %+v", events)
	}
}

func TestMCPProgressFindDeals(t *testing.T) {
	t.Setenv("PIK_CONFIG_DIR", t.TempDir())
	gw := &progressStubGateway{
		searchFn: func(_ context.Context, q domain.SearchQuery) (domain.SearchResult, error) {
			if q.Keyword != "" {
				return domain.SearchResult{
					Ads: []domain.Ad{
						{ID: 10, Title: "Golf 7 1.6 TDI", Price: 18000, CategoryID: 18, BrandID: 55, ModelID: 550},
						{ID: 11, Title: "Golf 7 1.6 TDI", Price: 18500, CategoryID: 18, BrandID: 55, ModelID: 550},
						{ID: 12, Title: "Golf 7 1.6 TDI", Price: 19000, CategoryID: 18, BrandID: 55, ModelID: 550},
						{ID: 13, Title: "Golf 7 1.6 TDI", Price: 19500, CategoryID: 18, BrandID: 55, ModelID: 550},
					},
					Meta: domain.SearchMeta{Total: 4, LastPage: 1, CurrentPage: 1, PerPage: 40},
				}, nil
			}
			return domain.SearchResult{
				Ads: []domain.Ad{
					{ID: 1, Title: "Golf 7 1.6 TDI", Price: 12000, CategoryID: 18, BrandID: 55, ModelID: 550},
				},
				Meta: domain.SearchMeta{Total: 1, LastPage: 1, CurrentPage: 1, PerPage: 40},
			}, nil
		},
		listingFn: func(_ context.Context, id int) (domain.ListingDetail, error) {
			return domain.ListingDetail{ID: id, Title: "Golf 7 1.6 TDI", Price: 12000, CategoryID: 18, Status: "active"}, nil
		},
	}

	cs, collector := connectProgressClient(t, NewServer(gw))
	ctx := context.Background()

	params := &mcpsdk.CallToolParams{
		Name: "find_deals",
		Arguments: map[string]any{
			"category_id":    18,
			"verify_details": false,
			"max_pages":      1,
		},
	}
	params.SetProgressToken("tok-deals")
	res, err := cs.CallTool(ctx, params)
	if err != nil || res.IsError {
		t.Fatalf("find_deals failed: err=%v res=%+v", err, res)
	}
	events := collector.snapshot()
	assertMonotonicProgress(t, events, "tok-deals")
	var sawCollect, sawBench bool
	for _, ev := range events {
		if strings.Contains(ev.Message, "collecting candidates") {
			sawCollect = true
		}
		if strings.Contains(ev.Message, "benchmarking") {
			sawBench = true
		}
	}
	if !sawCollect || !sawBench {
		t.Fatalf("expected both candidate collection and benchmarking progress, got %+v", events)
	}
}

func TestMCPProgressWatchRunAll(t *testing.T) {
	t.Setenv("PIK_CONFIG_DIR", t.TempDir())
	gw := &progressStubGateway{
		searchFn: func(_ context.Context, q domain.SearchQuery) (domain.SearchResult, error) {
			return domain.SearchResult{
				Ads:  []domain.Ad{{ID: 101, Title: "Match " + q.Keyword, Price: 500}},
				Meta: domain.SearchMeta{Total: 1, LastPage: 1, CurrentPage: 1, PerPage: 40},
			}, nil
		},
	}

	cs, collector := connectProgressClient(t, NewServer(gw))
	ctx := context.Background()

	for _, name := range []string{"alpha", "beta", "gamma"} {
		res, err := cs.CallTool(ctx, &mcpsdk.CallToolParams{
			Name:      "watch_add",
			Arguments: map[string]any{"name": name, "keyword": name},
		})
		if err != nil || res.IsError {
			t.Fatalf("watch_add %s failed: err=%v res=%+v", name, err, res)
		}
	}

	params := &mcpsdk.CallToolParams{
		Name:      "watch_run",
		Arguments: map[string]any{"all": true},
	}
	params.SetProgressToken("tok-watch-all")
	res, err := cs.CallTool(ctx, params)
	if err != nil || res.IsError {
		t.Fatalf("watch_run all failed: err=%v res=%+v", err, res)
	}
	events := collector.snapshot()
	assertMonotonicProgress(t, events, "tok-watch-all")
	if len(events) != 3 {
		t.Fatalf("expected 3 watch progress notifications, got %d: %+v", len(events), events)
	}
	if events[2].Progress != 3 || events[2].Total != 3 {
		t.Fatalf("final watch progress = %v/%v, want 3/3", events[2].Progress, events[2].Total)
	}
	for i, name := range []string{"alpha", "beta", "gamma"} {
		if !strings.Contains(events[i].Message, name) {
			t.Errorf("event[%d] message %q does not mention watch %q", i, events[i].Message, name)
		}
	}
}

func TestMCPProgressBulkSellerTools(t *testing.T) {
	t.Setenv("PIK_CONFIG_DIR", t.TempDir())
	t.Setenv("PIK_TOKEN", "tok-bulk-progress")

	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/me":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"user": map[string]any{"id": 42, "username": "seller"},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/users/seller/listings":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{
					{"id": 101, "title": "Item One", "price": 100.0, "category_id": 18, "date": 1700000100},
					{"id": 102, "title": "Item Two", "price": 200.0, "category_id": 18, "date": 1700000200},
					{"id": 103, "title": "Item Three", "price": 300.0, "category_id": 18, "date": 1700000300},
				},
				"meta": map[string]any{"total": 3, "last_page": 1, "current_page": 1, "per_page": 40},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/listing/refresh/limits":
			_ = json.NewEncoder(w).Encode(map[string]any{"free_limit": 5, "free_count": 0})
		case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/listings/"):
			idStr := strings.TrimPrefix(r.URL.Path, "/listings/")
			id, _ := strconv.Atoi(idStr)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id": id, "title": fmt.Sprintf("Item %d", id), "price": float64(id) * 10, "status": "active",
			})
		case r.Method == http.MethodPut && strings.HasSuffix(r.URL.Path, "/refresh"):
			_ = json.NewEncoder(w).Encode(map[string]any{"message": "ok"})
		case r.Method == http.MethodPut && strings.HasPrefix(r.URL.Path, "/listings/"):
			_ = json.NewEncoder(w).Encode(map[string]any{"message": "updated"})
		default:
			http.NotFound(w, r)
		}
	}))
	defer api.Close()

	gw := pik.NewClientWithOptions(port.HTTPOptions{
		BaseURL:     api.URL,
		NoCache:     true,
		RPS:         100,
		Concurrency: 4,
		MaxRetries:  0,
	})
	server := NewServerWithOptions(gw, ServerOptions{EnableWrites: true})
	cs, collector := connectProgressClient(t, server)
	ctx := context.Background()

	// 1. refresh_listings_bulk WITH progressToken
	pRefresh := &mcpsdk.CallToolParams{
		Name:      "refresh_listings_bulk",
		Arguments: map[string]any{"confirm": true},
	}
	pRefresh.SetProgressToken("tok-bulk-refresh")
	res, err := cs.CallTool(ctx, pRefresh)
	if err != nil || res.IsError {
		t.Fatalf("refresh_listings_bulk failed: err=%v res=%+v", err, res)
	}
	events := collector.waitForCount(3, 2*time.Second)
	assertMonotonicProgress(t, events, "tok-bulk-refresh")
	if len(events) != 3 {
		t.Fatalf("expected 3 refresh progress notifications, got %d: %+v", len(events), events)
	}
	if events[2].Progress != 3 || events[2].Total != 3 {
		t.Fatalf("final refresh progress = %v/%v, want 3/3", events[2].Progress, events[2].Total)
	}

	// 2. update_prices_bulk WITH progressToken (explicit IDs)
	collector.reset()
	pPrice := &mcpsdk.CallToolParams{
		Name: "update_prices_bulk",
		Arguments: map[string]any{
			"ids":     []int{101, 102, 103},
			"mode":    "percent",
			"amount":  -10,
			"confirm": true,
		},
	}
	pPrice.SetProgressToken(42)
	res, err = cs.CallTool(ctx, pPrice)
	if err != nil || res.IsError {
		t.Fatalf("update_prices_bulk failed: err=%v res=%+v", err, res)
	}
	events = collector.waitForCount(3, 2*time.Second)
	// Numeric progress tokens round-trip through JSON as float64.
	assertMonotonicProgress(t, events, float64(42))
	if len(events) != 3 {
		t.Fatalf("expected 3 price update progress notifications, got %d: %+v", len(events), events)
	}
	if events[2].Progress != 3 || events[2].Total != 3 {
		t.Fatalf("final price update progress = %v/%v, want 3/3", events[2].Progress, events[2].Total)
	}

	// 3. update_prices_bulk WITHOUT progressToken: zero notifications, zero errors.
	collector.reset()
	res, err = cs.CallTool(ctx, &mcpsdk.CallToolParams{
		Name: "update_prices_bulk",
		Arguments: map[string]any{
			"ids":     []int{101, 102},
			"mode":    "percent",
			"amount":  -5,
			"confirm": false,
		},
	})
	if err != nil || res.IsError {
		t.Fatalf("update_prices_bulk without token failed: err=%v res=%+v", err, res)
	}
	if got := collector.snapshot(); len(got) != 0 {
		t.Fatalf("expected 0 progress notifications without token, got %d", len(got))
	}
}
