# Comprehensive Improvement Plan for `pik-mcp` Based on `omznc/pik-mcp`

**Status:** full gap analysis & improvement roadmap  
**Date:** 2026-11-17  
**Reference repository:** `https://github.com/omznc/pik-mcp`

---

## 1. Architectural & Feature Comparison

| Area | `pik-mcp` (current) | `omznc/pik-mcp` | Gap / Opportunity |
| --- | --- | --- | --- |
| **Architecture** | Go hexagonal (`core/domain`, `core/port`, `core/service`, `adapter/in/{cli,mcp,tui}`, `adapter/out/olx`) | TypeScript/Bun MCP server + minimal auth CLI (`login`, `logout`, `status`) | Keep hexagonal Go core; bring `pik-mcp`'s API coverage, auth, and MCP UX into adapters & ports |
| **Search & Analytics** | Validated `CODE:VALUE` attributes + hex encoding, `find_deals` (KM/m² medians), `find_similar`, deduplication, `strict_city`, `exclude_noise`, `watch`, JSONL/CSV export | Basic `GET /search` (`olx_search_listings`) | `pik-mcp` is far stronger here |
| **API Endpoint Coverage** | 8 read endpoints (`search`, `listings/:id`, `categories`, `attributes`, `country-states`, `cantons/:id/cities`, `brands`, `models`) | 36 MCP tools covering search + official OLX API (user profile, seller listings, category suggest/find, flat cities, listing CRUD, images, discounts, sponsorships) | Major API surface gap in `pik-mcp` |
| **Auth & Session Lifecycle** | None (public read endpoints only) | `login`/`logout`/`status` CLI, `auth.json` (`0600`), env credentials, single-flight `401` re-login, legacy headers, MCP `elicitation/create` | Full auth subsystem needed for private/write endpoints |
| **HTTP Client Resilience** | Token-bucket rate limiter (`2 rps`, concurrency `2`), `429` + `Retry-After`, disk cache (`15m`), `--offline` | Timeout (`OLX_TIMEOUT_MS`), `429` + `Retry-After`, `GET`-only `5xx`/timeout retries, `OLX_BASE_URL` override, non-JSON error passthrough | Add `BaseURL`, write-safe retry rules, and cache invalidation on writes |
| **MCP Server Ergonomics** | 10 tools, `ReadOnlyHint: true` only, `nil` `ServerOptions` (no `Instructions`), full `SearchDocument` / category tree payloads, `stdio` + HTTP + OAuth PKCE + tunnel | Server `Instructions`, full `ToolAnnotations`, `compact` vs `full` shaping, `isError` recovery hints, MCP `elicitation` | Significant MCP usability & context-efficiency upgrades |
| **Testing & CI** | Go unit/domain/CLI/TUI tests + `runMCPSearch` direct tests; no `.github/workflows` | `shape.test.ts`, `client.test.ts`, `auth-store.test.ts`, real stdio `smoke.test.ts`, opt-in `OLX_LIVE_TESTS=1`, GitHub Actions CI + release | Add E2E MCP client tests, HTTP state-machine tests, and CI |

---

## 2. Full OLX API Surface Expansion

