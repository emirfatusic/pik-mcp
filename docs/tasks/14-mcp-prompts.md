# Task 14: Built-in MCP Prompts

- **Status:** `todo`
- **Area:** MCP Protocol Capabilities
- **Parent:** [Missing Features](../missing-features.md#3-mcp-protocol-capabilities)

## Goal
Register reusable MCP Prompts (`server.AddPrompt`) so MCP clients (Claude Desktop, Claude Code, Codex, Cursor) can launch guided, multi-step PIK workflows in one click.

## Scope
1. **Prompt definitions (`internal/adapter/in/mcp/prompts.go`):**
   - `hunt_deals` (args: `category`, `location`, `budget_km`, `notes`) — guides the agent through category/location lookup → `find_deals` → `get_listings_batch` verification → `compare_listings`.
   - `audit_my_listings` (args: `state`) — runs `get_account_overview`, `list_my_listings`, and `suggest_listing_price` to flag stale or overpriced ads.
   - `draft_new_listing` (args: `item_description`, `location`) — guides category suggestion, attribute lookup, price suggestion, and `validate_listing_draft` before any write.
   - `setup_price_watch` (args: `query_description`, `min_discount`) — resolves IDs, validates filters, creates a watch via `watch_add`, and runs an initial baseline pass.
2. **Registration (`internal/adapter/in/mcp/server.go`):**
   - Wire `registerPrompts(server)` inside `NewServerWithOptions`.
3. **Documentation (`docs/mcp-server.md`):**
   - Document available MCP prompts and their arguments.

## Acceptance Criteria
- [ ] `prompts/list` returns all registered prompts with clear descriptions and typed arguments.
- [ ] `prompts/get` renders structured prompt messages referencing only real, registered tool names.
- [ ] Unit tests verify `prompts/list` and `prompts/get` over the MCP SDK client/server transport.
