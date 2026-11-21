# `pik-mcp` — Documentation, API Coverage & Roadmap

**Date:** 2026-11-21  
**Status:** 100% coverage of the documented OLX.ba API (`https://api-documentation.olx.ba/`) across CLI, Bubble Tea TUI, and MCP server.

---

## 1. Architecture Overview

`pik-mcp` follows a hexagonal (ports & adapters) layout:

```text
cmd/pik/                     # Binary entrypoint
internal/
  core/
    domain/                  # Domain models (listings, categories, watches, auth, seller)
    port/                    # Inbound/outbound interfaces (OlxGateway, OlxWriteGateway, etc.)
    service/                 # Business logic (search, market analytics, watch diffing, pricing)
  adapter/
    in/
      cli/                   # Plain scripting CLI (Kong subcommands, JSON/JSONL/CSV/TSV, completions)
      tui/                   # Bubble Tea interactive TUI (Search, Account, MCP tabs)
      mcp/                   # MCP server (stdio + streamable HTTP, OAuth 2.0 PKCE, tunnels, audit log)
    out/
      olx/                   # HTTP client, rate limiter, 429 retry, disk cache, auth store
```

### Key Surfaces
- **CLI (`pik <command>`):** Unauthenticated search, discovery, analytics (`search`, `show`, `deals`, `similar`, `seller`, `categories`, `attributes`, `brands`, `models`, `locations`, `cities`, `watch`), plus authenticated seller management (`login`, `logout`, `auth`, `me`, `my-listings`, `limits`, `listings ...`), multi-account profiles (`--profile`), and shell completions (`bash`, `zsh`, `fish`).
- **TUI (`pik` / `pik tui`):** Three tabs — **Search** (live filter form, category attribute editor, hydrated detail view with inline market price hint, saved watches overlay), **Account** (auth, credit/quota overview, 5-state seller inventory with quick price/discount/image/lifecycle actions), and **MCP** (configure and run the HTTP/OAuth/tunnel MCP server with live logs).
- **MCP Server (`pik mcp`):** 26 read/discovery/watch/account tools enabled by default + 14 seller write tools gated behind `--enable-writes` / `OLX_MCP_ENABLE_WRITES=1`, OAuth `read` vs `read write` scopes, and `~/.config/olx-ba/audit.jsonl` logging.

---

## 2. Official OLX.ba API Coverage

