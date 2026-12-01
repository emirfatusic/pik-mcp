package service

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mustafaGlobal/pik-mcp/internal/core/domain"
	"github.com/mustafaGlobal/pik-mcp/internal/core/port"
)

type watchMockGateway struct {
	searchFn func(q domain.SearchQuery) (domain.SearchResult, error)
	cats     []domain.Category
	attrs    []domain.CategoryAttribute
	locs     []domain.Country
	brands   []domain.Brand
	models   []domain.Model
}

func (g *watchMockGateway) SearchAds(_ context.Context, q domain.SearchQuery) (domain.SearchResult, error) {
	if g.searchFn != nil {
		return g.searchFn(q)
	}
	return domain.SearchResult{}, nil
}
func (g *watchMockGateway) Listing(context.Context, int) (domain.ListingDetail, error) {
	return domain.ListingDetail{}, nil
}
func (g *watchMockGateway) Categories(context.Context) ([]domain.Category, error) { return g.cats, nil }
func (g *watchMockGateway) CategoryAttributes(context.Context, int) ([]domain.CategoryAttribute, error) {
	return g.attrs, nil
}
func (g *watchMockGateway) Locations(context.Context) ([]domain.Country, error) { return g.locs, nil }
func (g *watchMockGateway) Cities(context.Context, int) ([]domain.City, error)  { return nil, nil }
func (g *watchMockGateway) Brands(context.Context, int) ([]domain.Brand, domain.BrandMeta, error) {
	return g.brands, domain.BrandMeta{}, nil
}
func (g *watchMockGateway) Models(context.Context, int, int) ([]domain.Model, error) {
	return g.models, nil
}

func TestWatchStoreCRUDAndUnseen(t *testing.T) {
	store := NewWatchStore(filepath.Join(t.TempDir(), "watches.json"))

	pTo := 15000
	if _, err := store.Add(WatchAddOptions{
		Name:        "golf",
		Query:       &domain.WatchQuery{Keyword: "golf 7", CategoryIDs: []int{18}, PriceTo: &pTo},
		MinDiscount: 15,
	}); err != nil {
		t.Fatalf("Add: %v", err)
	}
	if _, err := store.Add(WatchAddOptions{Name: "golf", Search: "golf"}); err == nil {
		t.Fatal("expected duplicate Add without Force to fail")
	}
	if _, err := store.Add(WatchAddOptions{Name: "golf", Search: "golf 8", Force: true}); err != nil {
		t.Fatalf("Add with Force: %v", err)
	}

	list, err := store.List()
	if err != nil || len(list) != 1 || list[0].Search != "golf 8" {
		t.Fatalf("List = %+v, err=%v", list, err)
	}

	if err := store.Remove("golf"); err != nil {
		t.Fatalf("Remove: %v", err)
	}
	if err := store.Remove("golf"); err == nil {
		t.Fatal("expected removing missing watch to fail")
	}
}

