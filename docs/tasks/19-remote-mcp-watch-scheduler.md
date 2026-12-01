# Task 19: Server-Side Background Watch Scheduler for Remote Multi-User MCP

- **Status:** `todo`
- **Area:** Platform & Operational Gaps
- **Parent:** [Missing Features](../missing-features.md#4-platform--operational-gaps)

## Goal
Add an optional server-side watch scheduler to `pik mcp --http --oauth` that periodically evaluates saved watches across isolated user directories (`~/.config/pik/users/<user-id>/`) and dispatches alerts.

## Scope
1. **Scheduler loop (`internal/adapter/in/mcp/watch_scheduler.go`):**
   - Add opt-in CLI flag `--watch-interval <duration>` (disabled by default) on `pik mcp`.
   - Iterate over user watch stores under `~/.config/pik/users/`, sharing the global rate-limited HTTP client and public search cache to stay within PIK rate limits.
   - Respect per-user watch `min_discount` and update each user's isolated watch state and price history.
2. **Alert delivery & safety:**
   - Deliver alerts via configured webhooks (reuse `internal/core/service/watch_alerts.go`) with SSRF protection (block loopback/private/link-local IPs unless explicitly allowed).
   - Integrate with MCP watch resource subscriptions (`internal/adapter/in/mcp/subscriptions.go`) when active MCP sessions are subscribed.

## Acceptance Criteria
- [ ] Disabled by default; enabled via `--watch-interval` (with a safe minimum interval).
- [ ] Per-user watch state and history remain strictly isolated; one user's error does not halt other users.
- [ ] Webhook delivery rejects private/loopback targets by default to prevent SSRF.
- [ ] Unit tests cover multi-user scheduling, error isolation, and SSRF guardrails.
