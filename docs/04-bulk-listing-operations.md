# 04 — Bulk Listing Operations (`pik listings bulk` & `--all` Actions)

**Priority:** P2 — Power-Seller & Bulk Workflows  
**Status:** Proposed  
**Primary Surfaces:** CLI (`pik listings ...`), Core (`internal/core/service/bulk.go`), MCP (optional gated batch summary)

---

## 1. Problem Statement & Motivation

`pik listings` (`internal/adapter/in/cli/listings.go`) currently operates on **one listing ID per command** (`refresh <id>`, `update <id>`, `discount set <id>`, `create`). OLX.ba shops and high-volume sellers commonly manage 30–300 active listings and need to:
- bump all eligible active listings up to their free refresh quota,
- apply seasonal price adjustments or 7-day discounts across a category or SKU subset,
- import or synchronize a catalog from a CSV/JSON inventory sheet (ERP/POS export).

Without built-in bulk support, sellers resort to fragile shell loops that ignore rate limits, lack dry-run previews, don't guard against spending paid OLX credits, and don't produce structured failure reports for resumability.

---

## 2. Scope & Non-Goals

### In Scope
- **Bulk Refresh:** `pik listings refresh --all [--free-only] [--category <id>] [--dry-run]`
- **Bulk Lifecycle & Pricing:**
  - `pik listings hide --ids-file ids.txt` / `unhide` / `finish`
  - `pik listings discount set --ids-file ids.txt --percent 10 --days 7 [--dry-run]`
  - `pik listings update --batch changes.csv|changes.jsonl [--dry-run]`
- **Catalog Sync / Import:** `pik listings sync --file catalog.csv|catalog.json [--publish] [--dry-run]` matching existing listings by `sku_number` (`ListingDetail.SkuNumber` / `ListingWriteInput.SkuNumber`) to create missing drafts and update changed prices/quantities.
- **Safety Guarantees:**
  - `--dry-run` (default preview table before mutating when > 5 items, unless `--yes` is passed).
  - Strict `--free-only` default on bulk `refresh` so a batch never accidentally spends OLX credits.
  - Sequential or low-concurrency execution honoring the gateway's rate limiter (`--rps`, 429 retry) and writing a JSONL execution report (`--report out.jsonl`) so failed items can be retried cleanly.

### Non-Goals
- Bulk `delete` without explicit per-ID file + `--yes` (never support `delete --all` to prevent catastrophic inventory wipe).
- Bulk paid `sponsor buy` (sponsorship spends real money and should remain explicit per listing).

---

## 3. Architecture & Core Design

### 3.1 Bulk Service (`internal/core/service/bulk.go`)

```go
package service

type BulkItemResult struct {
	Index     int    `json:"index"`
	ListingID int    `json:"listing_id,omitempty"`
	SKU       string `json:"sku,omitempty"`
	Action    string `json:"action"`   // "create" | "update" | "refresh" | "skip" | "error"
	Status    string `json:"status"`   // "ok" | "skipped" | "failed" | "dry_run"
	OldPrice  *float64 `json:"old_price,omitempty"`
	NewPrice  *float64 `json:"new_price,omitempty"`
	Message   string `json:"message,omitempty"`
	Error     string `json:"error,omitempty"`
}

type BulkSummary struct {
	SchemaVersion int              `json:"schema_version"`
	DryRun        bool             `json:"dry_run"`
	Total         int              `json:"total"`
	Succeeded     int              `json:"succeeded"`
	Skipped       int              `json:"skipped"`
	Failed        int              `json:"failed"`
	Items         []BulkItemResult `json:"items"`
}
```

### 3.2 Bulk Refresh Algorithm

1. Fetch `RefreshLimits` via `GET /listing/refresh/limits` (`FreeLimit`, `FreeCount`, `PaidCount`).
2. Compute `remainingFree := max(0, limits.FreeLimit - limits.FreeCount)`.
3. Fetch all pages of active listings via `MyListings(ctx, ListingStateActive, ...)`.
4. Filter by optional `--category` / `--title-contains` / `--min-age` (e.g., skip listings bumped in the last 24h using `Ad.Date`).
5. Sort oldest-bumped first (`Ad.Date` ascending) so stale listings get refreshed first.
6. If `--free-only` (default `true` for `--all`), cap the batch at `remainingFree` and mark the rest `skipped (free quota exhausted)`.
7. Execute `RefreshListing(ctx, id)` one by one (or concurrency 1–2) to respect OLX pacing and stop immediately if the API returns a quota/credit error.

