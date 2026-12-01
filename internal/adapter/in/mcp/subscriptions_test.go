package mcp

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/mustafaGlobal/pik-mcp/internal/core/domain"
	"github.com/mustafaGlobal/pik-mcp/internal/core/port"
)

type watchSubStubGateway struct {
	stubGateway

	mu  sync.Mutex
	ads map[string][]domain.Ad
}

func (g *watchSubStubGateway) setAds(keyword string, ads []domain.Ad) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.ads == nil {
		g.ads = make(map[string][]domain.Ad)
	}
	g.ads[strings.ToLower(strings.TrimSpace(keyword))] = append([]domain.Ad(nil), ads...)
}

func (g *watchSubStubGateway) SearchAds(_ context.Context, q domain.SearchQuery) (domain.SearchResult, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	ads := append([]domain.Ad(nil), g.ads[strings.ToLower(strings.TrimSpace(q.Keyword))]...)
	return domain.SearchResult{
		Ads: ads,
		Meta: domain.SearchMeta{
			Total:       len(ads),
			CurrentPage: 1,
			LastPage:    1,
			PerPage:     40,
		},
	}, nil
}

type resourceUpdateCollector struct {
	mu      sync.Mutex
	updates []*mcpsdk.ResourceUpdatedNotificationParams
	notify  chan struct{}
}

func newResourceUpdateCollector() *resourceUpdateCollector {
	return &resourceUpdateCollector{
		notify: make(chan struct{}, 64),
	}
}

func (c *resourceUpdateCollector) handler(_ context.Context, req *mcpsdk.ResourceUpdatedNotificationRequest) {
	if req == nil || req.Params == nil {
		return
	}
	cp := *req.Params
	if req.Params.Meta != nil {
		cp.Meta = make(mcpsdk.Meta, len(req.Params.Meta))
		for k, v := range req.Params.Meta {
			cp.Meta[k] = v
		}
	}
	c.mu.Lock()
	c.updates = append(c.updates, &cp)
	c.mu.Unlock()
	select {
	case c.notify <- struct{}{}:
	default:
	}
}

func (c *resourceUpdateCollector) waitCount(t *testing.T, want int, timeout time.Duration) []*mcpsdk.ResourceUpdatedNotificationParams {
	t.Helper()
	deadline := time.NewTimer(timeout)
	defer deadline.Stop()
	for {
		c.mu.Lock()
		n := len(c.updates)
		if n >= want {
			out := append([]*mcpsdk.ResourceUpdatedNotificationParams(nil), c.updates...)
			c.mu.Unlock()
			return out
		}
		c.mu.Unlock()
		select {
		case <-c.notify:
		case <-deadline.C:
			c.mu.Lock()
			got := len(c.updates)
			c.mu.Unlock()
			t.Fatalf("timed out waiting for %d resource update notifications (got %d)", want, got)
		}
	}
}

func (c *resourceUpdateCollector) reset() {
	c.mu.Lock()
	c.updates = nil
	c.mu.Unlock()
	for {
		select {
		case <-c.notify:
		default:
			return
		}
	}
}

func (c *resourceUpdateCollector) snapshot() []*mcpsdk.ResourceUpdatedNotificationParams {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]*mcpsdk.ResourceUpdatedNotificationParams(nil), c.updates...)
}

func connectSubClient(t *testing.T, server *mcpsdk.Server, clientName string) (*mcpsdk.ClientSession, *mcpsdk.ServerSession, *resourceUpdateCollector, func()) {
	t.Helper()
	ctx := context.Background()
	t1, t2 := mcpsdk.NewInMemoryTransports()
	ss, err := server.Connect(ctx, t1, nil)
	if err != nil {
		t.Fatalf("server connect: %v", err)
	}
	collector := newResourceUpdateCollector()
	client := mcpsdk.NewClient(&mcpsdk.Implementation{Name: clientName, Version: "1.0.0"}, &mcpsdk.ClientOptions{
		ResourceUpdatedHandler: collector.handler,
	})
	cs, err := client.Connect(ctx, t2, nil)
	if err != nil {
		_ = ss.Close()
		t.Fatalf("client connect: %v", err)
	}
	return cs, ss, collector, func() {
		_ = cs.Close()
		_ = ss.Close()
	}
}

