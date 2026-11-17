# Next-Level Improvement Roadmap for `pik-mcp`

**Status:** post-Phase 4 + TUI Seller Inventory roadmap  
**Date:** 2026-11-18  
**Baseline:** Phases 1–4 from `docs/improvements-from-pik-mcp.md` and TUI Seller Inventory (`internal/adapter/in/tui/inventory.go`) are complete.

---

## 1. Where `pik-mcp` Stands Today

`pik-mcp` now covers:
- **Public Search & Analytics:** `search`, `show`, `deals`, `similar`, `attributes`, `categories`, `locations`, `cities`, `brands`, `models`, `seller`, `watch`.
- **Auth & Seller Write Suite:** `login`, `logout`, `auth`, `me`, `my-listings`, `limits`, `listings` (CRUD, lifecycle, image upload/delete/main, discounts, sponsorships).
- **MCP Server:** 21 read/discovery/account tools (16 public: `search_listings`, `get_listing`, `list_attributes`, `list_categories`, `suggest_category`, `find_category`, `get_category`, `list_locations`, `list_countries`, `list_cities`, `get_city`, `list_brands`, `list_models`, `list_user_listings`, `find_deals`, `find_similar`; 5 authenticated account reads: `get_me`, `list_my_listings`, `get_listing_limits`, `get_refresh_limits`, `get_sponsor_price`) plus gated seller write tools (`--enable-writes` / `OLX_MCP_ENABLE_WRITES=1`), `elicitation/create`, streamable HTTP, OAuth 2.0 PKCE, and quick tunnels.
- **Bubble Tea TUI:** 3 tabs (**Search**, **Account** with session + seller inventory across all 5 states + quick lifecycle actions, and **MCP** server manager).

The next leap shifts `pik-mcp` from **interactive tool + API wrapper** to **autonomous market intelligence, guided seller ergonomics, and hardened multi-client operations**.

---

## 2. Track A — Buyer & Watch Automation ("Set & Forget" Market Intelligence)

Currently `pik watch` (`internal/adapter/in/cli/watch.go`) is manual and CLI-only, and `find_deals` / `find_similar` are one-shot queries.

### A.1 Move Watch Core into `internal/core/service` + Expose via MCP
- **Problem:** Watch storage and diffing (`watchEntry`, `watchSnapshot`, `loadWatches`, `saveWatches`) live inside `internal/adapter/in/cli/watch.go`, unavailable to MCP or TUI.
- **Improvement:**
  - Extract watch store + diff engine into `internal/core/service/watch.go` (and domain types into `internal/core/domain/watch.go`).
  - Add MCP tools: `watch_list`, `watch_add`, `watch_run`, `watch_remove` (with `ReadOnlyHint` / `DestructiveHint` / `OpenWorldHint` annotations).
  - Support optional deal benchmarking inside watches (e.g., flag new listings that also beat the category/model median by `>= min_discount`).

### A.2 Watch Daemon, Multi-Watch Runs & Alert Sinks
- **CLI additions (`pik watch run`):**
  - `pik watch run --all` to evaluate all saved watches in one paced pass (sharing HTTP cache and rate limiter across watches).
  - `pik watch run --interval 15m` continuous polling loop with graceful `SIGINT`/`SIGTERM` shutdown and state persistence after each run.
  - Pluggable alert sinks via `--webhook URL` (generic JSON POST / ntfy / Discord / Telegram-compatible templates) or `--exec CMD` / desktop notification (`notify-send`) on `new` and `price_drop` events.

### A.3 TUI Watch Integration
- In `internal/adapter/in/tui/search.go`, allow saving the current search form directly as a named watch (`Save Watch` shortcut).
- Add a lightweight Watch section or overlay showing unseen matches and price drops since the last check.

---

## 3. Track B — Guided Seller Workflows & Pricing Intelligence

Currently creating/updating listings and setting discounts works via CLI flags (`internal/adapter/in/cli/listings.go`) and MCP (`internal/adapter/in/mcp/seller.go`), while the TUI Account tab handles browsing and lifecycle actions (`refresh`, `hide`/`unhide`, `publish`, `finish`, `delete`).

### B.1 Smart Pricing Assistant (`pik listings price-suggest` & MCP `suggest_listing_price`)
- **Capability:** Given a draft/active listing ID (or title + category + attributes), run the existing `Similar` + `Deals` benchmarking pipeline (`internal/core/service/market.go`) to compute:
  - Sample size, p25 / median / p75 KM (and KM/m² for real estate),
  - Recommended competitive asking price and fast-sale price,
  - Comparison against the seller's current or target price.
- **Surfaces:** CLI (`pik listings price-suggest <id>`), MCP tool (`suggest_listing_price`), and inline hint in the TUI detail view.

### B.2 Category-Guided Interactive Listing Wizard (`pik listings create --interactive`)
- **Problem:** Posting a listing via CLI flags requires knowing category IDs, whether `brand_required` / `model_required` / `show_price` apply (`GET /category/:id`), and which `attr` IDs/enums exist (`GET /attributes`).
- **Improvement:** Add an interactive wizard (`--interactive`) that chains:
  1. `SuggestCategories` / `FindCategories` → pick category,
  2. `Category(id)` → enforce `brand_required`, `model_required`, `show_price`, `show_condition`,
  3. `CategoryAttributes(id)` → prompt required/common attributes with validated options,
  4. Create as `DRAFT` (`POST /listings`), optionally attach images (`POST /listings/:id/image-upload`), preview, and optionally publish (`POST /listings/:id/publish`).

