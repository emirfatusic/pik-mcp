# Task 16: MCP Progress Notifications for Long-Running Tools

- **Status:** `todo`
- **Area:** MCP Protocol Capabilities
- **Parent:** [Missing Features](../missing-features.md#3-mcp-protocol-capabilities)

## Goal
Emit MCP `notifications/progress` updates during long-running tool calls so clients can display live progress instead of appearing stalled.

## Scope
1. **Progress helper (`internal/adapter/in/mcp/progress.go`):**
   - Inspect incoming request `_meta.progressToken` from the MCP SDK `CallToolRequest` and emit `session.NotifyProgress(...)` safely (no-op when no `progressToken` is supplied).
2. **Wire into multi-step tools:**
   - `search_listings` when `all_pages=true` or `verify_details=true` / `include_snippets=true` (per page / per hydrated listing).
   - `find_deals` (candidate collection + benchmark queries).
   - `watch_run` (per watch evaluated when `all=true`).
   - Bulk seller tools (`refresh_listings_bulk`, `update_prices_bulk`, and future bulk tools) per item processed.

## Acceptance Criteria
- [ ] Tools emit monotonically increasing `progress` (and `total` when known) notifications when a `progressToken` is provided.
- [ ] Calls without a `progressToken` incur zero errors or overhead.
- [ ] Unit tests verify progress notifications are received by an MCP client during multi-page search and bulk operations.
