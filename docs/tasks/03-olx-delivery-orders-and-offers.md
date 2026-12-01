# Task 03: Orders, Offers & OLX Delivery (*Brza dostava*)

- **Status:** `todo`
- **Area:** OLX.ba Platform Features
- **Parent:** [Missing Features](../missing-features.md#1-olxba--pikba-platform-features)

## Goal
Support viewing and managing OLX Delivery (*Brza dostava*) orders, shipping status/labels, and buyer/seller offers.

## Scope
1. **Port & domain (`internal/core/port/pik.go`, `internal/core/domain/`):**
   - Define order, shipment, and offer domain models and an optional `PikOrdersGateway` port.
2. **Outbound adapter (`internal/adapter/out/pik/`):**
   - Implement endpoints for listing incoming/outgoing orders, inspecting order details/tracking, and accepting/declining/updating orders or offers.
3. **CLI (`internal/adapter/in/cli/`):**
   - Add `pik orders list|show|accept|cancel` (and offers if exposed separately) with `--json` and confirmation flags (`--yes`) on state-changing actions.
4. **MCP (`internal/adapter/in/mcp/`):**
   - Read tools enabled by default; order/offer mutations gated behind `--enable-writes`, explicit `confirm=true`, and audit logging.

## Acceptance Criteria
- [ ] Order list and detail views render cleanly in both human tables and `--json`.
- [ ] State-changing order/offer actions require explicit confirmation (`--yes` / `confirm=true`) and record audit events.
- [ ] Unit tests cover read, accept/cancel, and validation/auth error paths.
