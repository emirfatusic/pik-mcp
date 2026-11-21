# 01 — Side-by-Side Listing Comparison (`pik compare` & MCP `compare_listings`)

**Priority:** P1 — Buyer Analytics & Comparison  
**Status:** Proposed  
**Primary Surfaces:** CLI (`pik compare`), MCP (`compare_listings`), Core (`internal/core/domain`, `internal/core/service`)

---

## 1. Problem Statement & Motivation

Currently, `pik show <id1> <id2> ... --compact` (`internal/adapter/in/cli/show.go`) prints one listing per row with a fixed set of summary columns. When a buyer narrows down 2–5 candidate listings (e.g., three ThinkPads or four apartments in Tuzla), comparing them requires either:
- scrolling through multi-screen vertical `pik show` dumps, or
- exporting `--json` and writing an ad-hoc script to align attributes across listings.

A dedicated **side-by-side comparison matrix** — with listings as columns and normalized attributes as rows, plus explicit diff highlighting and best-value callouts — turns `pik-mcp` into a true decision-support tool for both humans (CLI) and AI agents (MCP).

---

## 2. Scope & Non-Goals

### In Scope
- `pik compare <id-or-url>...` accepting 2 to 10 listing IDs or OLX.ba URLs (or `--ids-file -` / stdin).
- Transposed comparison matrix (rows = core fields + union of category attributes; columns = listings).
- `--only-diff` flag to hide rows where all compared listings have identical values.
- `--near <city|lat,lon>` to include computed distance in km for every compared listing.
- `--currency KM|EUR` and derived unit metrics (`price_per_m2` when real-estate listings are compared).
- Best-value indicators in human output (lowest price / lowest KM/m², newest year, lowest mileage, most RAM/storage when numeric).
- Stable schema-v1 JSON output (`--json`, `--out`) and MCP read-only tool `compare_listings`.

### Non-Goals
- Arbitrary cross-category fuzzy attribute matching (attributes are aligned by normalized `code`, falling back to `name`; missing attributes render as `—` / `null`).
- Interactive TUI multi-select comparison in v1 (can be layered onto `internal/adapter/in/tui/results.go` later using the same core service).

---

## 3. Architecture & Domain Design

### 3.1 Core Domain (`internal/core/domain/compare.go`)

```go
package domain

type CompareRow struct {
	Key        string `json:"key"`                  // e.g. "price", "city", "attr:ram"
	Label      string `json:"label"`                // human-readable label
	Kind       string `json:"kind"`                 // "core" | "derived" | "attribute" | "seller"
	AllEqual   bool   `json:"all_equal"`            // true when all non-empty values match
	BestIndex  *int   `json:"best_index,omitempty"` // index into Listings for numeric/ordinal winners
	Values     []any  `json:"values"`               // aligned 1:1 with CompareDocument.Listings
}

type CompareListingSummary struct {
	ID         int      `json:"id"`
	Title      string   `json:"title"`
	URL        string   `json:"url"`
	Price      float64  `json:"price"`
	Currency   string   `json:"currency"`
	CategoryID int      `json:"category_id"`
	City       string   `json:"city,omitempty"`
	SellerType string   `json:"seller_type,omitempty"`
	Available  bool     `json:"available"`
	Status     string   `json:"status"`
}

type CompareDocument struct {
	SchemaVersion int                     `json:"schema_version"`
	GeneratedAt   string                  `json:"generated_at"`
	Listings      []CompareListingSummary `json:"listings"`
	Rows          []CompareRow            `json:"rows"`
	Warnings      []string                `json:"warnings,omitempty"` // e.g. cross-category comparison, unavailable ad
}
```

### 3.2 Core Service (`internal/core/service/compare.go`)

1. **Parallel hydration:** Fetch each `ListingDetail` concurrently via `gateway.Listing(ctx, id)` (respecting existing client concurrency cap and HTTP cache).
2. **Attribute descriptor normalization:** Group listings by `CategoryID`, fetch `gateway.CategoryAttributes(ctx, catID)` once per unique category, and call `detail.ApplyAttributeSet(set)` so checkbox booleans and numeric fields normalize identically across listings.
3. **Row assembly order:**
   - **Core rows:** `Price` (with active discount % if present), `Price/m²` (if any listing is real estate), `Condition` (`state`), `Status / Availability`, `City / Canton`, `Distance (km)` (if `--near` set), `Delivery`, `Views`, `Published / Updated`, `Photos`.
   - **Seller rows:** `Seller` (`username` + `type`), `Phone Verified`, `Avg Response Time`, `Medals` (reusing existing `ListingDetail.User` fields from `internal/core/domain/detail.go`).
   - **Attribute rows:** Union of all attribute codes present across the compared listings, sorted by descriptor order (if single category) or alphabetically.
   - **Diff computation:** Normalize values (case-insensitive trimmed strings, numeric equality) to set `AllEqual`. When `OnlyDiff` is true, filter out rows where `AllEqual == true`.
   - **Best-index heuristics:** Lower-is-better for `price`, `price_per_m2`, `km`, `distance_km`; higher-is-better for `year`, `ssd-kapacitet-gb`, `ram` (parsed GB), `baterija-trajanje`.