func waitForCondition(t *testing.T, timeout time.Duration, desc string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for condition: %s", desc)
}

func TestWatchSubscriptionCapabilitiesAndValidation(t *testing.T) {
	t.Setenv("PIK_CONFIG_DIR", t.TempDir())
	gw := &watchSubStubGateway{}
	server := NewServer(gw)
	cs, _, _, cleanup := connectSubClient(t, server, "sub-caps-client")
	defer cleanup()

	initRes := cs.InitializeResult()
	if initRes == nil || initRes.Capabilities == nil || initRes.Capabilities.Resources == nil {
		t.Fatalf("expected server resources capability to be advertised, got %#v", initRes)
	}
	if !initRes.Capabilities.Resources.Subscribe {
		t.Fatalf("expected server resources.subscribe capability to be true")
	}

	ctx := context.Background()
	tmplList, err := cs.ListResourceTemplates(ctx, nil)
	if err != nil {
		t.Fatalf("ListResourceTemplates: %v", err)
	}
	foundWatchTmpl := false
	for _, tmpl := range tmplList.ResourceTemplates {
		if tmpl.URITemplate == watchResourceTemplate {
			foundWatchTmpl = true
		}
	}
	if !foundWatchTmpl {
		t.Fatalf("ListResourceTemplates missing %s", watchResourceTemplate)
	}

	if err := cs.Subscribe(ctx, &mcpsdk.SubscribeParams{URI: watchesResourceURI}); err != nil {
		t.Fatalf("Subscribe(%s): %v", watchesResourceURI, err)
	}
	if err := cs.Subscribe(ctx, &mcpsdk.SubscribeParams{URI: watchResourceURI("golf7")}); err != nil {
		t.Fatalf("Subscribe(pik://watches/golf7): %v", err)
	}

	for _, badURI := range []string{
		categoriesResourceURI,
		"pik://watches/",
		"pik://watches/a/b",
		"pik://unknown",
	} {
		if err := validateWatchSubscriptionURI(badURI); err == nil {
			t.Errorf("expected validateWatchSubscriptionURI(%q) to fail, got nil", badURI)
		}
	}

	if err := cs.Unsubscribe(ctx, &mcpsdk.UnsubscribeParams{URI: watchesResourceURI}); err != nil {
		t.Fatalf("Unsubscribe(%s): %v", watchesResourceURI, err)
	}
	if err := cs.Unsubscribe(ctx, &mcpsdk.UnsubscribeParams{URI: watchResourceURI("golf7")}); err != nil {
		t.Fatalf("Unsubscribe(pik://watches/golf7): %v", err)
	}
}

func TestWatchDetailResourceRead(t *testing.T) {
	t.Setenv("PIK_CONFIG_DIR", t.TempDir())
	gw := &watchSubStubGateway{}
	gw.setAds("golf 7", []domain.Ad{
		{ID: 1001, Title: "VW Golf 7", Price: 18500, Status: "active", Available: true},
	})
	server := NewServer(gw)
	cs, _, _, cleanup := connectSubClient(t, server, "watch-detail-client")
	defer cleanup()

	ctx := context.Background()
	if _, err := cs.CallTool(ctx, &mcpsdk.CallToolParams{
		Name: "watch_add",
		Arguments: map[string]any{
			"name":    "golf7",
			"keyword": "golf 7",
		},
	}); err != nil {
		t.Fatalf("watch_add: %v", err)
	}
	if _, err := cs.CallTool(ctx, &mcpsdk.CallToolParams{
		Name:      "watch_run",
		Arguments: map[string]any{"name": "golf7"},
	}); err != nil {
		t.Fatalf("watch_run: %v", err)
	}

	res, err := cs.ReadResource(ctx, &mcpsdk.ReadResourceParams{URI: watchResourceURI("golf7")})
	if err != nil {
		t.Fatalf("ReadResource(pik://watches/golf7): %v", err)
	}
	if len(res.Contents) != 1 {
		t.Fatalf("expected 1 content item, got %d", len(res.Contents))
	}
	var out watchDetailResourceOutput
	if err := json.Unmarshal([]byte(res.Contents[0].Text), &out); err != nil {
		t.Fatalf("unmarshal watch detail resource: %v", err)
	}
	if out.Watch.Name != "golf7" || out.Watch.Listings != 1 || out.Watch.UnseenCount != 1 {
		t.Fatalf("unexpected watch detail summary: %+v", out.Watch)
	}
	if len(out.UnseenEvents) != 1 || out.UnseenEvents[0].ID != 1001 {
		t.Fatalf("unexpected unseen events: %+v", out.UnseenEvents)
	}

	if _, err := cs.ReadResource(ctx, &mcpsdk.ReadResourceParams{URI: watchResourceURI("does-not-exist")}); err == nil {
		t.Fatalf("expected error for missing watch resource")
	}
	if _, err := cs.ReadResource(ctx, &mcpsdk.ReadResourceParams{URI: "pik://watches/"}); err == nil {
		t.Fatalf("expected error for empty watch name URI")
	}
}