### 3.3 Catalog Sync Algorithm (`pik listings sync`)

1. Parse CSV or JSONL rows into `[]CatalogRow` (`sku`, `title`, `category_id`, `price`, `quantity`, `state`, `city_id`, `description`, `attrs`, `images`).
2. Load seller's active + inactive listings and index by normalized `SkuNumber`.
3. Diff each row against existing listing:
   - **No match:** plan `create` (in `DRAFT`, plus optional `image upload` and `publish` if `--publish` is set).
   - **Match with changed price/quantity/title/description:** plan `update` (`PUT /listings/:id` — with DRAFT auto-publish warning if the matched listing is inactive).
   - **Match with identical fields:** `skip`.
4. In `--dry-run`, print the diff table (`CREATE: 3, UPDATE: 12, SKIP: 45`).

---

## 4. Surface Specifications

### 4.1 CLI (`internal/adapter/in/cli/listings_bulk.go`)

```bash
# Refresh oldest active listings using ONLY free quota
pik listings refresh --all --dry-run
pik listings refresh --all --yes

# Apply a 10% discount for 7 days to a list of IDs
pik listings discount set --ids-file promo_ids.txt --percent 10 --days 7 --dry-run

# Sync prices & stock from an ERP CSV export by SKU
pik listings sync --file inventory.csv --dry-run
pik listings sync --file inventory.csv --yes --report sync-report.jsonl
```

Safety flags:
- `--dry-run` — compute plan and print diff without making write calls.
- `--yes` — skip interactive confirmation prompt (required in non-TTY / CI).
- `--stop-on-error` — abort remaining items on first API error (default `false`: continue and report per-item errors).
- `--report <path>` — write per-item JSONL log for audit and retry.

---

## 5. Edge Cases & Security

- **DRAFT auto-publish trap:** OLX.ba's `PUT /listings/:id` automatically publishes a `DRAFT` listing. `sync` and `update --batch` must detect inactive/draft targets and require `--allow-publish` or warn loudly in `--dry-run`.
- **Duplicate SKUs:** If two existing listings share the same SKU, refuse to auto-update either and mark the row `failed (ambiguous SKU)` so the wrong listing is never overwritten.
- **Rate limits & 429:** Bulk mutations must never exceed `--rps 2` / `--concurrency 2`; use `context.Context` cancellation on `SIGINT` so Ctrl-C finishes the in-flight request cleanly and writes the partial summary.
- **Audit logging:** When exposed to MCP or run with `--report`, record every mutation outcome consistently with `internal/adapter/in/mcp/audit.go`.

---

## 6. Implementation Plan

| Step | File | Change |
| :--- | :--- | :--- |
| 1 | `internal/core/service/bulk.go` | Implement `BulkRefresh`, `BulkDiscount`, `BulkUpdate`, and `SyncCatalog` engines. |
| 2 | `internal/adapter/in/cli/listings_bulk.go` | Add `--all` / `--ids-file` / `--batch` / `sync` CLI commands and dry-run table renderer. |
| 3 | `internal/adapter/in/cli/listings.go` | Wire `Sync` subcommand and bulk flags into `ListingsCmd`. |
| 4 | `internal/adapter/in/cli/completion.go` | Add completions for new subcommands and flags. |

---

## 7. Testing & Verification

- Unit tests with mock `OlxWriteGateway`:
  - `BulkRefresh` caps strictly at `FreeLimit - FreeCount` and orders oldest `Ad.Date` first.
  - `BulkDiscount` computes exact rounded KM prices from `--percent` and rejects invalid prices (`<= 0`).
  - `SyncCatalog` detects create/update/skip diffs by SKU, blocks ambiguous duplicate SKUs, and honors `--dry-run` (zero write calls).
  - Partial failure handling: item 2 fails with 422, item 3 still succeeds, summary reports `succeeded: 2, failed: 1`.