func TestRunWatchWithDealBenchmarkingAndAll(t *testing.T) {
	store := NewWatchStore(filepath.Join(t.TempDir(), "watches.json"))
	gw := &watchMockGateway{
		searchFn: func(q domain.SearchQuery) (domain.SearchResult, error) {
			// Benchmark peer lookup (when no PriceTo cap is set and BrandIDs/ModelIDs match)
			if q.PriceTo == nil && len(q.BrandIDs) == 1 && len(q.ModelIDs) == 1 {
				return domain.SearchResult{
					Ads: []domain.Ad{
						{ID: 101, Title: "Golf 7 1.6 TDI", Price: 20000, Available: true, Status: "active", CategoryID: 18, BrandID: 1, ModelID: 2},
						{ID: 102, Title: "Golf 7 1.6 TDI", Price: 20000, Available: true, Status: "active", CategoryID: 18, BrandID: 1, ModelID: 2},
						{ID: 103, Title: "Golf 7 1.6 TDI", Price: 20000, Available: true, Status: "active", CategoryID: 18, BrandID: 1, ModelID: 2},
						{ID: 104, Title: "Golf 7 1.6 TDI", Price: 20000, Available: true, Status: "active", CategoryID: 18, BrandID: 1, ModelID: 2},
					},
					Meta: domain.SearchMeta{Total: 4, LastPage: 1, CurrentPage: 1, PerPage: 40},
				}, nil
			}
			// Watch search results (capped at 16000)
			if q.Keyword == "iphone" {
				return domain.SearchResult{
					Ads:  []domain.Ad{{ID: 500, Title: "iPhone 15", Price: 1200, Available: true, Status: "active"}},
					Meta: domain.SearchMeta{Total: 1, LastPage: 1, CurrentPage: 1, PerPage: 40},
				}, nil
			}
			return domain.SearchResult{
				Ads: []domain.Ad{
					{ID: 10, Title: "Golf 7 1.6 TDI", Price: 15000, Available: true, Status: "active", CategoryID: 18, BrandID: 1, ModelID: 2, BrandName: "VW", ModelName: "Golf 7"},
					{ID: 11, Title: "Golf 7 1.6 TDI", Price: 19000, Available: true, Status: "active", CategoryID: 18, BrandID: 1, ModelID: 2, BrandName: "VW", ModelName: "Golf 7"},
				},
				Meta: domain.SearchMeta{Total: 2, LastPage: 1, CurrentPage: 1, PerPage: 40},
			}, nil
		},
	}

	pTo := 19500
	if _, err := store.Add(WatchAddOptions{
		Name: "golf-deals",
		Query: &domain.WatchQuery{
			Keyword:     "golf 7",
			CategoryIDs: []int{18},
			PriceTo:     &pTo,
		},
		MinDiscount: 20,
	}); err != nil {
		t.Fatalf("Add golf-deals: %v", err)
	}
	if _, err := store.Add(WatchAddOptions{
		Name:  "phones",
		Query: &domain.WatchQuery{Keyword: "iphone"},
	}); err != nil {
		t.Fatalf("Add phones: %v", err)
	}

	fixedNow := func() time.Time { return time.Date(2026, 11, 18, 12, 0, 0, 0, time.UTC) }
	allRes, err := RunAllWatches(context.Background(), gw, store, WatchRunOptions{Now: fixedNow})
	if err != nil {
		t.Fatalf("RunAllWatches: %v", err)
	}
	if len(allRes.Watches) != 2 || len(allRes.Errors) != 0 {
		t.Fatalf("unexpected RunAllWatches result: %+v", allRes)
	}

	var golfRes domain.WatchRunResult
	for _, w := range allRes.Watches {
		if w.Watch == "golf-deals" {
			golfRes = w
		}
	}
	if golfRes.NewCount != 2 || golfRes.DealCount != 1 {
		t.Fatalf("expected 2 new and 1 deal (15000 vs 20000 median = 25%% off), got %+v", golfRes)
	}
	if !golfRes.Events[0].IsDeal || golfRes.Events[0].Deal == nil || golfRes.Events[0].Deal.DiscountPct < 20 {
		t.Fatalf("expected first event (ID 10) to be flagged as deal: %+v", golfRes.Events[0])
	}
	if golfRes.Events[1].IsDeal {
		t.Fatalf("expected second event (ID 11, 19000 vs 20000 = 5%%) not to be flagged as deal: %+v", golfRes.Events[1])
	}

	entry, err := store.Get("golf-deals")
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if len(entry.UnseenEvents) != 2 {
		t.Fatalf("expected 2 unseen events stored, got %d", len(entry.UnseenEvents))
	}
	if err := store.MarkSeen("golf-deals"); err != nil {
		t.Fatalf("MarkSeen: %v", err)
	}
	entry, _ = store.Get("golf-deals")
	if len(entry.UnseenEvents) != 0 {
		t.Fatalf("expected unseen events cleared after MarkSeen, got %d", len(entry.UnseenEvents))
	}
}

func TestParseWatchSearchString(t *testing.T) {
	gw := &watchMockGateway{
		cats: []domain.Category{{ID: 18, Name: "Automobili"}},
		locs: []domain.Country{{ID: 1, Cantons: []domain.Canton{{ID: 3, Name: "Tuzlanski"}}}},
	}
	q, err := ParseWatchSearchString(context.Background(), gw, `"golf 7" -c Automobili --canton Tuzlanski --price-to 9780 --fuel benzin --has-price`)
	if err != nil {
		t.Fatalf("ParseWatchSearchString: %v", err)
	}
	if q.Keyword != "golf 7" || len(q.CategoryIDs) != 1 || q.CategoryIDs[0] != 18 ||
		len(q.CantonIDs) != 1 || q.CantonIDs[0] != 3 || q.PriceTo == nil || *q.PriceTo != 9780 ||
		q.Fuel != "benzin" || !q.HasPrice {
		t.Fatalf("unexpected parsed WatchQuery: %+v", q)
	}
}

