# 06 — Quota-Aware Auto-Refresh Scheduler

**Priority:** P2 — Power-Seller & Bulk Workflows  
**Status:** Proposed  
**Primary Surfaces:** CLI (`pik listings auto-refresh`), Core (`internal/core/service/autorefresh.go`)

---

## 1. Problem Statement & Motivation

On OLX.ba, bumping ("refreshing") an active listing moves it back to the top of search results. Sellers receive a rolling **free refresh quota** (`GET /listing/refresh/limits` → `RefreshLimits{FreeLimit, FreeCount, PaidCount, ListingCount}` in `internal/core/domain/seller.go`). Once the free quota is exhausted, additional refreshes consume paid OLX credits.

Currently, `pik listings refresh <id>` is manual and one-shot. Sellers who want to keep their listings visible without paying for extra bumps must remember to manually check `pik limits` and run `pik listings refresh` every day/week.

A **quota-aware auto-refresh scheduler** automates this safely: it periodically inspects `RefreshLimits`, selects the stalest eligible active listings, and bumps them **strictly within the free quota** (never spending paid credits).

---

## 2. Scope & Non-Goals

### In Scope
- `pik listings auto-refresh` command supporting:
  - `--once` (run one scheduling pass and exit — ideal for `cron` / `systemd` timers),
  - `--interval 6h` (continuous daemon loop with graceful `SIGINT`/`SIGTERM` shutdown),
  - `--min-age 48h` (never re-bump a listing that was bumped more recently than this),
  - `--max-per-run N` (optional cap per pass to spread bumps across the day),
  - `--reserve-free N` (keep `N` free refreshes untouched for manual use; default `0`),
  - `--category <id>` / `--include <ids>` / `--exclude <ids>` targeting filters,
  - `--window 08:00-21:00` (optional local time-of-day window so bumps happen during peak buyer hours, not at 3 AM),
  - `--dry-run`, `--json`, and optional `--webhook` notification on completed bumps (reusing `internal/core/service/watch_alerts.go`).
- Local state file (`~/.config/olx-ba/autorefresh-state.json`, `0600`) tracking last-refreshed timestamps and cooldown/backoff on per-listing errors so the scheduler never hammers a listing that OLX rejects.

### Non-Goals
- Automatically spending paid OLX credits (hard invariant: auto-refresh **only** operates when `FreeCount < FreeLimit - ReserveFree`).
- Bypassing OLX's server-side per-listing refresh cooldowns.

---

## 3. Architecture & Scheduling Algorithm

### 3.1 Core Service (`internal/core/service/autorefresh.go`)

```go
package service

type AutoRefreshConfig struct {
	Profile     string
	MinAge      time.Duration // default 24h
	MaxPerRun   int           // 0 = unlimited (up to free quota)
	ReserveFree int           // keep N free bumps unused
	CategoryIDs []int
	IncludeIDs  []int
	ExcludeIDs  []int
	WindowStart string        // optional "HH:MM" local time
	WindowEnd   string        // optional "HH:MM" local time
	DryRun      bool
}

type AutoRefreshRunResult struct {
	SchemaVersion int                  `json:"schema_version"`
	RanAt         string               `json:"ran_at"`
	DryRun        bool                 `json:"dry_run"`
	FreeLimit     int                  `json:"free_limit"`
	FreeUsedBefore int                 `json:"free_used_before"`
	Budget        int                  `json:"budget"`
	Refreshed     []AutoRefreshOutcome `json:"refreshed"`
	Skipped       int                  `json:"skipped"`
	Errors        []AutoRefreshOutcome `json:"errors,omitempty"`
}
```

### 3.2 Pass Execution Steps

1. **Time-window check:** If `--window` is configured and current local time is outside `[WindowStart, WindowEnd]`, return immediately with `budget: 0` (no API calls).
2. **Quota check:** Call `RefreshLimits(ctx)`. Compute:
   ```go
   budget := limits.FreeLimit - limits.FreeCount - cfg.ReserveFree
   if cfg.MaxPerRun > 0 && budget > cfg.MaxPerRun {
       budget = cfg.MaxPerRun
   }
   if budget <= 0 {
       return emptyResult // zero writes, zero paid risk
   }
   ```
3. **Candidate selection:** Fetch active listings via `MyListings(ctx, domain.ListingStateActive, ...)`. Filter out:
   - listings excluded by `--exclude` or not matching `--include` / `--category`,
   - listings whose `Ad.Date` (bumped timestamp) or local `autorefresh-state.json` `last_refreshed_at` is newer than `now - cfg.MinAge`,
   - listings in local error-backoff (`retry_after > now`).
4. **Priority ordering:** Sort eligible candidates by `Ad.Date` ascending (oldest bumped first), tie-breaking by `ID`.
5. **Paced execution:** For the top `budget` listings:
   - If `DryRun`, record planned bump.
   - Otherwise call `RefreshListing(ctx, id)`, update `autorefresh-state.json` atomically, and sleep a small jittered interval (respecting `--rps`).
   - **Hard stop on credit/quota error:** If OLX returns a 402/403/422 indicating quota exhaustion, abort the rest of the pass immediately.

---

## 4. Surface Specifications

### 4.1 CLI (`internal/adapter/in/cli/listings_autorefresh.go`)

```bash
# Preview what would be bumped right now
pik listings auto-refresh --once --dry-run

# Run once (e.g. from cron or systemd timer), keeping 2 free bumps in reserve
pik listings auto-refresh --once --reserve-free 2 --min-age 48h

# Continuous daemon bumping at most 3 listings every 4 hours during daytime
pik listings auto-refresh --interval 4h --max-per-run 3 --window 09:00-20:00 --webhook https://ntfy.sh/my-shop
```

---

## 5. Edge Cases & Safety Guarantees

- **Zero paid-credit guarantee:** Even if `RefreshLimits` fails to parse or returns `FreeLimit == 0`, fail closed (`budget = 0`) and log an error rather than attempting a refresh.
- **Multi-profile isolation:** Scope `autorefresh-state.json` by active profile (`--profile shop` → `autorefresh-state-shop.json`) so personal and shop accounts never mix state.
- **Auth token expiry in long-running daemon:** On `401 Unauthorized`, emit an error notification to `--webhook` (if configured) and back off instead of retrying rapidly in a tight loop.

---

## 6. Implementation Plan

| Step | File | Change |
| :--- | :--- | :--- |
| 1 | `internal/core/service/autorefresh.go` | Implement `AutoRefreshService`, quota math, candidate ranking, time-window check, and state persistence. |
| 2 | `internal/adapter/in/cli/listings_autorefresh.go` | Implement `ListingsAutoRefreshCmd` (`--once`, `--interval`, `--window`, `--dry-run`, `--webhook`). |
| 3 | `internal/adapter/in/cli/listings.go`, `completion.go` | Wire `auto-refresh` subcommand and completions. |

---

## 7. Testing & Verification

- Unit tests (`internal/core/service/autorefresh_test.go`):
  - Quota math with `ReserveFree`, `MaxPerRun`, and `FreeCount >= FreeLimit` (fail-closed).
  - Time-window boundary tests (including windows crossing midnight if needed, or standard daytime windows).
  - Oldest-bumped-first ordering and `MinAge` filtering.
  - Per-listing error backoff and immediate stop on quota-exhausted API error.
