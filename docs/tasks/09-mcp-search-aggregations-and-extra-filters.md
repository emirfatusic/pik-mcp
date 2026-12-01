# Task 09: MCP `search_listings` Aggregations & Extra Filters

- **Status:** `todo`
- **Area:** CLI vs. MCP Feature Parity
- **Parent:** [Missing Features](../missing-features.md#2-cli-vs-mcp-feature-parity)

## Goal
Expose remaining `pik search` aggregation and filtering capabilities in MCP `search_listings`: `facets`, `price_stats`, `count_only`/`fast_count`, discount filters, delivery/photo/description filters, equipment requirements, title inclusion, and EUR currency/budget support.

## Scope
1. **MCP `searchArgs` (`internal/adapter/in/mcp/server.go`):**
   - Aggregations: `facets` (e.g., `["brand", "fuel", "year"]`), `price_stats`, `count_only`, `fast_count`.
   - Filters: `only_discounted`, `min_discount`, `delivery`, `min_photos`, `has_description`, `require`, `title_contains`.
   - Currency: `currency` (`KM` | `EUR`) and `budget_eur`.
2. **Response metadata (`internal/core/domain/search.go`):**
   - Ensure `facets`, `price_stats`, and `count` populate the existing schema-v1 `SearchDocument` metadata cleanly (and omit full `items` when `count_only`/`fast_count` is true).

## Acceptance Criteria
- [ ] `fast_count` returns server total from page 1 without fetching extra pages.
- [ ] `facets` and `price_stats` return accurate aggregates matching `pik search --json`.
- [ ] `budget_eur` converts to KM using the fixed `1 EUR = 1.95583 KM` rate.
- [ ] Unit tests cover each new parameter in `internal/adapter/in/mcp/server_test.go`.
