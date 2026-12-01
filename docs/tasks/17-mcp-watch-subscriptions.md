# Task 17: MCP Resource Subscriptions for Watch Updates

- **Status:** `todo`
- **Area:** MCP Protocol Capabilities
- **Parent:** [Missing Features](../missing-features.md#3-mcp-protocol-capabilities)

## Goal
Support MCP `resources/subscribe` and `notifications/resources/updated` on `pik://watches` (and `pik://watches/{name}`) so connected MCP clients receive push notifications when watches detect new or price-changed listings.

## Scope
1. **Prerequisite:** [Task 15: MCP Data Resources](15-mcp-data-resources.md) (`pik://watches` resource).
2. **Subscription tracking (`internal/adapter/in/mcp/`):**
   - Track subscribed sessions per user and resource URI.
   - Emit `notifications/resources/updated` whenever `watch_run` (or the background watch scheduler in [Task 19](19-remote-mcp-watch-scheduler.md)) records new unseen events for that user/watch.
3. **Cleanup:**
   - Unsubscribe cleanly on `resources/unsubscribe` or session close.

## Acceptance Criteria
- [ ] Clients can subscribe/unsubscribe to `pik://watches` without error.
- [ ] New watch events trigger `notifications/resources/updated` only for the owning user's subscribed sessions.
- [ ] Unit tests verify subscribe, event emission, multi-user isolation, and unsubscribe cleanup.
