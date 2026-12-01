# Task 04: Seller & Buyer Reviews (*Dojmovi*)

- **Status:** `todo`
- **Area:** OLX.ba Platform Features
- **Parent:** [Missing Features](../missing-features.md#1-olxba--pikba-platform-features)

## Goal
Allow users and agents to inspect seller/buyer review history (*dojmovi*) and optionally submit feedback after completed transactions.

## Scope
1. **Port & domain (`internal/core/port/pik.go`, `internal/core/domain/`):**
   - Add `Review` / `ReviewSummary` domain types and an optional `PikReviewsGateway` port.
2. **Outbound adapter (`internal/adapter/out/pik/`):**
   - Fetch public user reviews (paginated, filterable by positive/neutral/negative if supported) and post a review via authenticated endpoint.
3. **CLI (`internal/adapter/in/cli/`):**
   - Add `pik seller <username> --reviews` or `pik reviews <username>` and `pik reviews create` with `--json` support.
4. **MCP (`internal/adapter/in/mcp/`):**
   - Add `list_user_reviews` (default read tool) and optionally `create_review` (`--enable-writes` + `confirm=true`).

## Acceptance Criteria
- [ ] `list_user_reviews` works unauthenticated for public profiles and respects response caching.
- [ ] Review creation (if supported by API) requires `--enable-writes`, `confirm=true`, and writes to `audit.jsonl`.
- [ ] Unit tests cover pagination, empty states, and error responses.