func TestDispatchWatchAlertsWebhooksExecAndDesktop(t *testing.T) {
	type capturedReq struct {
		path    string
		ctype   string
		headers http.Header
		body    string
	}
	var reqs []capturedReq
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		reqs = append(reqs, capturedReq{
			path:    r.URL.RequestURI(),
			ctype:   r.Header.Get("Content-Type"),
			headers: r.Header.Clone(),
			body:    string(b),
		})
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	events := []domain.WatchEvent{
		{Type: domain.WatchEventNew, Name: "cars", ID: 1, Title: "Golf 5", Price: 8000, URL: "https://olx.ba/artikal/1", IsDeal: true, Deal: &domain.WatchDealMatch{DiscountPct: 25}},
		{Type: domain.WatchEventPriceChanged, Name: "cars", ID: 2, Title: "Passat", OldPrice: 12000, Price: 10500, URL: "https://olx.ba/artikal/2"},
		{Type: domain.WatchEventPriceChanged, Name: "cars", ID: 3, Title: "Price Up", OldPrice: 9000, Price: 9500, URL: "https://olx.ba/artikal/3"},
		{Type: domain.WatchEventRemoved, Name: "cars", ID: 4, Title: "Gone"},
	}

	var execCalls []string
	var desktopCalls []string
	errs := DispatchWatchAlerts(context.Background(), "cars", events, AlertSinkConfig{
		Webhooks: []string{
			srv.URL + "/generic",
			srv.URL + "/ntfy/pik-alerts",
			srv.URL + "/bot123/sendMessage?chat_id=999",
		},
		ExecCmd: "echo alert",
		Desktop: true,
		ExecRunner: func(_ context.Context, cmd string, env []string, stdin []byte) error {
			execCalls = append(execCalls, string(stdin)+"|"+strings.Join(env, ";"))
			return nil
		},
		DesktopNotifier: func(_ context.Context, title, body string) error {
			desktopCalls = append(desktopCalls, title+"|"+body)
			return nil
		},
	})
	if len(errs) != 0 {
		t.Fatalf("unexpected alert errors: %v", errs)
	}

	// Only 2 alertable events (ID 1 new + ID 2 price_drop); ID 3 price increase & ID 4 removed are ignored.
	if len(execCalls) != 2 {
		t.Fatalf("expected 2 exec calls (new + price_drop), got %d", len(execCalls))
	}
	if !strings.Contains(execCalls[0], "PIK_EVENT_KIND=new") || !strings.Contains(execCalls[0], "PIK_IS_DEAL=1") {
		t.Errorf("unexpected exec env for new deal: %s", execCalls[0])
	}
	if !strings.Contains(execCalls[1], "PIK_EVENT_KIND=price_drop") {
		t.Errorf("unexpected exec env for price drop: %s", execCalls[1])
	}
	if len(desktopCalls) != 1 || !strings.Contains(desktopCalls[0], "PIK Watch: cars (2)") {
		t.Fatalf("unexpected desktop call: %v", desktopCalls)
	}

	if len(reqs) != 3 {
		t.Fatalf("expected 3 webhook calls, got %d", len(reqs))
	}
	var generic map[string]any
	if err := json.Unmarshal([]byte(reqs[0].body), &generic); err != nil {
		t.Fatalf("generic JSON unmarshal: %v", err)
	}
	if generic["watch"] != "cars" || generic["event_count"] != float64(2) {
		t.Errorf("generic payload = %+v", generic)
	}
	if reqs[1].headers.Get("Title") == "" || reqs[1].headers.Get("Click") != "https://olx.ba/artikal/1" {
		t.Errorf("ntfy headers = %+v", reqs[1].headers)
	}

	// Verify Discord & Telegram format detection explicitly.
	if got := DetectWebhookFormat("https://discord.com/api/webhooks/123/abc", "auto"); got != WebhookFormatDiscord {
		t.Errorf("discord detect = %q", got)
	}
	if got := DetectWebhookFormat("https://api.telegram.org/bot123/sendMessage?chat_id=42", "auto"); got != WebhookFormatTelegram {
		t.Errorf("telegram detect = %q", got)
	}
	if errs := DispatchWatchAlerts(context.Background(), "cars", events[:1], AlertSinkConfig{
		Webhooks:      []string{srv.URL + "/discord"},
		WebhookFormat: WebhookFormatDiscord,
	}); len(errs) != 0 {
		t.Fatalf("discord format dispatch error: %v", errs)
	}
	var discordPayload map[string]any
	if err := json.Unmarshal([]byte(reqs[3].body), &discordPayload); err != nil || discordPayload["content"] == "" {
		t.Errorf("discord payload = %s, err=%v", reqs[3].body, err)
	}
	if errs := DispatchWatchAlerts(context.Background(), "cars", events[:1], AlertSinkConfig{
		Webhooks:      []string{srv.URL + "/tg?chat_id=777"},
		WebhookFormat: WebhookFormatTelegram,
	}); len(errs) != 0 {
		t.Fatalf("telegram format dispatch error: %v", errs)
	}
	var tgPayload map[string]any
	if err := json.Unmarshal([]byte(reqs[4].body), &tgPayload); err != nil || tgPayload["chat_id"] != "777" || tgPayload["text"] == "" {
		t.Errorf("telegram payload = %s, err=%v", reqs[4].body, err)
	}
}

