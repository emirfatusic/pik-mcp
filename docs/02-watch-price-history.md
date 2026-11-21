# 02 — Persistent Price History in `pik watch`

**Priority:** P1 — Buyer Analytics & Comparison  
**Status:** Proposed  
**Primary Surfaces:** Core (`internal/core/domain`, `internal/core/service`), CLI (`pik watch history`), MCP (`watch_history`), TUI (`watch.go`)

---

## 1. Problem Statement & Motivation

`WatchStore` (`internal/core/service/watch.go`) currently persists `watches.json` containing only the **latest snapshot** (`map[string]WatchSnapshot`) and up to 200 recent `UnseenEvents` per watch. When a listing drops from `600 KM → 550 KM → 490 KM` over three weeks, only the most recent transition (`550 → 490`) is visible; the original `600 KM` asking price and the watch's historical market median are lost.

Persisting an append-only price history unlocks:
- detecting "fake discounts" (price raised then lowered),
- seeing how long a listing has been sitting on OLX and how aggressively the seller drops the price,
- tracking market median trends for a saved search over weeks/months.

---

## 2. Scope & Non-Goals

### In Scope
- Append-only JSONL history log stored alongside `watches.json` (zero new external DB dependencies — keeps `CGO_ENABLED=0` static builds clean).
- Automatic recording on every `WatchService.Run` (both listing-level price points on first-seen / price-change / removal and watch-level aggregate stats: count, min, median, mean, max).
- CLI subcommand `pik watch history <watch-name-or-listing-id>` with ASCII sparkline/timeline in human mode and `--json` / `--csv` export.
- MCP read-only tool `watch_history`.
- Retention/compaction flag (`pik watch prune --older-than 180d`) to bound disk growth.

### Non-Goals
- Scraping historical prices prior to when the user started watching (OLX API does not expose historical prices).
- Heavy embedded SQL databases (SQLite would introduce CGO or large pure-Go driver overhead for a simple append-only log).

---

## 3. Architecture & Storage Design

### 3.1 Storage Layout

Keep `watches.json` fast and small; store history in a sibling directory under the same config root (`DefaultWatchPath()` parent, respecting `OLX_CONFIG_DIR`):

```text
~/.config/olx-ba/
  watches.json                    # Existing current state (unchanged schema, 100% backward-compatible)
  watch-history/
    listings.jsonl                # Append-only listing price/status observations (0600)
    markets.jsonl                 # Append-only per-watch run market summary stats (0600)
```

Why two small JSONL files instead of embedding inside `watches.json`:
1. `watches.json` is rewritten atomically on every run; keeping history out of it prevents `O(N)` re-serialization of months of data on every poll.
2. Appending a single JSONL line is `O(1)`, crash-safe on partial writes (corrupt trailing line ignored cleanly), and trivially queryable by `jq` or external scripts.
3. Listing observations are keyed by `listing_id` globally, so even if a listing appears in two watches, its full price trajectory is unified.

### 3.2 Domain Types (`internal/core/domain/watch_history.go`)

```go
package domain

type ListingHistoryPoint struct {
	Timestamp  string  `json:"ts"`                    // RFC3339 UTC
	Watch      string  `json:"watch"`                 // watch name that observed it
	ListingID  int     `json:"listing_id"`
	Event      string  `json:"event"`                 // "first_seen" | "price_changed" | "removed" | "reappeared"
	Price      float64 `json:"price"`
	PrevPrice  float64 `json:"prev_price,omitempty"`
	Title      string  `json:"title,omitempty"`
	CategoryID int     `json:"category_id,omitempty"`
}

type MarketHistoryPoint struct {
	Timestamp string  `json:"ts"`
	Watch     string  `json:"watch"`
	Count     int     `json:"count"`
	Min       float64 `json:"min"`
	P25       float64 `json:"p25"`
	Median    float64 `json:"median"`
	Mean      float64 `json:"mean"`
	P75       float64 `json:"p75"`
	Max       float64 `json:"max"`
}

type ListingPriceHistory struct {
	ListingID      int                   `json:"listing_id"`
	Title          string                `json:"title"`
	URL            string                `json:"url"`
	FirstSeen      string                `json:"first_seen"`
	LastSeen       string                `json:"last_seen"`
	InitialPrice   float64               `json:"initial_price"`
	CurrentPrice   float64               `json:"current_price"`
	LowestPrice    float64               `json:"lowest_price"`
	HighestPrice   float64               `json:"highest_price"`
	TotalDeltaKM   float64               `json:"total_delta_km"`
	TotalDeltaPct  float64               `json:"total_delta_pct"`
	Points         []ListingHistoryPoint `json:"points"`
}
```

