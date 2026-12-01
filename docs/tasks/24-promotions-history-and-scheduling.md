# Task 24: Promotions History & Scheduling (`Promocije`)

- **Status:** `todo`
- **Area:** OLX.ba / PIK.ba Platform Features
- **Parent:** [Missing Features](../missing-features.md#1-olxba--pikba-platform-features)

## Goal
Extend sponsorship support beyond one-off `SponsorPrice` / `SponsorListing` calls by exposing active, scheduled, and finished promotions (`Promocije`) in the CLI and MCP server.

## Scope
1. **Domain & Outbound Port (`internal/core/domain/promotions.go`, `internal/core/port/pik.go`):**
   - Define `Promotion`, `PromotionsPage`, and `PikPromotionsGateway` (`ActivePromotions`, `ScheduledPromotions`, `FinishedPromotions`).
2. **PIK HTTP Adapter (`internal/adapter/out/pik/promotions.go`):**
   - Implement active promotions lookup, `GET /listings/sponsore/scheduled` (observed via `GET /api/listings/sponsore/scheduled`), and `GET /user/sponsores/finished?page=` (observed via `GET /api/user/sponsores/finished`).
3. **CLI & MCP Parity (`internal/adapter/in/cli/promotions.go`, `internal/adapter/in/mcp/`):**
   - Add `pik promotions list --state active|scheduled|finished` (with pagination and `--json`).
   - Add matching MCP tool (`list_promotions`).

## Acceptance Criteria
- [ ] `pik promotions list` and `list_promotions` return active, scheduled, and finished promotions with listing ID, tier, start/end timestamps, and credit cost.
- [ ] Pagination metadata is preserved for finished promotions.
- [ ] Unit tests cover all three promotion states and empty-state responses.
