package domain

import (
	"strings"
	"testing"
	"time"
)

func TestComputeWatchDiffAndAlertFlags(t *testing.T) {
	now := time.Date(2026, 11, 18, 12, 0, 0, 0, time.UTC)
	prev := map[string]WatchSnapshot{
		"1": {ID: 1, Title: "Golf 5", Price: 10000, URL: "https://olx.ba/artikal/1", Available: true},
		"2": {ID: 2, Title: "Passat", Price: 12000, URL: "https://olx.ba/artikal/2", Available: true},
		"3": {ID: 3, Title: "Removed", Price: 5000, URL: "https://olx.ba/artikal/3", Available: true},
	}
	ads := []Ad{
		{ID: 1, Title: "Golf 5", Price: 8500, Available: true},   // price drop
		{ID: 2, Title: "Passat", Price: 13000, Available: true},  // price increase
		{ID: 4, Title: "Audi A4", Price: 15000, Available: true}, // new
	}

	next, events := ComputeWatchDiff("cars", prev, ads, now)
	if len(next) != 3 {
		t.Fatalf("next len = %d, want 3", len(next))
	}
	if len(events) != 4 {
		t.Fatalf("events len = %d, want 4: %+v", len(events), events)
	}

	byID := map[int]WatchEvent{}
	for _, ev := range events {
		byID[ev.ID] = ev
	}
	if byID[4].Type != WatchEventNew || !byID[4].IsAlertable() || byID[4].IsPriceDrop() {
		t.Errorf("new event = %+v", byID[4])
	}
	if byID[1].Type != WatchEventPriceChanged || !byID[1].IsPriceDrop() || !byID[1].IsAlertable() {
		t.Errorf("price drop event = %+v", byID[1])
	}
	if byID[2].Type != WatchEventPriceChanged || byID[2].IsPriceDrop() || byID[2].IsAlertable() {
		t.Errorf("price increase event should not be alertable price drop: %+v", byID[2])
	}
	if byID[3].Type != WatchEventRemoved || byID[3].IsAlertable() {
		t.Errorf("removed event = %+v", byID[3])
	}
}

func TestWatchQueryHasAnyAndDisplayString(t *testing.T) {
	if (WatchQuery{}).HasAny() {
		t.Fatal("empty WatchQuery must not report HasAny")
	}
	pTo := 9780
	q := WatchQuery{
		Keyword:     "golf 7",
		CategoryIDs: []int{18},
		CantonIDs:   []int{3},
		PriceTo:     &pTo,
		Fuel:        "benzin",
		HasPrice:    true,
	}
	if !q.HasAny() {
		t.Fatal("populated WatchQuery must report HasAny")
	}
	s := q.DisplayString()
	for _, want := range []string{`"golf 7"`, "-c 18", "--canton 3", "--price-to 9780", "--fuel benzin", "--has-price"} {
		if !strings.Contains(s, want) {
			t.Errorf("DisplayString() = %q, missing %q", s, want)
		}
	}
}