---

## 4. Surface Specifications

### 4.1 CLI (`internal/adapter/in/cli/compare.go`)

```bash
pik compare 79571154 77626022 80678132
pik compare https://olx.ba/artikal/79571154 https://olx.ba/artikal/77626022 --only-diff
pik compare 79571154 77626022 --near Sarajevo --currency EUR
pik compare 79571154 77626022 --json --out comparison.json
```

Flags:
- `IDs []string` (positional, 2..10 IDs or URLs; reuses `domain.ParseListingID`)
- `--ids-file` (optional file or `-` for stdin)
- `--only-diff` (`bool`) — show only differing rows
- `--near` (`string`) — city name or `lat,lon`
- `--currency` (`KM|EUR`, default `KM`)
- `--include-empty` (`bool`) — show attributes where all compared listings are unspecified
- Embedded `OutputFlags` (`--json`, `--out`, `--format`, `--no-color`, `--wide`) and `HTTPFlags`

Human table rendering:
- Column 0 = `Attribute`, Columns 1..N = `#1 <Short Title> (<ID>)`, wrapped cleanly to terminal width using `lipgloss` or `text/tabwriter`.
- Winning numeric values highlighted in green when color is enabled (e.g. `500 KM *`).
- Footer lists full URLs for each column.

Register `Compare CompareCmd` in `internal/adapter/in/cli/cli.go` (and add `"compare": true` to the `commands` map so `defaultToSearch` does not treat `compare` as a search keyword) and add completion support in `internal/adapter/in/cli/completion.go`.

### 4.2 MCP (`internal/adapter/in/mcp/compare.go`)

Tool name: `compare_listings` (enabled by default, `ReadOnlyHint: true`, `IdempotentHint: true`, `OpenWorldHint: true`).

Input schema:
```go
type compareArgs struct {
	IDs       []string `json:"ids" jsonschema:"2 to 10 listing IDs or OLX.ba URLs to compare"`
	OnlyDiff  bool     `json:"only_diff,omitempty" jsonschema:"omit rows where all listings have identical values"`
	Near      string   `json:"near,omitempty" jsonschema:"optional city name or lat,lon for distance comparison"`
	Currency  string   `json:"currency,omitempty" jsonschema:"display currency: KM (default) or EUR"`
}
```
Returns `domain.CompareDocument` directly.

---

## 5. Edge Cases & Constraints

- **< 2 listings provided:** Exit non-zero with a clear validation error (`compare requires at least 2 distinct listing IDs`).
- **Duplicate IDs in arguments:** Deduplicate while preserving order and emit a warning on stderr / `Warnings`.
- **> 10 listings:** Reject with a helpful message suggesting `pik show --compact` or `--json` for bulk inspection (wide tables beyond 10 columns degrade readability).
- **One listing 404/deleted:** Do not fail the entire comparison if >= 2 listings succeed; record a warning and omit the missing ID (or fail if fewer than 2 remain).
- **Cross-category comparison:** Allowed, but emit a warning (`comparing listings from different categories: 39, 18`) since attribute sets will mostly be sparse.

---

## 6. Implementation Plan

| Step | File | Change |
| :--- | :--- | :--- |
| 1 | `internal/core/domain/compare.go` | Add `CompareDocument`, `CompareListingSummary`, `CompareRow` types. |
| 2 | `internal/core/service/compare.go` | Implement `CompareListings(ctx, gateway, opts)` with concurrent fetch, attribute normalization, diffing, and winner heuristics. |
| 3 | `internal/adapter/in/cli/compare.go` | Implement `CompareCmd` and human/JSON/CSV renderers. |
| 4 | `internal/adapter/in/cli/cli.go`, `completion.go` | Wire `compare` subcommand, `commands` map entry, and shell completions. |
| 5 | `internal/adapter/in/mcp/compare.go`, `server.go` | Register `compare_listings` read-only MCP tool. |

---

## 7. Testing & Verification

- **Unit tests (`internal/core/service/compare_test.go`):**
  - Identical vs differing attributes (`OnlyDiff` behavior).
  - Winner selection for price, mileage, year, real-estate `price_per_m2`.
  - Cross-category warning and partial 404 handling.
  - Attribute type normalization via `ApplyAttributeSet` (booleans `"1"`/`"0"` vs `"true"`).
- **CLI tests (`internal/adapter/in/cli/compare_test.go`):**
  - Golden table output with `--no-color`, `--only-diff`, and `--json` schema validation.
- **MCP tests (`internal/adapter/in/mcp/compare_test.go`):**
  - `compare_listings` tool invocation via mock gateway and schema verification.