func TestWatchSubscriptionEventEmissionAndNoOpRuns(t *testing.T) {
	t.Setenv("PIK_CONFIG_DIR", t.TempDir())
	gw := &watchSubStubGateway{}
	gw.setAds("golf 7", []domain.Ad{
		{ID: 1001, Title: "VW Golf 7", Price: 18500, Status: "active", Available: true},
	})
	server := NewServer(gw)
	cs, _, collector, cleanup := connectSubClient(t, server, "watch-emit-client")
	defer cleanup()

	ctx := context.Background()
	if err := cs.Subscribe(ctx, &mcpsdk.SubscribeParams{URI: watchesResourceURI}); err != nil {
		t.Fatalf("Subscribe(pik://watches): %v", err)
	}
	if err := cs.Subscribe(ctx, &mcpsdk.SubscribeParams{URI: watchResourceURI("golf7")}); err != nil {
		t.Fatalf("Subscribe(pik://watches/golf7): %v", err)
	}

	if _, err := cs.CallTool(ctx, &mcpsdk.CallToolParams{
		Name: "watch_add",
		Arguments: map[string]any{
			"name":    "golf7",
			"keyword": "golf 7",
		},
	}); err != nil {
		t.Fatalf("watch_add: %v", err)
	}

	// 1. First run detects a new listing -> notifications for both URIs.
	if _, err := cs.CallTool(ctx, &mcpsdk.CallToolParams{
		Name:      "watch_run",
		Arguments: map[string]any{"name": "golf7"},
	}); err != nil {
		t.Fatalf("watch_run #1: %v", err)
	}
	updates := collector.waitCount(t, 2, 2*time.Second)
	gotURIs := map[string]bool{}
	for _, u := range updates {
		gotURIs[u.URI] = true
		if u.Meta != nil {
			if _, leaked := u.Meta[watchNotifyOwnerMetaKey]; leaked {
				t.Fatalf("internal routing key %q leaked in notification _meta: %+v", watchNotifyOwnerMetaKey, u.Meta)
			}
		}
	}
	if !gotURIs[watchesResourceURI] || !gotURIs[watchResourceURI("golf7")] {
		t.Fatalf("expected updates for %s and %s, got %+v", watchesResourceURI, watchResourceURI("golf7"), gotURIs)
	}

	// 2. Second run with unchanged listings -> no notifications.
	collector.reset()
	if _, err := cs.CallTool(ctx, &mcpsdk.CallToolParams{
		Name:      "watch_run",
		Arguments: map[string]any{"name": "golf7"},
	}); err != nil {
		t.Fatalf("watch_run #2: %v", err)
	}
	time.Sleep(50 * time.Millisecond)
	if got := collector.snapshot(); len(got) != 0 {
		t.Fatalf("expected 0 notifications on unchanged run, got %d: %+v", len(got), got)
	}

	// 3. Third run with a price drop -> notifications emitted again.
	gw.setAds("golf 7", []domain.Ad{
		{ID: 1001, Title: "VW Golf 7", Price: 16900, Status: "active", Available: true},
	})
	if _, err := cs.CallTool(ctx, &mcpsdk.CallToolParams{
		Name:      "watch_run",
		Arguments: map[string]any{"name": "golf7"},
	}); err != nil {
		t.Fatalf("watch_run #3: %v", err)
	}
	updates = collector.waitCount(t, 2, 2*time.Second)
	if len(updates) != 2 {
		t.Fatalf("expected 2 notifications on price change, got %d", len(updates))
	}

	// 4. Fourth run with listing removed only -> no new/price-changed notification.
	collector.reset()
	gw.setAds("golf 7", nil)
	if _, err := cs.CallTool(ctx, &mcpsdk.CallToolParams{
		Name:      "watch_run",
		Arguments: map[string]any{"name": "golf7"},
	}); err != nil {
		t.Fatalf("watch_run #4: %v", err)
	}
	time.Sleep(50 * time.Millisecond)
	if got := collector.snapshot(); len(got) != 0 {
		t.Fatalf("expected 0 notifications on removal-only run, got %d: %+v", len(got), got)
	}
}

