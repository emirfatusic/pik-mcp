# MCP Server Guide

`pik mcp` exposes OLX.ba search, analytics, saved watches, and (optionally) seller management over the [Model Context Protocol (MCP)](https://modelcontextprotocol.io/).

---

## Transports

### 1. Local `stdio` (Claude Desktop, Cursor, Windsurf)

```bash
pik mcp
```

Example Claude Desktop / Cursor MCP config:

```json
{
  "mcpServers": {
    "olx": {
      "command": "pik",
      "args": ["mcp"]
    }
  }
}
```

To allow seller write/mutation tools (disabled by default):

```json
{
  "mcpServers": {
    "olx": {
      "command": "pik",
      "args": ["mcp", "--enable-writes"]
    }
  }
}
```

You can also enable writes via `OLX_MCP_ENABLE_WRITES=1` and select a named auth profile via `--profile <name>` or `OLX_PROFILE=<name>`.

### 2. Streamable HTTP + OAuth 2.0 PKCE (Recommended for Remote Clients)

For remote web clients (ChatGPT desktop, Claude web/desktop remote MCP, etc.):

```bash
pik mcp --http :8080 --tunnel --oauth
```

- `--tunnel` starts an ephemeral `*.trycloudflare.com` tunnel (for a stable URL, use a named Cloudflare tunnel on your own domain).
- `--oauth` enables OAuth 2.0 Authorization Code + PKCE with Dynamic Client Registration (discovery at `<server-url>/.well-known/oauth-authorization-server`).
- **Open multi-user & strict OLX.ba login-only:** Every user signs in directly with their own OLX.ba username/email and password — or an OLX.ba bearer token (useful for Google/Facebook-registered accounts) — on the OAuth consent page and individually chooses `read` (default, read-only) or `read write` (enables seller write tools on their own account). Pass `--token <invite>` only if you also want an invite code on the consent page. The OLX.ba password is exchanged directly with OLX.ba for a session token and is never stored. Requests without a valid OLX.ba session (including stale single-user grants or expired OLX tokens) are rejected with `401` with no anonymous search fallback. Each user's OLX.ba token and saved watches/history are isolated under `~/.config/olx-ba/users/<user-id>/` while the public search cache remains shared.
- Registered clients and OAuth tokens persist under `~/.config/olx-ba/`.

### 3. Streamable HTTP + Static Token

```bash
pik mcp --http :8080 --tunnel --token my-secret
```

Clients pass either `Authorization: Bearer my-secret` or `X-MCP-Token: my-secret`.

> **Loopback safety:** When `--http` listens on a non-loopback address (e.g. `:8080` or `0.0.0.0:8080`) without `--token`, a random token is automatically generated and enforced. Bind explicitly to `127.0.0.1:8080` for unauthenticated local-only access.

---

## Tool Catalog

### Enabled by Default (29 Tools)

| Category | Tools |
| :--- | :--- |
| **Search & Analytics (7)** | `search_listings`, `get_listing`, `get_listings_batch`, `compare_listings`, `find_deals`, `find_similar`, `suggest_listing_price` |
| **Discovery & Taxonomy (12)** | `list_categories`, `suggest_category`, `find_category`, `get_category`, `list_attributes`, `list_locations`, `list_countries`, `list_cities`, `get_city`, `list_brands`, `list_models`, `list_user_listings` |
| **Saved Watches & History (5)** | `watch_list`, `watch_add`, `watch_run`, `watch_remove`, `watch_history` |
| **Account Reads (5, authenticated)** | `get_me`, `list_my_listings`, `get_listing_limits`, `get_refresh_limits`, `get_sponsor_price` |

`search_listings` returns the same schema-v1 `SearchDocument` as `pik search --json`, supporting `available_only` (default `true`), `has_price`, `location` (city/canton name resolution), `seller_type` (`all`/`shop`/`private`), `strict_city`, `exclude_noise`, `exclude_brand`, `exclude_model`, `desc_contains`/`desc_excludes`, `dedupe_cross_seller`, validated `attributes` (`gorivo:benzin;godiste:2008-2013`), derived tech filters, freshness filters (`created_since`, `refreshed_since`, `updated_since`, `max_age_days`, `max_refresh_age_days`), `include_snippets` (attaches compact plain-text `description_snippet` without embedding full `detail` objects), `verify_details` (hydrate live details before ranking), `fresh` (bypass stale HTTP cache, default `true`), bounded `all_pages`, `meta.has_more`, `dedupe`, `fields` projection, compact/full shaping, and `relevance`/`price_asc`/`price_desc`/`date_desc`/year/km/`price_per_m2` sorting. `get_listing` accepts either numeric `id` or `id_or_url` (including slugged URLs like `https://olx.ba/artikal/laptop-lenovo-...-79571154`) plus `include_images`, and is the authoritative source of truth for price, active status, `created_at`, `price_changes`, and provenance-tagged `field_facts`. `get_listings_batch` fetches up to 10 listing IDs or URLs in parallel with bounded concurrency and partial error reporting (`errors[]`). `find_deals` also accepts `exclude_brand`, `exclude_model`, and freshness filters alongside its benchmark and unit-pricing filters.

### Seller Write Tools (14 Tools — Opt-In Only)

Requires `--enable-writes` or `OLX_MCP_ENABLE_WRITES=1` (and `read write` scope when using OAuth):

- **CRUD & Lifecycle:** `create_listing`, `update_listing`, `publish_listing`, `finish_listing`, `hide_listing`, `unhide_listing`, `refresh_listing`, `delete_listing`
- **Images:** `upload_listing_images`, `delete_listing_image`, `set_main_listing_image`
- **Discounts & Sponsorships:** `set_discount`, `finish_discount`, `sponsor_listing`

---

## Authentication, Elicitation & Audit Log

- **Auth resolution order:** `OLX_TOKEN` → `~/.config/olx-ba/auth.json` (or active `--profile`, re-read lazily without restarting MCP) → `OLX_USERNAME` + `OLX_PASSWORD` → interactive MCP `elicitation/create` prompt (disable with `OLX_NO_ELICIT=1`, configure timeout via `OLX_ELICIT_TIMEOUT_MS`).
- **Audit log:** Every write, destructive, or paid MCP tool call — including scope denials, unconfirmed blocks, and `sponsor_listing` dry-run price checks — is appended to `~/.config/olx-ba/audit.jsonl` (`0600`).
- **Query log:** Every MCP tool call (searches, lookups, analytics, watches) is appended as JSONL with `user_id`, `username`, `email`, `client_id`, `tool`, `arguments`, `duration_ms`, and `outcome` to `~/.config/olx-ba/queries.jsonl` (`0600`) and organized by email folder under `~/.config/olx-ba/query-logs/<email>/queries.jsonl` (`0600`, falling back to username/user ID if email is unavailable), plus a live summary line on `stderr` for authenticated remote users.
