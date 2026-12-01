# Task 07: MCP `search_listings` Geospatial & Vehicle Shorthand Filters

- **Status:** `todo`
- **Area:** CLI vs. MCP Feature Parity
- **Parent:** [Missing Features](../missing-features.md#2-cli-vs-mcp-feature-parity)

## Goal
Bring geospatial filtering (`near`, `radius_km`, `sort_by: "distance"`) and vehicle shorthand filters (`min_year`/`max_year`, `min_km`/`max_km`, `min_power`/`max_power`, `min_hp`/`max_hp`, `fuel`, `transmission`) from `pik search` to the MCP `search_listings` tool.

## Scope
1. **MCP `searchArgs` (`internal/adapter/in/mcp/server.go`):**
   - Add `near` (city name or `lat,lon`), `radius_km`, and allow `sort_by: "distance"`.
   - Add `min_year`, `max_year`, `min_km`, `max_km`, `min_power`, `max_power`, `min_hp`, `max_hp`, `fuel`, and `transmission`.
2. **Reuse core filter/distance logic (`internal/core/service/filters.go`, `internal/core/domain/location.go`):**
   - Wire the new fields into the same client/server filter pipeline used by `pik search` and `find_deals` so behavior is identical.
3. **Documentation (`docs/mcp-server.md`):**
   - Document the new `search_listings` parameters.

## Acceptance Criteria
- [ ] `search_listings` filters by `near` + `radius_km` and sorts by `distance` (populating `distance_km` on returned items).
- [ ] Vehicle shorthand filters work without requiring callers to manually craft `attributes` strings.
- [ ] Unit tests in `internal/adapter/in/mcp/server_test.go` verify geo filtering, distance sorting, and vehicle filters.
