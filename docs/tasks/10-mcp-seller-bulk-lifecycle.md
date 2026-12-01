# Task 10: MCP Seller Bulk Lifecycle & Discount Tools

- **Status:** `todo`
- **Area:** CLI vs. MCP Feature Parity
- **Parent:** [Missing Features](../missing-features.md#2-cli-vs-mcp-feature-parity)

## Goal
Expose the remaining CLI bulk seller operations (`hide`, `unhide`, `finish`, `delete`, and `discount set`) as opt-in MCP write tools, achieving parity with `pik listings` bulk commands.

## Scope
1. **Core service (`internal/core/service/bulk.go`):**
   - Reuse existing bulk lifecycle and bulk discount helpers (no duplicated loop/error logic).
2. **MCP write tools (`internal/adapter/in/mcp/seller.go`):**
   - Add `bulk_lifecycle_listings` (action: `hide` | `unhide` | `finish` | `delete`) and `set_discounts_bulk` (or individual tools matching `refresh_listings_bulk` / `update_prices_bulk` naming).
   - Default to `dry_run=true`; require `confirm=true` for destructive (`delete`) and discount mutations.
   - Gate behind `--enable-writes`, OAuth `read write` scope, and record every call (including dry-runs and denials) to `audit.jsonl`.
3. **Documentation (`docs/mcp-server.md`):**
   - Update write tool count and catalog.

## Acceptance Criteria
- [ ] Tools default to `dry_run=true` and return a structured per-item plan before executing.
- [ ] `delete` and `discount` reject execution unless `dry_run=false` and `confirm=true`.
- [ ] Unit tests in `internal/adapter/in/mcp/seller_test.go` and `audit_test.go` verify dry-run, execution, scope gating, and audit logging.