Every endpoint documented at [api-documentation.olx.ba](https://api-documentation.olx.ba/) is implemented in `internal/adapter/out/olx/`:

| API Section | Documented Endpoints | Implementation |
| :--- | :--- | :--- |
| **Authentication** | `POST /auth/login`, Bearer token, legacy `OLX-CLIENT-ID` / `OLX-CLIENT-TOKEN` *(+ `GET /me`)* | `internal/adapter/out/olx/auth.go` |
| **Categories** | `GET /categories`, `GET /categories/:id`, `GET /category/:id`, `GET /categories/:id/attributes`, `GET /categories/:id/brands`, `GET /categories/:id/brands/:id_brand/models`, `GET /categories/suggest`, `GET /categories/find` | `internal/adapter/out/olx/client.go` |
| **Listings** | `GET /listings/:id`, `POST /listings`, `PUT /listings/:id`, `POST /listings/:id/publish`, `DELETE /listings/:id`, `GET /listing-limits`, `GET /listing/refresh/limits`, `PUT /listings/:id/refresh`, `POST /listings/:id/image-upload`, `POST /listings/:id/image-delete`, `POST /listings/:id/image-main`, `POST /listings/:id/finish`, `POST /listings/:id/hide`, `POST /listings/:id/unhide` | `internal/adapter/out/olx/seller.go`, `internal/adapter/out/olx/images.go`, `internal/adapter/out/olx/client.go` |
| **Locations** | `GET /cities`, `GET /cities/:id`, `GET /countries`, `GET /country-states`, `GET /cantons/:id/cities` | `internal/adapter/out/olx/client.go` |
| **Sponsored** | `POST /listings/{id}/sponsore`, `GET /listings/{id}/sponsore/price`, `POST /listings/{id}/discount`, `POST /listings/{id}/discount/finish` | `internal/adapter/out/olx/sponsor.go` |
| **Users** | `GET /users/:username/listings`, `GET /users/:id/listings/{finished,inactive,expired,hidden}` | `internal/adapter/out/olx/client.go`, `internal/adapter/out/olx/seller.go` |
| **Search** *(beyond docs)* | `GET /search` | `internal/adapter/out/olx/url.go`, `internal/adapter/out/olx/client.go` |

### Out of Scope Due to OLX.ba API Limitations
The following OLX.ba website features are **not exposed** in the public API documentation (`api-documentation.olx.ba`):
- Private messages / chat inbox
- Public Q&A comments on listings
- Account-synced saved/favorite listings (local `pik watch` is provided instead)
- OLX Delivery / orders management
- Detailed seller reviews and rating breakdowns

---

## 3. Roadmap — Client-Side Improvements

Because official API coverage is complete, future work focuses on **buyer analytics, power-seller automation, TUI ergonomics, and distribution**.

### Priority 1 — Buyer Analytics & Comparison
1. **[Side-by-Side Listing Comparison (`pik compare` & MCP `compare_listings`)](./01-listing-comparison.md)**
   - Transposed comparison matrix for 2–10 listings (price, KM/m², city/distance, seller trust signals, aligned category attributes, `--only-diff`, best-value highlights).
2. **[Persistent Price History in `pik watch`](./02-watch-price-history.md)**
   - Append-only JSONL history (`listings.jsonl` & `markets.jsonl`) alongside `watches.json`, `pik watch history` / `prune`, MCP `watch_history`, and inline TUI price-drop badge.
3. **[Derived Tech & Electronics Parsing](./03-derived-tech-parsing.md)**
   - Title/detail spec extraction (`CPU`, `RAM`, `SSD`, `Display`, `DDR4/DDR5`) for tech categories like Laptops (`39`), plus `--min-ram`, `--min-ssd`, `--cpu`, `--min-cpu-gen`, and `--ram-type`.

### Priority 2 — Power-Seller & Bulk Workflows
4. **[Bulk Listing Operations (`pik listings ...`)](./04-bulk-listing-operations.md)**
   - `pik listings refresh --all` (strictly free-quota capped), batch discounts/updates via `--ids-file`/`--batch`, and SKU-based CSV/JSON catalog `sync` with `--dry-run` and JSONL reports.
5. **[Full Listing Creation & Editing in TUI](./05-tui-full-listing-editor.md)**
   - Multi-step create wizard (`n`) and full listing editor (`E`) in the TUI `Account` tab reusing pickers and attribute editors, plus image upload/delete inside the image modal.
6. **[Quota-Aware Auto-Refresh Scheduler](./06-auto-refresh-scheduler.md)**
   - `pik listings auto-refresh` (`--once` / `--interval`) respecting `RefreshLimits`, `--reserve-free`, `--min-age`, and `--window` with a hard zero-paid-credits guarantee.

### Priority 3 — UX, Background Services & Distribution
7. **[Terminal Image Preview in TUI](./07-tui-image-preview.md)**
   - Pure-Go disk-cached thumbnail preview in `detailModel` using TrueColor half-block Unicode (native Bubble Tea/`tmux`/SSH support) plus optional Kitty/Sixel lightbox.
8. **[Managed Background Watch Service (`pik watch service`)](./08-watch-background-service.md)**
   - User-scope `systemd` timer/service (Linux) and `launchd` LaunchAgent (macOS) management (`install`, `status`, `logs`, `remove`).
9. **[Package Manager Distribution & Self-Update](./09-distribution-and-self-update.md)**
   - Embedded build version (`pik version`), GoReleaser automation for Homebrew/Scoop/AUR + bundled completions, and SHA-256 verified `pik update`.