func TestRunWatchDoesNotResurrectOrClobberConcurrentChanges(t *testing.T) {
	ads := []domain.Ad{{ID: 1, Title: "Golf", Price: 1000}}

	t.Run("removed during run", func(t *testing.T) {
		store := NewWatchStore(filepath.Join(t.TempDir(), "watches.json"))
		if _, err := store.Add(WatchAddOptions{Name: "golf", Search: "golf"}); err != nil {
			t.Fatal(err)
		}
		runner := func(context.Context, port.PikGateway, *domain.WatchEntry) ([]domain.Ad, error) {
			if err := store.Remove("golf"); err != nil {
				t.Fatalf("Remove: %v", err)
			}
			return ads, nil
		}
		if _, err := RunWatch(context.Background(), &watchMockGateway{}, store, "golf", WatchRunOptions{SearchRunner: runner}); err != nil {
			t.Fatalf("RunWatch: %v", err)
		}
		list, err := store.List()
		if err != nil {
			t.Fatal(err)
		}
		if len(list) != 0 {
			t.Fatalf("removed watch was resurrected: %+v", list)
		}
	})

	t.Run("replaced during run", func(t *testing.T) {
		store := NewWatchStore(filepath.Join(t.TempDir(), "watches.json"))
		if _, err := store.Add(WatchAddOptions{Name: "golf", Search: "golf"}); err != nil {
			t.Fatal(err)
		}
		runner := func(context.Context, port.PikGateway, *domain.WatchEntry) ([]domain.Ad, error) {
			if _, err := store.Add(WatchAddOptions{Name: "golf", Search: "passat", Force: true}); err != nil {
				t.Fatalf("Add: %v", err)
			}
			return ads, nil
		}
		if _, err := RunWatch(context.Background(), &watchMockGateway{}, store, "golf", WatchRunOptions{SearchRunner: runner}); err != nil {
			t.Fatalf("RunWatch: %v", err)
		}
		e, err := store.Get("golf")
		if err != nil {
			t.Fatal(err)
		}
		if e.Search != "passat" || len(e.Listings) != 0 || len(e.UnseenEvents) != 0 || e.LastRun != "" {
			t.Fatalf("replaced watch was overwritten with stale results: %+v", e)
		}
	})

	t.Run("unchanged watch is persisted", func(t *testing.T) {
		store := NewWatchStore(filepath.Join(t.TempDir(), "watches.json"))
		if _, err := store.Add(WatchAddOptions{Name: "golf", Search: "golf"}); err != nil {
			t.Fatal(err)
		}
		runner := func(context.Context, port.PikGateway, *domain.WatchEntry) ([]domain.Ad, error) {
			return ads, nil
		}
		if _, err := RunWatch(context.Background(), &watchMockGateway{}, store, "golf", WatchRunOptions{SearchRunner: runner}); err != nil {
			t.Fatalf("RunWatch: %v", err)
		}
		e, err := store.Get("golf")
		if err != nil {
			t.Fatal(err)
		}
		if len(e.Listings) != 1 || e.LastRun == "" || len(e.UnseenEvents) != 1 {
			t.Fatalf("expected snapshot persisted, got %+v", e)
		}
	})
}

