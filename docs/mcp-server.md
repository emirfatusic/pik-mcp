# MCP Server Guide

`pik mcp` exposes PIK search, analytics, saved watches, and (optionally) seller management over the [Model Context Protocol (MCP)](https://modelcontextprotocol.io/).

---

## Transports

### 1. Local `stdio` (Claude Code, Codex, Claude Desktop, Cursor, Windsurf)

```bash
pik mcp
```

#### Agent Self-Install Prompt

Paste this prompt into **Claude Code** or **Codex** to install `pik` and register the MCP server automatically:

```text
Install the pik CLI from https://github.com/mustafaGlobal/pik-mcp using `curl -fsSL https://raw.githubusercontent.com/mustafaGlobal/pik-mcp/main/install.sh | sh` (or `go install github.com/mustafaGlobal/pik-mcp/cmd/pik@latest` if needed), ensure ~/.local/bin is on PATH, and verify with `pik version`. Then register `pik mcp` as a read-only MCP server for this client (`claude mcp add -s user pik -- pik mcp` for Claude Code, `codex mcp add pik -- pik mcp` for Codex, or the client's MCP config). Do not enable `--enable-writes` unless I ask.
```

#### Claude Code

```bash
# Read-only (default)
claude mcp add -s user pik -- pik mcp

# With seller write/mutation tools enabled
claude mcp add -s user pik -- pik mcp --enable-writes
```

#### Codex (OpenAI Codex CLI)

```bash
# Read-only (default)
codex mcp add pik -- pik mcp

# With seller write/mutation tools enabled
codex mcp add pik -- pik mcp --enable-writes
```

Or in `~/.codex/config.toml`:

```toml
[mcp_servers.pik]
command = "pik"
args = ["mcp"]
```

To enable seller writes in `config.toml`, set `args = ["mcp", "--enable-writes"]`.

#### Claude Desktop / Cursor / Windsurf

Add to `claude_desktop_config.json` (`~/Library/Application Support/Claude/claude_desktop_config.json` on macOS, `%APPDATA%\Claude\claude_desktop_config.json` on Windows, `~/.config/Claude/claude_desktop_config.json` on Linux) or your editor's MCP JSON config:

```json
{
  "mcpServers": {
    "pik": {
      "command": "pik",
      "args": ["mcp"]
    }
  }
}
```

> **Tip:** GUI apps like Claude Desktop often don't inherit `~/.local/bin` in `PATH`. If it fails to launch `pik`, replace `"command": "pik"` with the absolute path from `which pik`.

To allow seller write/mutation tools (disabled by default):

```json
{
  "mcpServers": {
    "pik": {
      "command": "pik",
      "args": ["mcp", "--enable-writes"]
    }
  }
}
```

You can also enable writes via `PIK_MCP_ENABLE_WRITES=1` and select a named auth profile via `--profile <name>` or `PIK_PROFILE=<name>`.

### 2. Streamable HTTP + OAuth 2.0 PKCE (Recommended for Remote Clients)

For remote web clients (ChatGPT desktop, Claude web/desktop remote MCP, etc.):

```bash
pik mcp --http :8080 --tunnel --oauth
```

- `--tunnel` starts an ephemeral `*.trycloudflare.com` tunnel (for a stable URL, use a named Cloudflare tunnel on your own domain).
- `--oauth` enables OAuth 2.0 Authorization Code + PKCE with Dynamic Client Registration (discovery at `<server-url>/.well-known/oauth-authorization-server`).
- **Open multi-user & strict PIK login-only:** Every user signs in directly with their own PIK username/email and password — or a PIK bearer token (useful for Google/Facebook-registered accounts) — on the OAuth consent page and individually chooses `read` (default, read-only) or `read write` (enables seller write tools on their own account). Pass `--token <invite>` only if you also want an invite code on the consent page. The PIK password is exchanged directly with PIK for a session token and is never stored. Requests without a valid PIK session (including stale single-user grants or expired PIK tokens) are rejected with `401` with no anonymous search fallback. Each user's PIK token and saved watches/history are isolated under `~/.config/pik/users/<user-id>/` while the public search cache remains shared.
- Registered clients and OAuth tokens persist under `~/.config/pik/`.

### 3. Streamable HTTP + Static Token

```bash
pik mcp --http :8080 --tunnel --token my-secret
```

Clients pass either `Authorization: Bearer my-secret` or `X-MCP-Token: my-secret`.

> **Loopback safety:** When `--http` listens on a non-loopback address (e.g. `:8080` or `0.0.0.0:8080`) without `--token`, a random token is automatically generated and enforced. Bind explicitly to `127.0.0.1:8080` for unauthenticated local-only access.

---

## Tool Catalog

### Enabled by Default (32 Tools)

| Category | Tools |
| :--- | :--- |
| **Search & Analytics (7)** | `search_listings`, `get_listing`, `get_listings_batch`, `compare_listings`, `find_deals`, `find_similar`, `suggest_listing_price` |
| **Discovery & Taxonomy (14)** | `list_categories`, `suggest_category`, `find_category`, `get_category`, `list_attributes`, `list_locations`, `list_countries`, `list_cities`, `get_city`, `list_brands`, `list_models`, `list_user_listings`, `get_user_profile`, `validate_listing_draft` |
| **Saved Watches & History (5)** | `watch_list`, `watch_add`, `watch_run`, `watch_remove`, `watch_history` |
| **Account Reads (6, authenticated)** | `get_me`, `get_account_overview`, `list_my_listings`, `get_listing_limits`, `get_refresh_limits`, `get_sponsor_price` |

`search_listings` returns the same schema-v1 `SearchDocument` as `pik search --json`, supporting `available_only` (default `true`), `has_price`, `location` (city/canton name resolution), `seller_type` (`all`/`shop`/`private`), `strict_city`, `exclude_noise`, `exclude_brand`, `exclude_model`, `desc_contains`/`desc_excludes`, `dedupe_cross_seller`, validated `attributes` (`gorivo:benzin;godiste:2008-2013`), derived tech filters, freshness filters (`created_since`, `refreshed_since`, `updated_since`, `max_age_days`, `max_refresh_age_days`), `include_snippets` (attaches compact plain-text `description_snippet` without embedding full `detail` objects), `verify_details` (hydrate live details before ranking), `fresh` (bypass stale HTTP cache, default `true`), bounded `all_pages`, `meta.has_more`, `dedupe`, `fields` projection, compact/full shaping, and `relevance`/`price_asc`/`price_desc`/`date_desc`/year/km/`price_per_m2` sorting. `get_listing` accepts either numeric `id` or `id_or_url` (including slugged URLs like `https://olx.ba/artikal/laptop-lenovo-...-79571154`) plus `include_images`, and is the authoritative source of truth for price, active status, `created_at`, `price_changes`, and provenance-tagged `field_facts`. `fields` names are validated: unknown names are dropped and reported in `warnings[]` with the list of valid names, and alias rewrites (e.g. `kw` → `power_kw`) are reported too; requested fields are always present in compact output (`null` when the listing has no value). Search cards do not carry `power_kw`, `transmission`, `body`, `engine_cc` or `created_at`; requesting any of them makes `search_listings` fetch listing details automatically (capped at 50 rows, with a warning). `include_attributes` is deprecated and ignored. Brand and model names: `search_listings` accepts `brand` and `model` names (e.g. `brand: "skoda", model: "Octavia Scout"`), resolved within the category like `category` and `location`; an unknown or ambiguous name fails with the candidates, and the resolution is echoed in `filters` (`brand_name`, `model_name`). `list_brands` takes an optional `name` filter. Model groups: `list_models` returns entries named "… (Svi)" with their child models in `models[]`; `model_id` set to a group ID includes all children (Octavia (Svi) 7895 = Octavia 1450 + Octavia RS 1897 + Octavia Scout 7910), while a child ID matches only that model. `list_brands` reports `meta.has_models` from `list_models`, because PIK's own flag is false for cars. Price history lives in `price_changes`: one entry per change, oldest first, with `changed_at`, `from_price`, `to_price` (the newest change ends at the current price), `from_by_agreement`/`to_by_agreement` for a price of 0 ("by agreement"), and `possible_typo` when the two prices differ 5× or more; it is `[]` when the price never changed. `price` on each entry equals `from_price` (kept for compatibility). **`price_history` is deprecated**: it only repeats the current discount state from `price` and will be removed in a later release. `price.price_updated_at` is the newest change, or `created_at` when there is none, and `price.price_updated_at_source` says which (`price_history` or `created_at_fallback`). Detail documents carry data-quality `flags[]` (`code`, `severity`, `message`): `km_mismatch` when the description mentions a higher mileage than the km field, and `body_type_inconsistent` when a wagon-only variant (Octavia/Superb Scout, A4/A6 allroad, Passat/Golf Alltrack, V60/V90 Cross Country) is listed with another body type. Reused-photo and shared-description checks are deferred. `get_listings_batch` fetches up to 10 listing IDs or URLs in parallel with bounded concurrency and partial error reporting (`errors[]`). `find_deals` also accepts `exclude_brand`, `exclude_model`, and freshness filters alongside its benchmark and unit-pricing filters.

### Interactive Photo Galleries (MCP Apps)

`get_listing` and `search_listings` attach MCP App UI metadata (`_meta.ui.resourceUri`) backed by two self-contained `ui://` HTML resources (`text/html;profile=mcp-app`):

- `ui://pik/listing-gallery` — interactive photo carousel, thumbnails, keyboard navigation, price/status badges, key attributes, and "Open on OLX.ba" action.
- `ui://pik/search-gallery` — responsive photo card grid with client-side filtering and cover thumbnails passed via `_meta.pik_thumbnails` (so compact mode still omits image arrays from LLM context).

MCP Apps-capable hosts (e.g. Claude Desktop/Web, ChatGPT, VS Code) render these views inline; CLI clients (Claude Code, Codex) ignore `_meta.ui` and continue using the structured JSON output.

### Seller Write Tools (16 Tools — Opt-In Only)

Requires `--enable-writes` or `PIK_MCP_ENABLE_WRITES=1` (and `read write` scope when using OAuth):

- **CRUD & Lifecycle:** `create_listing`, `update_listing`, `publish_listing`, `finish_listing`, `hide_listing`, `unhide_listing`, `refresh_listing`, `delete_listing` (paid categories require `confirm=true`)
- **Bulk Operations (dry-run by default):** `refresh_listings_bulk`, `update_prices_bulk`
- **Images:** `upload_listing_images`, `delete_listing_image`, `set_main_listing_image`
- **Discounts & Sponsorships:** `set_discount` (`confirm=true`), `finish_discount`, `sponsor_listing` (`confirm=true` + live price check)

---

## Authentication, Elicitation & Audit Log

- **Auth resolution order:** `PIK_TOKEN` → `~/.config/pik/auth.json` (or active `--profile`, re-read lazily without restarting MCP) → `PIK_USERNAME` + `PIK_PASSWORD` → interactive MCP `elicitation/create` prompt (disable with `PIK_NO_ELICIT=1`, configure timeout via `PIK_ELICIT_TIMEOUT_MS`).
- **Audit log:** Every write, destructive, or paid MCP tool call — including scope denials, unconfirmed blocks, and `sponsor_listing` dry-run price checks — is appended to `~/.config/pik/audit.jsonl` (`0600`).
- **Query log:** Every MCP tool call (searches, lookups, analytics, watches) is appended as JSONL with `user_id`, `username`, `email`, `client_id`, `tool`, `arguments`, `duration_ms`, and `outcome` to `~/.config/pik/queries.jsonl` (`0600`) and organized by email folder under `~/.config/pik/query-logs/<email>/queries.jsonl` (`0600`, falling back to username/user ID if email is unavailable), plus a live summary line on `stderr` for authenticated remote users.
