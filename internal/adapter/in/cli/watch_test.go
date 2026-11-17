package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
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

	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Millisecond)
	defer cancel()
	var out bytes.Buffer
	cmd := &WatchRunCmd{
		Name:     "mon",
		Interval: 15 * time.Millisecond,
	}
	if err := cmd.Run(ctx, gw, &out); err != nil {
		t.Fatalf("watch run --interval: %v", err)
	}
	if !strings.Contains(out.String(), "NEW") || !strings.Contains(out.String(), "no changes") {
		t.Errorf("expected at least 2 interval passes (NEW then no changes), got:\n%s", out.String())
	}
}