func TestWatchSubscriptionRunAllDeduplicatesWatchesURI(t *testing.T) {
	t.Setenv("PIK_CONFIG_DIR", t.TempDir())
	gw := &watchSubStubGateway{}
	gw.setAds("golf 7", []domain.Ad{
		{ID: 2001, Title: "VW Golf 7", Price: 17000, Status: "active", Available: true},
	})
	gw.setAds("passat", nil)

	server := NewServer(gw)
	cs, _, collector, cleanup := connectSubClient(t, server, "watch-all-client")
	defer cleanup()

	ctx := context.Background()
	for _, uri := range []string{watchesResourceURI, watchResourceURI("golf7"), watchResourceURI("passat")} {
		if err := cs.Subscribe(ctx, &mcpsdk.SubscribeParams{URI: uri}); err != nil {
			t.Fatalf("Subscribe(%s): %v", uri, err)
		}
	}
	for name, kw := range map[string]string{"golf7": "golf 7", "passat": "passat"} {
		if _, err := cs.CallTool(ctx, &mcpsdk.CallToolParams{
			Name:      "watch_add",
			Arguments: map[string]any{"name": name, "keyword": kw},
		}); err != nil {
			t.Fatalf("watch_add(%s): %v", name, err)
		}
	}

	if _, err := cs.CallTool(ctx, &mcpsdk.CallToolParams{
		Name:      "watch_run",
		Arguments: map[string]any{"all": true},
	}); err != nil {
		t.Fatalf("watch_run(all=true): %v", err)
	}

	updates := collector.waitCount(t, 2, 2*time.Second)
	time.Sleep(50 * time.Millisecond)
	updates = collector.snapshot()
	if len(updates) != 2 {
		t.Fatalf("expected exactly 2 notifications (pik://watches and pik://watches/golf7), got %d: %+v", len(updates), updates)
	}
	got := map[string]int{}
	for _, u := range updates {
		got[u.URI]++
	}
	if got[watchesResourceURI] != 1 || got[watchResourceURI("golf7")] != 1 || got[watchResourceURI("passat")] != 0 {
		t.Fatalf("unexpected run-all notification counts: %+v", got)
	}
}

