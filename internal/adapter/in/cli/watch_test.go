package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/mustafaGlobal/pik-mcp/internal/core/domain"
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
		Events []watchEvent `json:"events"`
	}
	if err := json.Unmarshal(third.Bytes(), &payload); err != nil {
		t.Fatalf("JSON: %v\n%s", err, third.String())
	}
	if len(payload.Events) != 1 || payload.Events[0].Type != "price_changed" || payload.Events[0].OldPrice != 1000 || payload.Events[0].Price != 900 {
		t.Errorf("events = %+v", payload.Events)
	}
}
