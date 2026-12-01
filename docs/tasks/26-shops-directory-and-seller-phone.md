# Task 26: PIK Shops Directory & Gated Seller Phone Reveal

- **Status:** `todo`
- **Area:** OLX.ba / PIK.ba Platform Features
- **Parent:** [Missing Features](../missing-features.md#1-olxba--pikba-platform-features)

## Goal
Add two high-value discovery utilities observed on OLX.ba: searching the verified PIK Shops directory (`PIK shopovi`) and revealing gated seller phone numbers (`Prikaži broj`) on listing details.

## Scope
1. **PIK Shops Directory (`https://olx.ba/shopovi`):**
   - Add `SearchShops` to `PikDiscoveryGateway` (filterable by keyword, category, canton/city, and page) so users can discover verified shops rather than only looking up a known shop by exact username.
   - Add `pik shops search` CLI command and `search_shops` MCP tool.
2. **Gated Seller Phone Reveal (`Prikaži broj`):**
   - Add `RevealListingPhone(ctx, listingID)` when a listing's phone number is gated behind an on-demand endpoint rather than embedded in `GET /listings/:id`.
   - Expose via `pik show <id> --phone` and `reveal_listing_phone` MCP tool.

## Acceptance Criteria
- [ ] `pik shops search` and `search_shops` return paginated PIK Shop summaries with verification badges, location, and listing count.
- [ ] `pik show <id> --phone` and `reveal_listing_phone` return the seller's phone number when available, or a clear message when phone display is disabled.
- [ ] Unit tests cover shop search, phone reveal, and empty/unavailable states.