### B.3 TUI Price Edit, Discount & Image Actions
- Extend `internal/adapter/in/tui/inventory.go` with non-destructive edit modals on a selected listing:
  - Quick price update (`UpdateListing`, with explicit `DRAFT` auto-publish warning when status is `inactive`/draft),
  - Set/end discount (`SetDiscount` for `3`/`7`/`30` days, `FinishDiscount`),
  - View/promote main image (`SetMainListingImage`).

### B.4 TUI MCP Tab `enable-writes` Toggle
- Expose `EnableWrites bool` in `internal/adapter/in/tui/mcpconfig.go` (`tui.json`) and render a checkbox in `internal/adapter/in/tui/mcp.go` so users starting `--http` / `--oauth` / `--tunnel` from the TUI can explicitly toggle `--enable-writes` without running `pik mcp` manually.

---

## 4. Track C — Production Reliability, Multi-Account & Security Hardening

### C.1 Multi-Account Profiles (`--profile`)
- **Problem:** `auth.json` currently stores a single `{token, username, saved_at}` record, so switching between a personal account and a business/shop account overwrites the active token.
- **Improvement:**
  - Support named profiles (`pik login --profile shop`, `OLX_PROFILE=shop`, `--profile`) stored under `auth.json` (or `profiles/<name>.json` with `0600` permissions) while keeping the default single-profile path backward-compatible.
  - Display active profile in `pik auth status` and the TUI `Account` header badge.

### C.2 OAuth Scope Separation & Mutation Audit Log for Remote MCP
- **Problem:** `--enable-writes` (`internal/adapter/in/mcp/command.go`) is a server-wide boolean. When serving remote clients over `--http --oauth --tunnel` (`internal/adapter/in/mcp/oauth.go`), all authorized clients share the same write capability.
- **Improvement:**
  - Add OAuth consent scopes (`read` vs `read write`) on the consent page and enforce scope checks on write tools (`seller.go`).
  - Append a structured local audit log (`~/.config/olx-ba/audit.jsonl`, `0600`) for every write/destructive/paid MCP call (`timestamp`, `tool`, `listing_id`, `client_id`, `outcome`, `dry_run_total`).

### C.3 Expanded Contract & Compiled-Binary E2E Tests
- **Live Contract Tests (`.github/workflows/ci.yml`):** Currently `OLX_LIVE_TESTS=1` only runs `-run TestLiveSearch`. Add opt-in read-only contract tests for `/categories/suggest`, `/categories/find`, `/category/:id`, `/cities`, `/attributes`, and `/listings/:id` schema stability.
- **Compiled Binary Smoke Suite:** Build `./cmd/pik` in tests and verify `pik mcp` (stdio JSON-RPC `initialize` + `tools/list` + `search_listings` against `OLX_BASE_URL=httptest.Server`) with zero non-JSON-RPC bytes on `stdout`, plus `--enable-writes` gating verification.

---

## 5. Track D — Documentation & Shell Ergonomics

### D.1 Sync `README.md` with Current Feature Set
- `README.md` currently lists only the original 10 MCP tools and 2 TUI tabs (`Search`, `MCP`). Update it to document:
  - Discovery & seller read commands (`categories --suggest/--find`, `cities --id`, `seller`),
  - Auth & seller CLI suite (`login`, `logout`, `auth`, `me`, `my-listings`, `limits`, `listings ...`),
  - Full MCP tool inventory, `--enable-writes` / `OLX_MCP_ENABLE_WRITES`, and elicitation flow,
  - The TUI **Account** tab and Seller Inventory keybindings (`1`–`5`, `b`, `v`, `a`, `x`, `d`).

### D.2 Shell Completions (`pik completion`)
- Add `pik completion bash|zsh|fish` (and dynamic flag/subcommand completion) so interactive CLI users get tab-completion for subcommands, `--state`, `--sort-by`, `--format`, and watch names.

---

## 6. Suggested Implementation Order

| Phase | Priority | Scope | Primary Target Areas |
| --- | --- | --- | --- |
| **Phase 5: Docs, TUI Toggle & Test Hardening** | **P0** | Sync `README.md`, add TUI MCP `EnableWrites` toggle, expand `OLX_LIVE_TESTS=1` & compiled-binary `pik mcp` smoke tests | `README.md`, `internal/adapter/in/tui/mcp*.go`, `.github/workflows/ci.yml`, `internal/adapter/in/mcp/` |
| **Phase 6: Watch Core & MCP Parity** | **P1** | Extract watch engine to `core/service`, add MCP `watch_*` tools, `--all` / `--interval` / `--webhook` runner, TUI save-watch | `internal/core/domain/`, `internal/core/service/`, `internal/adapter/in/{cli,mcp,tui}/` |
| **Phase 7: Seller Pricing & Guided Creation** | **P1** | `price-suggest` / `suggest_listing_price`, `pik listings create --interactive`, TUI price/discount/image actions | `internal/core/service/`, `internal/adapter/in/{cli,mcp,tui}/` |
| **Phase 8: Multi-Account & Remote MCP Security** | **P2** | `--profile` auth store, OAuth `read`/`write` scopes, `audit.jsonl`, `pik completion` | `internal/adapter/out/olx/auth.go`, `internal/adapter/in/mcp/oauth.go`, `internal/adapter/in/cli/` |
