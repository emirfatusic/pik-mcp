# Missing Features & Roadmap Gaps

This document tracks features not yet implemented in `pik-mcp` (as of `v0.3.0`), grouped by platform coverage, CLI/MCP parity, MCP protocol capabilities, and operational support.

---

## 1. OLX.ba / PIK.ba Platform Features

The outbound gateway ports (`internal/core/port/pik.go`, `internal/adapter/out/pik/`) currently cover search, taxonomy/discovery, public profiles, account quotas, and listing CRUD/media/discounts/sponsorships. Not yet integrated:

- **Messaging & Q&A:** Reading/sending direct messages (buyer–seller chat) and reading/answering public listing questions (`pitanja`).
- **Favorites & Follows:** Accessing or modifying OLX.ba's native saved/bookmarked listings, server-side saved searches, or followed sellers/shops.
- **Orders & OLX Delivery (*Brza dostava*):** Viewing, creating, or managing delivery orders, shipping labels, or buyer offers.
- **Reviews & Ratings (*Dojmovi*):** Reading seller/buyer review history or leaving feedback after a transaction.
- **Listing Analytics & Billing:** Viewing engagement metrics (views, saves, contact reveals) or credit transaction/invoice history.
- **Listing Cloning / Relisting:** One-step duplication of an existing listing or relisting an expired/finished listing.

---

## 2. CLI vs. MCP Feature Parity

Several capabilities implemented in the CLI (`internal/adapter/in/cli/`) are not yet exposed through the MCP tools (`internal/adapter/in/mcp/`):

### Search (`search_listings` vs. `pik search`)
- **Geospatial search:** `--near`, `--radius`, and `--sort-by distance`.
- **Vehicle shorthand filters:** `min_year`/`max_year`, `min_km`/`max_km`, `min_power`/`max_power`, `min_hp`/`max_hp`, `fuel`, and `transmission` (available on `find_deals` and `watch_add`, while `search_listings` requires raw `attributes` strings).
- **Multi-value targeting:** Multiple categories, brands, models, cantons, cities, and `--or` keyword merging (CLI accepts repeatable values; MCP `search_listings` accepts single IDs).
- **Aggregations & extra filters:** `facets`, `price_stats`, `count`/`fast_count`, `only_discounted`/`min_discount`, `delivery`, `min_photos`, `has_description`, `require`, `title_contains`, and `currency`/`budget_eur`.

### Seller Automation
- **Catalog sync:** `pik listings sync` (CSV/JSON/JSONL SKU-based diff & apply) has no MCP equivalent.
- **Quota-aware auto-refresh:** `pik listings auto-refresh` has no MCP equivalent.
- **Bulk lifecycle operations:** MCP exposes `refresh_listings_bulk` and `update_prices_bulk`; CLI additionally supports bulk `hide`, `unhide`, `finish`, `delete`, and `discount set`.

### Saved Watches
- **History pruning:** No `watch_prune` MCP tool (CLI has `pik watch prune --older-than`).
- **Alerts & editing:** No webhook/alert configuration or in-place watch update via MCP (currently requires recreating with `force=true`).

---

## 3. MCP Protocol Capabilities

The MCP server registers 48 tools and 2 `ui://` photo-gallery resources (`internal/adapter/in/mcp/ui.go`), leaving several MCP primitives unused:

- **MCP Prompts (`AddPrompt`):** Built-in prompt templates for common multi-step workflows (e.g., deal hunting in a category, auditing active listings for price adjustments, drafting & validating a new listing).
- **Data Resources & Resource Templates:** Browsable data URIs such as `pik://listing/{id}`, `pik://watches`, `pik://categories`, or `pik://me/overview`.
- **Progress Notifications:** Emitting `notifications/progress` during long-running operations (`find_deals`, `all_pages` searches, `watch_run --all`, bulk updates).
- **Resource Subscriptions:** Push notifications (`resources/updated`) when saved watches detect new or price-changed listings, instead of pull-only `watch_run`.

---

## 4. Platform & Operational Gaps

- **Windows support:**
  - `pik watch service` only supports Linux (`systemd`) and macOS (`launchd`), falling back to an unsupported manual stub on Windows (`internal/adapter/in/cli/watch_service.go`).
  - `pik completion` supports `bash`, `zsh`, and `fish`, but not PowerShell (`internal/adapter/in/cli/completion.go`).
- **Background watch runner for remote multi-user MCP:** Remote OAuth users get isolated watch storage under `~/.config/pik/users/<user-id>/`, but there is no server-side scheduler to evaluate their watches and deliver alerts automatically.
- **Social-login auth flow:** Google/Facebook-registered PIK accounts cannot sign in directly via OAuth and must manually supply a PIK bearer token.