func TestValidateWebhookURLAndFormat(t *testing.T) {
	validURLs := []string{
		"https://ntfy.sh/pik-alerts",
		"https://discord.com/api/webhooks/123/abc",
		"https://api.telegram.org/bot123:abc/sendMessage?chat_id=42",
		"https://hooks.example.com/pik",
	}
	for _, u := range validURLs {
		got, err := ValidateWebhookURL(u)
		if err != nil || got != u {
			t.Errorf("ValidateWebhookURL(%q) = (%q, %v), want valid", u, got, err)
		}
	}

	blockedURLs := []string{
		"",
		"http://ntfy.sh/pik-alerts",
		"file:///etc/passwd",
		"gopher://127.0.0.1:70/",
		"https://",
		"https://localhost/hook",
		"https://sub.localhost/hook",
		"https://service.local/hook",
		"https://metadata.google.internal/computeMetadata/v1/",
		"https://127.0.0.1/hook",
		"https://10.0.0.1/hook",
		"https://172.16.5.1/hook",
		"https://192.168.1.10/hook",
		"https://169.254.169.254/latest/meta-data/",
		"https://100.64.0.1/hook",
		"https://0.0.0.0/hook",
		"https://[::1]/hook",
		"https://[::ffff:127.0.0.1]/hook",
		"https://[fe80::1]/hook",
		"https://[fc00::1]/hook",
	}
	for _, u := range blockedURLs {
		if _, err := ValidateWebhookURL(u); err == nil {
			t.Errorf("ValidateWebhookURL(%q) unexpectedly succeeded", u)
		}
	}

	deduped, err := ValidateWebhookURLs([]string{
		"https://ntfy.sh/pik-alerts",
		" https://ntfy.sh/pik-alerts ",
		"https://hooks.example.com/pik",
	})
	if err != nil || len(deduped) != 2 {
		t.Fatalf("ValidateWebhookURLs = (%v, %v), want 2 deduped entries", deduped, err)
	}

	for _, f := range []string{"", "auto", "json", "ntfy", "discord", "telegram", "NTFY"} {
		if _, err := ValidateWebhookFormat(f); err != nil {
			t.Errorf("ValidateWebhookFormat(%q) unexpected error: %v", f, err)
		}
	}
	if _, err := ValidateWebhookFormat("slack"); err == nil {
		t.Errorf("ValidateWebhookFormat(slack) expected error")
	}
}

func TestWatchStoreUpdatePreservesState(t *testing.T) {
	store := NewWatchStore(filepath.Join(t.TempDir(), "watches.json"))
	pTo := 18000
	if _, err := store.Add(WatchAddOptions{
		Name:          "golf",
		Query:         &domain.WatchQuery{Keyword: "golf 7", CategoryIDs: []int{18}, PriceTo: &pTo, MaxPages: 5},
		MinDiscount:   10,
		Webhooks:      []string{"https://ntfy.sh/golf"},
		WebhookFormat: WebhookFormatNtfy,
	}); err != nil {
		t.Fatalf("Add: %v", err)
	}

	// Simulate a run that populates Listings, LastRun, and UnseenEvents.
	ads := []domain.Ad{{ID: 101, Title: "Golf 7 TDI", Price: 15000, Available: true, Status: "active"}}
	gw := &watchMockGateway{
		searchFn: func(domain.SearchQuery) (domain.SearchResult, error) {
			return domain.SearchResult{
				Ads:  ads,
				Meta: domain.SearchMeta{Total: 1, LastPage: 1, CurrentPage: 1, PerPage: 40},
			}, nil
		},
	}
	if _, err := RunWatch(context.Background(), gw, store, "golf", WatchRunOptions{}); err != nil {
		t.Fatalf("RunWatch: %v", err)
	}
	before, err := store.Get("golf")
	if err != nil {
		t.Fatalf("Get before: %v", err)
	}
	if len(before.Listings) != 1 || len(before.UnseenEvents) != 1 || before.LastRun == "" {
		t.Fatalf("expected populated state before update, got %+v", before)
	}

	// Update filters, min_discount, max_pages, and webhooks in place.
	newPriceTo := 16000
	newMinDisc := 20.0
	newHooks := []string{"https://hooks.example.com/golf"}
	newFmt := WebhookFormatJSON
	updated, err := store.Update(WatchUpdateOptions{
		Name:          "golf",
		Query:         &domain.WatchQuery{Keyword: "golf 7", CategoryIDs: []int{18}, PriceTo: &newPriceTo, MaxPages: 12},
		MinDiscount:   &newMinDisc,
		Webhooks:      &newHooks,
		WebhookFormat: &newFmt,
	})
	if err != nil {
		t.Fatalf("Update: %v", err)
	}
	if updated.MinDiscount != 20 || updated.Query.MaxPages != 12 || *updated.Query.PriceTo != 16000 {
		t.Fatalf("updated fields mismatch: %+v", updated)
	}
	if len(updated.Webhooks) != 1 || updated.Webhooks[0] != "https://hooks.example.com/golf" || updated.WebhookFormat != WebhookFormatJSON {
		t.Fatalf("updated webhooks mismatch: %+v", updated)
	}
	if len(updated.Listings) != 1 || updated.Listings["101"].Price != 15000 {
		t.Fatalf("expected Listings preserved, got %+v", updated.Listings)
	}
	if len(updated.UnseenEvents) != 1 || updated.LastRun != before.LastRun {
		t.Fatalf("expected UnseenEvents and LastRun preserved, got unseen=%d lastRun=%q", len(updated.UnseenEvents), updated.LastRun)
	}
}
