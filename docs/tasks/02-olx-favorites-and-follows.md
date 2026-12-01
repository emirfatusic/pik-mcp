# Task 02: Native OLX.ba Favorites & Followed Sellers

- **Status:** `todo`
- **Area:** OLX.ba Platform Features
- **Parent:** [Missing Features](../missing-features.md#1-olxba--pikba-platform-features)

## Goal
Integrate OLX.ba's native server-side saved/bookmarked listings (*spašeni oglasi*), server-side saved searches, and followed sellers/shops.

## Scope
1. **Port & domain (`internal/core/port/pik.go`, `internal/core/domain/`):**
   - Define an optional `PikFavoritesGateway` port for listing/saving/removing favorite listings and followed sellers.
2. **Outbound adapter (`internal/adapter/out/pik/`):**
   - Implement authenticated HTTP calls and invalidate local user cache entries on mutation.
3. **CLI (`internal/adapter/in/cli/`):**
   - Add `pik favorites list|add|rm` and `pik following list|add|rm` supporting listing IDs/URLs and usernames, with `--json` output.
4. **MCP (`internal/adapter/in/mcp/`):**
   - Expose read tools (`list_favorites`, `list_followed_sellers`) by default and mutation tools behind `--enable-writes`.

## Acceptance Criteria
- [ ] Listing favorites returns paginated schema-v1 `SearchDocument` results compatible with existing projection/compact formatting.
- [ ] Add/remove operations are idempotent-safe and covered by `httptest.Server` unit tests.
- [ ] MCP write tools are gated by `--enable-writes`, OAuth `read write` scope, and logged to `audit.jsonl`.
