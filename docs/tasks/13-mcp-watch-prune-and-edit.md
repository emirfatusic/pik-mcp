# Task 13: MCP `watch_prune`, `watch_update` & Alert Configuration

- **Status:** `todo`
- **Area:** CLI vs. MCP Feature Parity
- **Parent:** [Missing Features](../missing-features.md#2-cli-vs-mcp-feature-parity)

## Goal
Close the watch management parity gap between `pik watch` and MCP watch tools by adding history pruning, in-place watch updates, and optional alert/webhook configuration.

## Scope
1. **MCP watch tools (`internal/adapter/in/mcp/watch.go`):**
   - Add `watch_prune` (wrapping `service.WatchHistory` prune logic with `older_than` duration, e.g. `"90d"`, and `dry_run` option).
   - Add `watch_update` to modify an existing watch's filters, `min_discount`, or `max_pages` without losing its seen-state/history.
   - Optionally expose webhook target/format fields on `watch_add`/`watch_update` (restricted or validated against SSRF on remote multi-user HTTP servers).
2. **Per-user isolation:**
   - Ensure all new watch tools resolve the per-user watch directory under `~/.config/pik/users/<user-id>/` in multi-user OAuth mode.

## Acceptance Criteria
- [ ] `watch_prune` removes entries older than `older_than` and returns the pruned count.
- [ ] `watch_update` preserves existing seen listing state and price history.
- [ ] Unit tests in `internal/adapter/in/mcp/watch_test.go` and `watch_history_test.go` cover both tools and multi-user isolation.