### 3.3 Recording Hook (`internal/core/service/watch.go`)

Inside `WatchService.Run` (after `ComputeWatchDiff`):
1. For every `WatchEvent` (`new`, `price_changed`, `removed`), append a `ListingHistoryPoint` to `listings.jsonl`.
   - Note: unchanged listings are **not** re-logged on every poll, keeping disk usage tiny (only state transitions are written).
2. If the watch has `>= 1` priced listing, compute `min / p25 / median / mean / p75 / max` and append one `MarketHistoryPoint` to `markets.jsonl` (throttled to at most once per watch per hour unless the median changed, so `--interval 5m` daemons don't bloat the file).

---

## 4. Surface Specifications

### 4.1 CLI (`internal/adapter/in/cli/watch.go`)

New subcommands under `pik watch`:

```bash
# Price trajectory of a specific listing ID or URL
pik watch history 79571154
pik watch history https://olx.ba/artikal/79571154 --json

# Market median & volume trend for a saved watch
pik watch history tuzla-cars --since 30d
pik watch history tuzla-cars --out trend.csv

# Prune old history records
pik watch prune --older-than 180d
```

Human output for a listing:
```text
Listing #79571154 — Lenovo ThinkPad L14 Gen 3
First seen: 2026-11-01 (600 KM)  Current: 500 KM (-100 KM / -16.7%)  Range: 500–600 KM

DATE        EVENT          PRICE     DELTA
2026-11-01  first_seen     600 KM    —
2026-11-10  price_changed  550 KM    -50 KM (-8.3%)
2026-11-19  price_changed  500 KM    -50 KM (-9.1%)
```

Human output for a watch:
- Summary header (`Runs`, `Latest Median`, `30d Delta`, `Sparkline: ▁▂▃▄▃▂▁`) + tabular date/count/min/median/max rows.

### 4.2 MCP (`internal/adapter/in/mcp/watch.go`)

Add read-only tool `watch_history`:
- Inputs: `watch` (optional watch name), `listing_id` (optional int), `since` (optional duration e.g. `"30d"`).
- Returns either `ListingPriceHistory` (when `listing_id` is given) or `MarketHistoryReport` (when `watch` is given).

### 4.3 TUI (`internal/adapter/in/tui/detail.go` & `watch.go`)

- In `detailModel`, if local `listings.jsonl` has `>= 2` price points for the opened listing ID, show a compact one-line badge under the price: `History: 600 → 550 → 500 KM (-16.7% over 18d)`.

---

## 5. Edge Cases & Concurrency

- **Concurrent writers (e.g., daemon + manual `watch run`):** Use a mutex in-process and `O_APPEND` for atomic small-line appends (< 4 KB POSIX guarantee); for `prune`, rewrite to temp file + atomic `os.Rename` under a lockfile (`watch-history/.lock`).
- **Missing/corrupted history lines:** Skip malformed lines with a stderr warning in verbose mode rather than failing `watch run`.
- **Disk permissions:** Create `watch-history/` with `0700` and JSONL files with `0600` (matching `watches.json` and `audit.jsonl`).

---

## 6. Implementation Plan

| Step | File | Change |
| :--- | :--- | :--- |
| 1 | `internal/core/domain/watch_history.go` | Define history point and summary structs. |
| 2 | `internal/core/service/watch_history.go` | Implement `WatchHistoryStore` (`AppendListing`, `AppendMarket`, `QueryListing`, `QueryMarket`, `Prune`). |
| 3 | `internal/core/service/watch.go` | Wire history recording into `WatchService.Run`. |
| 4 | `internal/adapter/in/cli/watch.go`, `completion.go` | Add `watch history` and `watch prune` subcommands + completions. |
| 5 | `internal/adapter/in/mcp/watch.go` | Register `watch_history` tool. |
| 6 | `internal/adapter/in/tui/detail.go` | Show compact inline price-history badge when local history exists. |

---

## 7. Testing & Verification

- Unit tests for `WatchHistoryStore`: append, multi-drop delta calculation, `reappeared` event after `removed`, hourly market-point throttling, `Prune` retention cutoff, and malformed-line resilience.
- Integration test running `WatchService.Run` across 3 synthetic snapshots with changing prices and verifying `QueryListing` + `QueryMarket` outputs.
