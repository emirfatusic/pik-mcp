# Task 11: MCP Seller Catalog Sync Tool

- **Status:** `todo`
- **Area:** CLI vs. MCP Feature Parity
- **Parent:** [Missing Features](../missing-features.md#2-cli-vs-mcp-feature-parity)

## Goal
Expose `pik listings sync` (SKU-based inventory reconciliation) as an opt-in MCP write tool (`sync_listings_catalog`).

## Scope
1. **Core service (`internal/core/service/bulk.go`):**
   - Reuse the existing SKU diff/sync engine (`SyncCatalog`), allowing callers to pass structured catalog items directly (JSON array) in addition to file paths where appropriate.
2. **MCP tool (`internal/adapter/in/mcp/seller.go`):**
   - Register `sync_listings_catalog` behind `--enable-writes`.
   - Default to `dry_run=true` so agents can preview create/update/finish diffs first; require `confirm=true` when applying mutations (especially finishes or paid-category creates/publishes).
   - Enforce OAuth `read write` scope and append structured audit records to `audit.jsonl`.

## Acceptance Criteria
- [ ] Dry-run returns the exact create/update/finish/noop diff without mutating PIK.
- [ ] Applying changes supports `publish` and `stop_on_error` options and reports per-SKU outcomes.
- [ ] Unit tests verify diffing, dry-run default, paid-category confirmation guard, and audit logging.
