# Task 08: MCP `search_listings` Multi-Target & `or` Keyword Merging

- **Status:** `todo`
- **Area:** CLI vs. MCP Feature Parity
- **Parent:** [Missing Features](../missing-features.md#2-cli-vs-mcp-feature-parity)

## Goal
Allow MCP `search_listings` to query multiple categories, brands, models, cantons, cities, and OR-merged keywords in one call, matching `pik search`.

## Scope
1. **MCP `searchArgs` (`internal/adapter/in/mcp/server.go`):**
   - Add plural fields (`category_ids`, `brand_ids`, `model_ids`, `canton_ids`, `city_ids`, `or_keywords`) while remaining backwards-compatible with existing singular fields (`category_id`, `brand_id`, etc.).
   - Support `'a | b'` / `'a OR b'` keyword syntax consistently with `internal/adapter/in/cli/search.go`.
2. **Merge & dedupe pipeline:**
   - Reuse the existing multi-query merge and deduplication logic, preserving bounded `max_pages` and pacing limits.

## Acceptance Criteria
- [ ] Existing singular fields continue to work unchanged; plural fields merge with singular ones cleanly.
- [ ] Duplicate listings across merged queries are deduplicated when `dedupe` is enabled (default).
- [ ] Unit tests verify multi-category, multi-location, and `or_keywords` merging.
