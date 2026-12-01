# Task 12: MCP Quota-Aware Auto-Refresh Tool

- **Status:** `todo`
- **Area:** CLI vs. MCP Feature Parity
- **Parent:** [Missing Features](../missing-features.md#2-cli-vs-mcp-feature-parity)

## Goal
Expose `pik listings auto-refresh` (single-pass, strictly free-quota bumping) as an opt-in MCP write tool (`auto_refresh_listings`).

## Scope
1. **Core service (`internal/core/service/autorefresh.go`):**
   - Reuse the existing quota-aware single-pass selection and execution logic (`min_age`, `reserve_free`, `max_refreshes`, category/ID filters).
2. **MCP tool (`internal/adapter/in/mcp/seller.go`):**
   - Register `auto_refresh_listings` under `--enable-writes`.
   - Default to `dry_run=true`; never spend paid credits (strictly bounded by `free_remaining - reserve_free`).
   - Enforce OAuth `read write` scope and log to `audit.jsonl`.

## Acceptance Criteria
- [ ] Dry-run reports eligible listings, free quota remaining, and planned refreshes without calling `PUT /listings/:id/refresh`.
- [ ] Execution never exceeds free refresh quota even if more listings are eligible.
- [ ] Unit tests cover quota exhaustion, `reserve_free`, `min_age`, and audit log output.
