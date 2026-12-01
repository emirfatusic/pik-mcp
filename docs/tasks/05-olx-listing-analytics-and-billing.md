# Task 05: Listing Analytics & Credit Transaction History

- **Status:** `todo`
- **Area:** OLX.ba Platform Features
- **Parent:** [Missing Features](../missing-features.md#1-olxba--pikba-platform-features)

## Goal
Expose per-listing engagement analytics (views, saves, contact reveals) and authenticated account credit/billing transaction history.

## Scope
1. **Port & domain (`internal/core/port/pik.go`, `internal/core/domain/`):**
   - Extend `PikAccountGateway` (or add `PikAnalyticsGateway`) with methods for listing stats and credit/invoice history.
2. **Outbound adapter (`internal/adapter/out/pik/`):**
   - Implement authenticated endpoints for listing stats and credit ledger entries.
3. **CLI (`internal/adapter/in/cli/`):**
   - Add `pik listings stats <id>` and `pik credits history` (or `pik me --transactions`) with `--json` and CSV export support.
4. **MCP (`internal/adapter/in/mcp/`):**
   - Add read-only authenticated tools `get_listing_stats` and `list_credit_transactions`.

## Acceptance Criteria
- [ ] Both tools are read-only, require authentication, and respect multi-user OAuth isolation.
- [ ] Output uses stable schema-v1 JSON fields with unformatted numeric values.
- [ ] Unit tests verify response mapping and auth error handling.