func TestWatchSubscriptionMultiUserIsolation(t *testing.T) {
	t.Setenv("PIK_CONFIG_DIR", t.TempDir())
	gw := &watchSubStubGateway{}
	gw.setAds("alice-item", []domain.Ad{
		{ID: 3001, Title: "Alice Item", Price: 500, Status: "active", Available: true},
	})
	gw.setAds("bob-item", []domain.Ad{
		{ID: 4001, Title: "Bob Item", Price: 700, Status: "active", Available: true},
	})

	server := NewServer(gw)
	// Attach per-client user identity via receiving middleware, mirroring OAuth
	// middleware attaching RequestAuth in multi-user remote mode.
	server.AddReceivingMiddleware(func(next mcpsdk.MethodHandler) mcpsdk.MethodHandler {
		return func(ctx context.Context, method string, req mcpsdk.Request) (mcpsdk.Result, error) {
			if ss, ok := req.GetSession().(*mcpsdk.ServerSession); ok && ss != nil {
				if ip := ss.InitializeParams(); ip != nil && ip.ClientInfo != nil {
					switch {
					case strings.HasPrefix(ip.ClientInfo.Name, "alice"):
						ctx = port.WithRequestAuth(ctx, port.RequestAuth{Strict: true, UserID: "user-alice"})
					case strings.HasPrefix(ip.ClientInfo.Name, "bob"):
						ctx = port.WithRequestAuth(ctx, port.RequestAuth{Strict: true, UserID: "user-bob"})
					}
				}
			}
			return next(ctx, method, req)
		}
	})

	alice1, _, alice1Col, cleanupA1 := connectSubClient(t, server, "alice-1")
	defer cleanupA1()
	alice2, _, alice2Col, cleanupA2 := connectSubClient(t, server, "alice-2")
	defer cleanupA2()
	bob1, _, bob1Col, cleanupB1 := connectSubClient(t, server, "bob-1")
	defer cleanupB1()

	ctx := context.Background()
	for _, cs := range []*mcpsdk.ClientSession{alice1, alice2, bob1} {
		if err := cs.Subscribe(ctx, &mcpsdk.SubscribeParams{URI: watchesResourceURI}); err != nil {
			t.Fatalf("Subscribe(pik://watches): %v", err)
		}
		if err := cs.Subscribe(ctx, &mcpsdk.SubscribeParams{URI: watchResourceURI("shared")}); err != nil {
			t.Fatalf("Subscribe(pik://watches/shared): %v", err)
		}
	}

	// Alice adds & runs watch "shared" -> only alice1 and alice2 receive notifications.
	if _, err := alice1.CallTool(ctx, &mcpsdk.CallToolParams{
		Name:      "watch_add",
		Arguments: map[string]any{"name": "shared", "keyword": "alice-item"},
	}); err != nil {
		t.Fatalf("alice watch_add: %v", err)
	}
	if _, err := alice1.CallTool(ctx, &mcpsdk.CallToolParams{
		Name:      "watch_run",
		Arguments: map[string]any{"name": "shared"},
	}); err != nil {
		t.Fatalf("alice watch_run: %v", err)
	}

	alice1Col.waitCount(t, 2, 2*time.Second)
	alice2Col.waitCount(t, 2, 2*time.Second)
	time.Sleep(50 * time.Millisecond)
	if got := bob1Col.snapshot(); len(got) != 0 {
		t.Fatalf("multi-user isolation breach: bob received %d notifications for alice's watch: %+v", len(got), got)
	}

	// Bob adds & runs his own watch "shared" -> only bob1 receives notifications.
	alice1Col.reset()
	alice2Col.reset()
	if _, err := bob1.CallTool(ctx, &mcpsdk.CallToolParams{
		Name:      "watch_add",
		Arguments: map[string]any{"name": "shared", "keyword": "bob-item"},
	}); err != nil {
		t.Fatalf("bob watch_add: %v", err)
	}
	if _, err := bob1.CallTool(ctx, &mcpsdk.CallToolParams{
		Name:      "watch_run",
		Arguments: map[string]any{"name": "shared"},
	}); err != nil {
		t.Fatalf("bob watch_run: %v", err)
	}

	bob1Col.waitCount(t, 2, 2*time.Second)
	time.Sleep(50 * time.Millisecond)
	if got := alice1Col.snapshot(); len(got) != 0 {
		t.Fatalf("multi-user isolation breach: alice1 received %d notifications for bob's watch", len(got))
	}
	if got := alice2Col.snapshot(); len(got) != 0 {
		t.Fatalf("multi-user isolation breach: alice2 received %d notifications for bob's watch", len(got))
	}
}

