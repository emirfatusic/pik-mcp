# Task 23: Price Offers & Negotiation (`Ponude`)

- **Status:** `todo`
- **Area:** OLX.ba / PIK.ba Platform Features
- **Parent:** [Missing Features](../missing-features.md#1-olxba--pikba-platform-features)

## Goal
Support OLX.ba's native price offer workflow (`Ponude`) so buyers can submit offers on listings and sellers/buyers can inspect, accept, decline, or counter offers directly from the CLI and MCP server.

## Scope
1. **Domain & Outbound Port (`internal/core/domain/offers.go`, `internal/core/port/pik.go`):**
   - Define `PriceOffer`, `CreateOfferInput`, and `PikOffersGateway` (`ListOffers`, `SendOffer`, `AcceptOffer`, `DeclineOffer`).
2. **PIK HTTP Adapter (`internal/adapter/out/pik/offers.go`):**
   - Map OLX.ba's offer creation and offer response endpoints (linked to listing ID / conversation ID) and parse offer state transitions.
3. **CLI & MCP Parity (`internal/adapter/in/cli/offers.go`, `internal/adapter/in/mcp/`):**
   - Add `pik offers list`, `pik offers send <listing-id> --price <amount>`, `pik offers accept <offer-id>`, and `pik offers decline <offer-id>`.
   - Add matching MCP tools (`list_offers`, `send_offer`, `accept_offer`, `decline_offer`) with audit logging and explicit confirmation for binding actions.

## Acceptance Criteria
- [ ] Offers can be listed, sent, accepted, and declined via both CLI and MCP.
- [ ] Validation rejects non-positive prices and clearly surfaces OLX API errors when offers are disabled on a listing.
- [ ] Unit tests cover domain validation, adapter HTTP payloads, and CLI/MCP handlers.