Currently `internal/core/port/olx.go` (`OlxGateway`) and `internal/adapter/out/olx/client.go` expose 8 read methods. Extending the port (or splitting into `OlxReadGateway` / `OlxAccountGateway` / `OlxWriteGateway` so existing read-only test doubles don't break unnecessarily) unlocks the full OLX.ba platform.

### 2.1 Missing Read-Only / Discovery Endpoints

*(Verify on live API which of these require authentication vs work anonymously — `pik-mcp` treats everything except `GET /search` as requiring a token, whereas `pik-mcp` already calls `/categories`, `/country-states`, etc. without a token.)*

| Endpoint | `pik-mcp` Tool | Improvement in `pik-mcp` |
| --- | --- | --- |
| `GET /categories/suggest?keyword=` | `olx_suggest_category` | Add `SuggestCategories(ctx, keyword)` + `pik categories --suggest` + MCP `suggest_category` so agents resolve `category_id` without pulling the full tree. |
| `GET /categories/find?name=` | `olx_find_category` | Add `FindCategories(ctx, name)` returning matching categories with full tree paths. |
| `GET /categories/:id` | `olx_categories(parent_id)` | Fetch only children of a category instead of `include_all=1`. |
| `GET /category/:id` | `olx_category` | Fetch single-category flags (`show_price`, `show_brand`, `brand_required`, `model_required`, `has_models`, `show_condition`, `shipping_available`, `listing_fee`, `base_listing_price`). |
| `GET /cities` | `olx_cities` | Replace the N+1 country → canton → `/cantons/:id/cities` loop in `enrichCityNames` (`internal/adapter/in/mcp/enrich.go`) and `loadAllCities` (`internal/adapter/in/cli/resolver.go`) with a single cached call if accessible unauthenticated. |
| `GET /cities/:id` | `olx_city` | Single-city fallback lookup (zip code, coordinates, canton/country IDs) when a `city_id` isn't already cached. |
| `GET /countries` | `olx_countries` | Country ID/name/code lookup. |
| `GET /users/:username/listings` | `olx_user_listings` (`active`) | Browse all active listings of a shop/seller (`pik seller <username>` + MCP `list_user_listings`). |

### 2.2 Authenticated Account & Quota Endpoints

| Endpoint | `pik-mcp` Tool | Improvement in `pik-mcp` |
| --- | --- | --- |
| `GET /me` | `olx_me` | Inspect current user profile, verification flags, location, and **OLX credit balance** (`pik me` / `pik auth status` + MCP `get_me`). |
| `GET /users/:id/listings/{finished,inactive,expired,hidden}` | `olx_user_listings` | Manage non-public inventory across all 5 states (`pik my-listings --state expired\|hidden\|...` + MCP `list_user_listings`). |
| `GET /listing/refresh/limits` | `olx_refresh_limits` | Check `{free_limit, free_count, paid_count, listing_count}` before bumping ads. |
| `GET /listing-limits` | `olx_listing_limits` | Check per-segment quotas (`cars`, `real-estate`, `other`) before creating listings. |

### 2.3 Listing Lifecycle & Write Endpoints

Note: `docs/olx-cli-feature-requests.md` (§10 *Non-goals*) originally scoped out posting/editing. Implementing these turns `pik-mcp` into a full buyer + seller CLI/TUI/MCP suite:

| Endpoint | `pik-mcp` Tool | Key Live-API Semantics from `pik-mcp` |
| --- | --- | --- |
| `POST /listings` | `olx_create_listing` | Starts in `DRAFT` status; accepts validated category attributes as `{id, value}` pairs. |
| `PUT /listings/:id` | `olx_update_listing` | **Critical quirk verified on live API:** first `PUT` on a `DRAFT` listing automatically publishes it to `active` (same as `/publish`). Must warn users/models explicitly! |
| `POST /listings/:id/publish` | `olx_publish_listing` | Moves a `DRAFT` listing to `active`. |
| `DELETE /listings/:id` | `olx_delete_listing` | Irreversible deletion (`DestructiveHint: true`, CLI confirmation / `--yes`). |
| `POST /listings/:id/finish` | `olx_finish_listing` | Mark as sold/finished (reversible/archived). |
| `POST /listings/:id/hide` | `olx_hide_listing` | Temporarily hide active listing. |
| `POST /listings/:id/unhide` | `olx_unhide_listing` | Restore hidden listing. |
| `PUT /listings/:id/refresh` | `olx_refresh_listing` | Bump listing; paid once free quota from `/listing/refresh/limits` is exhausted. |

### 2.4 Image Upload & Management

| Endpoint | `pik-mcp` Tool | Implementation Requirements |
| --- | --- | --- |
| `POST /listings/:id/image-upload` | `olx_upload_listing_images` | Multipart form upload (`images[]`) supporting both local file paths and remote image URLs; detect extension MIME type (`image/jpeg`, `image/png`, `image/webp`, `image/avif`, `image/heic` — OLX rejects `application/octet-stream`); enforce 15 MB per-image limit (check `Content-Length` before buffering remote downloads, `30s` download timeout). |
| `POST /listings/:id/image-delete` | `olx_delete_listing_image` | Remove image by `imageId` (`DestructiveHint: true`). |
| `POST /listings/:id/image-main` | `olx_set_main_listing_image` | Promote `imageId` to cover image. |

### 2.5 Discounts & Paid Sponsorships

| Endpoint | `pik-mcp` Tool | Implementation Requirements |
| --- | --- | --- |
| `GET /listings/:id/sponsore/price` | `olx_sponsor_price` | Dry-run cost breakdown `{search, refresh, locations, extras, total}` for `type` (`0\|1\|2`), `days` (`1\|2\|3\|5\|7\|14\|21\|30`), `refresh_every` (`0\|3\|6\|8\|24`), `locations[]` (`homepage`). |
| `POST /listings/:id/sponsore` | `olx_sponsor_listing` | **Spends real OLX credits.** Always require prior price check + `DestructiveHint: true` + explicit user confirmation (`--yes` flag in CLI). |
| `POST /listings/:id/discount` | `olx_set_discount` | Set discounted price in KM for `3`, `7`, or `30` days (`price` is the new final price, not the discount delta). |
| `POST /listings/:id/discount/finish` | `olx_finish_discount` | End active discount early and restore original price. |

---

## 3. Optional Authentication Architecture (Progressive Enhancement)

Unlike `pik-mcp`—which requires authentication for every endpoint except `GET /search`—`pik-mcp` already runs all search, market analytics, and taxonomy/location lookups unauthenticated. **Authentication in `pik-mcp` must remain strictly optional:**

- **Zero-config anonymous default:** Existing read-only commands (`search`, `show`, `deals`, `similar`, `attributes`, `categories`, `locations`, `cities`, `brands`, `models`, `watch`), the TUI, and read-only MCP tools continue working without credentials, tokens, or login popups.
- **Lazy auth only when needed:** Credentials are only resolved when an authenticated or write endpoint (`/me`, `my-listings`, listing CRUD, image upload, discounts, sponsorships) is explicitly invoked, or if an endpoint returns `401` and credentials are configured.
- **Optional auth/write surface in MCP:** `pik mcp` can either keep read-only tools unauthenticated while gating write/account tools lazily at call time, or expose write/account tools only when opted in (e.g., `pik mcp --enable-writes` or when credentials are present) so read-only setups never expose destructive tools to an AI agent unintentionally.

When a user *does* opt into authenticated/write features, adopt the credential pipeline proven in `pik-mcp` (`src/auth-store.ts`, `src/client.ts`, `src/cli.ts`, `src/elicit.ts`):

### 3.1 Token Store (`auth.json`)
- Store tokens in `os.UserConfigDir()/olx-ba/auth.json` (respecting `XDG_CONFIG_HOME` and `OLX_CONFIG_DIR` / `OLX_MCP_CONFIG_DIR` override for isolated tests).
- Enforce `0700` directory permissions and `0600` file permissions on both creation and overwrite (`os.Chmod` after atomic temp-file rename).
- Persist `{token, username, saved_at}` only — **never store raw passwords on disk**.

### 3.2 Credential Resolution Order
Mirror `pik-mcp`'s exact precedence:
1. In-memory / runtime token (set by `login` in the current process).
2. `OLX_TOKEN` environment variable (`Authorization: Bearer <token>`).
3. Saved token in `auth.json` (re-read lazily while no token is held in memory so running `pik login` in another terminal takes effect in a live MCP server **without restarting it**).
4. `OLX_USERNAME` + `OLX_PASSWORD` env vars → lazy `POST /auth/login` (exchanged token stays in memory and is **not** written over the user's `auth.json`).
5. Legacy `OLX_CLIENT_ID` + `OLX_CLIENT_TOKEN` headers (`OLX-CLIENT-ID`, `OLX-CLIENT-TOKEN`), used only when no bearer credential exists.
6. Interactive MCP elicitation prompt (if the MCP client supports it).

### 3.3 Concurrency & `401` Renewal State Machine
- **Single-flight login (`loginInFlight` / `golang.org/x/sync/singleflight`):** when multiple concurrent tool calls trigger authentication at once, share a single `POST /auth/login` or elicitation round-trip instead of spawning duplicate prompts/requests.
- **Smart `401` recovery:**
  1. First check if another parallel call already updated the in-memory token (`sentToken != currentToken`).
  2. If running on `auth.json` (not env creds), re-read `auth.json` from disk — another terminal/process may have refreshed it.
  3. Otherwise re-authenticate once (`authRetried` guard prevents infinite 401 loops) via `OLX_USERNAME`/`OLX_PASSWORD` or MCP elicitation.
  4. **Do not clear the rejected token on failed re-auth:** leaving it prevents subsequent calls from misreporting "Not logged in" instead of "OLX API rejected the token".
- **Separate `clearToken()` behavior:** `pik logout` deletes `auth.json` and clears memory without falling back.

### 3.4 Terminal Auth Subcommands (`pik login`, `pik logout`, `pik auth status`)
- `pik login`: check TTY (`term.IsTerminal`), read password without echo (`golang.org/x/term.ReadPassword`), call `POST /auth/login` with `device_name`, persist token. Never accept `--password` as a CLI arg (keeps secrets out of shell history).
- `pik logout`: remove `auth.json` and warn that OLX server-side revocation must be done in account settings.
- `pik auth status`: print active credential source, config path, saved timestamp, and verify live against `GET /me`.

### 3.5 MCP Elicitation (`elicitation/create`)
- Only triggered when an **authenticated/write** MCP tool runs without credentials on a client that advertised `capabilities.elicitation` during `initialize` (never triggered on public read-only tools or server startup):
  - Send `elicitation/create` asking for `username` and `password` (with `OLX_ELICIT_TIMEOUT_MS`, default 5m, and `OLX_NO_ELICIT=1` opt-out).
  - Exchange credentials for a token, persist to `auth.json`, and transparently retry the interrupted tool call.
  - Because credentials travel via the MCP elicitation channel rather than tool parameters, the password never enters the LLM conversation transcript.
  - If the client does not support elicitation or the user cancels, return a clear `isError` message instructing them to run `pik login` in a terminal (and noting no MCP restart is required).

### 3.6 TUI Integration (`internal/adapter/in/tui`)
- Show active OLX account / auth status in the TUI header or MCP tab, and allow logging in/out or inspecting own active/expired/hidden listings without leaving the TUI.

---

## 4. MCP Server Protocol & Context Efficiency (`internal/adapter/in/mcp`)

### 4.1 Server `Instructions`
In `internal/adapter/in/mcp/server.go`, `NewServer` currently passes `nil` for `*mcpsdk.ServerOptions`. Populate `Instructions` with:
- Standard flows (`suggest_category` / `list_categories` → `list_attributes` → `search_listings` → `get_listing` / `find_deals` / `find_similar`; and seller flows if write tools are added).
- `CODE:VALUE` attribute filter syntax and currency note (all prices in KM / BAM).
- Warnings on irreversible/paid actions and `DRAFT` auto-publish behavior (if write tools are added).
- Auth guidance (prefer elicitation or terminal `pik login` over passing passwords in chat).

### 4.2 Full `ToolAnnotations` Taxonomy
Currently `server.go` only sets `ReadOnlyHint: true`. Update all tools to carry complete annotations:
- `READS`: `ReadOnlyHint: true, IdempotentHint: true, OpenWorldHint: true`
- `WRITES` (idempotent mutations: `update`, `publish`, `finish`, `hide`, `unhide`, `set_main_image`, `set_discount`, `finish_discount`): `ReadOnlyHint: false, DestructiveHint: false, IdempotentHint: true, OpenWorldHint: true`
- `WRITES_ONCE` (non-idempotent mutations: `create_listing`, `upload_images`, `refresh_listing`): `ReadOnlyHint: false, DestructiveHint: false, IdempotentHint: false, OpenWorldHint: true`
- `DESTROYS` (irreversible or balance-spending: `delete_listing`, `delete_listing_image`, `sponsor_listing`): `ReadOnlyHint: false, DestructiveHint: true, IdempotentHint: true, OpenWorldHint: true`
- Local-only actions (`logout`): `DestructiveHint: true, OpenWorldHint: false`

### 4.3 Context-Window Shaping (`fields`, `compact`, `parent_id`)
`pik-mcp` (`src/tools/shape.ts`) trims verbose responses by default (`compactMe`, `compactCities`, `compactCategories`, `compactListing`, `compactListingList`, `compactAttributes`) with an explicit `full: true` opt-in. Apply similar context protection in `pik-mcp`:
- **`search_listings`:** add `fields` projection (parity with CLI `--fields`) and omit irrelevant null/empty category-specific fields when `compact` is used; consider lowering MCP default `per_page` from `40` to `20` (keeping `all_pages` for bulk analysis).
- **`list_categories`:** support `parent_id` and `max_depth` so agents don't ingest the entire category tree on every lookup.
- **`list_cities` / `get_me` / `get_listing`:** provide compact summaries by default (or `full: true` / `fields`) so medal lists, notification settings, and full coordinate trees don't bloat context.

### 4.4 Actionable Tool Errors & Input Validation
- Surface `OlxAuthError`, `OlxTimeoutError`, and `OlxApiError` as readable `CallToolResult{IsError: true}` messages rather than opaque transport/JSON errors.
- Include `pik-mcp`'s diagnostic hints:
  - `403`/`404`: *"OLX returns 403/404 for endpoints your account lacks permission for, so a 404 may mean 'not allowed' rather than 'does not exist'."*
  - Timeouts: include endpoint, timeout limit, and env/flag to raise it.

---

## 5. HTTP Client & Gateway Hardening (`internal/adapter/out/olx`)

1. **Method-Safe Retries (`internal/adapter/out/olx/client.go`):**
   - Currently `Client` only executes `GET` requests. When `POST`/`PUT`/`DELETE` are introduced, **restrict `5xx` and network/timeout retries strictly to `GET`** — retrying a `5xx` `POST` or `PUT` risks creating duplicate listings or double-charging sponsorship credits.
   - Keep `429` retry with `Retry-After` (capped sensibly, e.g. `10s`-`60s`) and jittered backoff.
2. **Configurable `BaseURL` (`OLX_BASE_URL`):**
   - Replace hardcoded `const baseURL = "https://api.olx.ba"` in `client.go` and `url.go` with `HTTPOptions.BaseURL` (defaulting to `os.Getenv("OLX_BASE_URL")`, then `https://api.olx.ba`). Enables pointing both Go tests and compiled binary smoke tests at `httptest.Server`.
3. **Cache Invalidation on Mutations:**
   - Currently `responseCache` (`internal/adapter/out/olx/cache.go`) caches all `GET` responses for 15 minutes (`CacheTTL`). If write operations are added, **never cache `POST`/`PUT`/`DELETE`**, and invalidate or bypass cache for affected `/listings/:id` and `/users/...` keys after mutations.
4. **Non-JSON Error Body Passthrough:**
   - When OLX returns HTML error pages or plain text (`502`/`503` gateway errors), include a bounded snippet in the typed `OlxApiError` instead of failing on `json.Unmarshal`.
5. **Typed Error Hierarchy (`internal/adapter/out/olx/errors.go`):**
   - Add `ErrUnauthorized` (`401`), `ErrValidation` (`422`), and `ErrTimeout` alongside `ErrRateLimited`, `ErrBlocked`, `ErrNotFound`, `ErrServerError` so callers (CLI, TUI, MCP) can handle each cleanly.

---

## 6. Testing, CI & Release Engineering

### 6.1 End-to-End MCP Protocol Smoke Tests
In `internal/adapter/in/mcp/server_test.go`, `runMCPSearch` is currently tested directly in Go. Add full protocol tests inspired by `pik-mcp/test/smoke.test.ts`:
- Connect a real `mcpsdk.Client` to `NewServer(...)` over `InMemoryTransport` and/or `StdioTransport` (spawning the compiled binary).
- Verify `ListTools`: every tool has a non-empty description, valid object `InputSchema`, and exact `Annotations` (`ReadOnlyHint`, `DestructiveHint`, `IdempotentHint`, `OpenWorldHint`).
- Test `httptest.Server` end-to-end flows: unauthenticated `search_listings`, `401` → token renewal / elicitation → retry, dismissed elicitation, `OLX_NO_ELICIT=1`, schema validation errors, and clean `stdout` (zero non-JSON-RPC log leakage).

### 6.2 Comprehensive HTTP Client State-Machine Tests
Inspired by `pik-mcp/test/unit/client.test.ts` and `auth-store.test.ts`, add unit tests covering:
- Credential precedence (`OLX_TOKEN` vs `auth.json` vs `OLX_USERNAME`/`OLX_PASSWORD` vs legacy `OLX-CLIENT-*`).
- Single-flight login deduplication under parallel requests.
- `401` re-login cap (at most once per request), preserving rejected token on failure, and picking up a newer `auth.json` written by a concurrent CLI `pik login`.
- Strict `GET`-only `5xx` and timeout retries (asserting `POST` fails immediately after 1 call on `500` or timeout).
- `auth.json` file mode enforcement (`0600` on create and overwrite) and corrupt/missing file handling.

### 6.3 CI Pipeline & Opt-In Live Contract Tests
`pik-mcp` currently has no `.github/workflows`. Add a CI workflow modeled on `pik-mcp/.github/workflows/ci.yml`:
- **On every PR / push:** `go vet ./...`, `go test -race ./...`, `go build ./cmd/pik`.
- **Opt-in live API suite (`OLX_LIVE_TESTS=1`):** run on `main` pushes / tags with `continue-on-error: true` so upstream OLX API changes are caught early without blocking unrelated PRs.
- **Tagged releases (`v*`):** automated cross-platform binary builds (`linux`, `darwin`, `windows` via GoReleaser or `go build`) attached to GitHub Releases.

---

## 7. Full Phased Implementation Roadmap

| Phase | Priority | Item | Primary Target Files |
| --- | --- | --- | --- |
| **Phase 1: MCP & Testability** | **P0** | Add `ServerOptions.Instructions`, full `ToolAnnotations`, and actionable MCP error formatting | `internal/adapter/in/mcp/server.go`, `internal/adapter/out/olx/errors.go` |
| | **P0** | Add `BaseURL` (`OLX_BASE_URL`) to `port.HTTPOptions`, `Client`, and `buildSearchURL` | `internal/core/port/olx.go`, `internal/adapter/out/olx/client.go`, `url.go` |
| | **P0** | Add real `mcpsdk.Client` E2E tests (`ListTools`, annotations, `httptest.Server`, stdio hygiene) | `internal/adapter/in/mcp/server_test.go` |
| | **P0** | Add GitHub Actions CI (`go vet`, `go test -race`, `go build`, opt-in `OLX_LIVE_TESTS=1`) | `.github/workflows/ci.yml` |
| **Phase 2: Discovery & Context** | **P1** | Add `fields` projection, `parent_id`/`max_depth` on categories, and compact MCP output options | `internal/adapter/in/mcp/server.go`, `internal/core/domain/schema.go` |
| | **P1** | Verify & integrate `/categories/suggest`, `/categories/find`, `/categories/:id`, `/category/:id`, `/cities`, `/cities/:id`, `/countries`, `/users/:username/listings` | `internal/core/port/olx.go`, `internal/adapter/out/olx/client.go`, `cli`, `mcp` |
| | **P1** | Replace N+1 `/cantons/:id/cities` loops with cached `/cities` (if unauthenticated) | `internal/adapter/in/mcp/enrich.go`, `internal/adapter/in/cli/resolver.go` |
| **Phase 3: Auth Infrastructure** | **P2** | Implement `auth.json` (`0600`), env credential precedence, `401` single-flight renewal, and `GET`-only retry rules | `internal/adapter/out/olx/auth.go`, `client.go`, `errors.go` |
| | **P2** | Add `pik login`, `pik logout`, `pik auth status` CLI commands + TUI auth panel | `internal/adapter/in/cli/auth.go`, `internal/adapter/in/tui/` |
| | **P2** | Implement MCP `elicitation/create` flow with `OLX_NO_ELICIT` & `OLX_ELICIT_TIMEOUT_MS` | `internal/adapter/in/mcp/elicit.go`, `server.go` |
| **Phase 4: Seller Write Suite** | **P3** | Add authenticated account tools (`/me`, `/users/:id/listings/*`, `/listing-limits`, `/listing/refresh/limits`) | `internal/core/port/olx.go`, `out/olx`, `in/cli`, `in/mcp` |
| | **P3** | Add listing CRUD & lifecycle (`create`, `update` with `DRAFT` warning, `publish`, `finish`, `hide`, `unhide`, `refresh`, `delete`) + cache invalidation | `internal/core/port/olx.go`, `out/olx`, `in/cli`, `in/mcp` |
| | **P3** | Add image upload (local + URL, 15 MB cap, MIME detection), `image-delete`, `image-main` | `internal/adapter/out/olx/images.go`, `in/cli`, `in/mcp` |
| | **P3** | Add discounts & sponsorships (`sponsor_price`, `sponsor_listing` with `--yes` / `DestructiveHint`, `set_discount`, `finish_discount`) | `internal/adapter/out/olx/sponsor.go`, `in/cli`, `in/mcp` |