func TestWatchSubscriptionUnsubscribeAndSessionCloseCleanup(t *testing.T) {
	t.Setenv("PIK_CONFIG_DIR", t.TempDir())
	gw := &watchSubStubGateway{}
	gw.setAds("golf 7", []domain.Ad{
		{ID: 5001, Title: "VW Golf 7", Price: 15000, Status: "active", Available: true},
	})

	hub := newWatchSubscriptionHub()
	server := mcpsdk.NewServer(&mcpsdk.Implementation{
		Name:    "pik-mcp-test",
		Version: "0.1.0",
	}, &mcpsdk.ServerOptions{
		SubscribeHandler:   hub.subscribe,
		UnsubscribeHandler: hub.unsubscribe,
	})
	hub.attachServer(server)
	server.AddSendingMiddleware(hub.sendingMiddleware())
	registerDataResources(server, gw)
	registerWatchTools(server, gw, hub)

	cs1, ss1, col1, cleanup1 := connectSubClient(t, server, "client-1")
	defer cleanup1()
	cs2, ss2, col2, cleanup2 := connectSubClient(t, server, "client-2")
	defer cleanup2()

	ctx := context.Background()
	for _, cs := range []*mcpsdk.ClientSession{cs1, cs2} {
		if err := cs.Subscribe(ctx, &mcpsdk.SubscribeParams{URI: watchesResourceURI}); err != nil {
			t.Fatalf("Subscribe(pik://watches): %v", err)
		}
		if err := cs.Subscribe(ctx, &mcpsdk.SubscribeParams{URI: watchResourceURI("golf7")}); err != nil {
			t.Fatalf("Subscribe(pik://watches/golf7): %v", err)
		}
	}
	waitForCondition(t, 2*time.Second, "2 subscribers for pik://watches and pik://watches/golf7", func() bool {
		return hub.subscriberCount(ownerUserID, watchesResourceURI) == 2 &&
			hub.subscriberCount(ownerUserID, watchResourceURI("golf7")) == 2 &&
			hub.sessionCount() == 2
	})

	// Unsubscribe client-1 from pik://watches only.
	if err := cs1.Unsubscribe(ctx, &mcpsdk.UnsubscribeParams{URI: watchesResourceURI}); err != nil {
		t.Fatalf("Unsubscribe(pik://watches): %v", err)
	}
	waitForCondition(t, 2*time.Second, "1 subscriber for pik://watches after unsubscribe", func() bool {
		return hub.subscriberCount(ownerUserID, watchesResourceURI) == 1
	})

	if _, err := cs1.CallTool(ctx, &mcpsdk.CallToolParams{
		Name:      "watch_add",
		Arguments: map[string]any{"name": "golf7", "keyword": "golf 7"},
	}); err != nil {
		t.Fatalf("watch_add: %v", err)
	}
	if _, err := cs1.CallTool(ctx, &mcpsdk.CallToolParams{
		Name:      "watch_run",
		Arguments: map[string]any{"name": "golf7"},
	}); err != nil {
		t.Fatalf("watch_run #1: %v", err)
	}

	col1.waitCount(t, 1, 2*time.Second)
	col2.waitCount(t, 2, 2*time.Second)
	time.Sleep(50 * time.Millisecond)
	if got := col1.snapshot(); len(got) != 1 || got[0].URI != watchResourceURI("golf7") {
		t.Fatalf("client-1 expected only %s after unsubscribing from %s, got %+v", watchResourceURI("golf7"), watchesResourceURI, got)
	}

	// Unsubscribe client-1 from pik://watches/golf7 too -> client-1 receives nothing on next change.
	col1.reset()
	col2.reset()
	if err := cs1.Unsubscribe(ctx, &mcpsdk.UnsubscribeParams{URI: watchResourceURI("golf7")}); err != nil {
		t.Fatalf("Unsubscribe(pik://watches/golf7): %v", err)
	}
	waitForCondition(t, 2*time.Second, "1 subscriber for pik://watches/golf7 after unsubscribe", func() bool {
		return hub.subscriberCount(ownerUserID, watchResourceURI("golf7")) == 1
	})
	gw.setAds("golf 7", []domain.Ad{
		{ID: 5001, Title: "VW Golf 7", Price: 14000, Status: "active", Available: true},
	})
	if _, err := cs1.CallTool(ctx, &mcpsdk.CallToolParams{
		Name:      "watch_run",
		Arguments: map[string]any{"name": "golf7"},
	}); err != nil {
		t.Fatalf("watch_run #2: %v", err)
	}
	col2.waitCount(t, 2, 2*time.Second)
	time.Sleep(50 * time.Millisecond)
	if got := col1.snapshot(); len(got) != 0 {
		t.Fatalf("client-1 expected 0 notifications after full unsubscribe, got %+v", got)
	}

	// Close both sessions and verify the disconnect watcher cleans up all hub state.
	_ = cs1.Close()
	_ = ss1.Close()
	_ = cs2.Close()
	_ = ss2.Close()

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if hub.sessionCount() == 0 &&
			hub.subscriberCount(ownerUserID, watchesResourceURI) == 0 &&
			hub.subscriberCount(ownerUserID, watchResourceURI("golf7")) == 0 {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("expected hub to clean up closed sessions, got sessionCount=%d watches=%d golf7=%d",
		hub.sessionCount(),
		hub.subscriberCount(ownerUserID, watchesResourceURI),
		hub.subscriberCount(ownerUserID, watchResourceURI("golf7")),
	)
}
