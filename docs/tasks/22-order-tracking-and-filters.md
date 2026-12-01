# Task 22: Order Shipment Tracking & Filters (`Narudžbe`)

- **Status:** `todo`
- **Area:** OLX.ba / PIK.ba Platform Features
- **Parent:** [Missing Features](../missing-features.md#1-olxba--pikba-platform-features)

## Goal
Enhance existing OLX Delivery (`Brza dostava`) order inspection by adding courier shipment tracking (`Prati pošiljku`) and active/finished/courier/payment filtering on `ListOrders`.

> **Note:** Buyer checkout and multi-seller shopping cart (`Korpa`) are intentionally out of scope—placing binding financial/delivery orders is safer in the OLX.ba UI.

## Scope
1. **Outbound Port & Adapter (`internal/core/port/pik.go`, `internal/adapter/out/pik/orders.go`):**
   - Add `TrackOrder(ctx, orderID)` to `PikOrdersGateway` to retrieve courier tracking milestones (`Prati pošiljku`).
   - Extend `ListOrders` to support filtering by state (`active` / `finished`), courier (`BH Post Express`, `A2B`, `Moja dostava`), payment method (`card`, `cod`), and search query.
2. **CLI & MCP Parity (`internal/adapter/in/cli/orders.go`, `internal/adapter/in/mcp/`):**
   - Add `pik orders track <id>` and `--state`, `--courier`, `--payment`, `--query` flags on `pik orders list`.
   - Add MCP tool `track_order` and matching filter parameters on `list_orders`.

## Acceptance Criteria
- [ ] `pik orders track <id>` and `track_order` return structured shipment status and courier milestone history.
- [ ] `pik orders list` and `list_orders` support filtering by active/finished state, courier, payment method, and search query.
- [ ] Unit tests cover tracking DTO decoding, filter query encoding, and CLI/MCP handlers.
