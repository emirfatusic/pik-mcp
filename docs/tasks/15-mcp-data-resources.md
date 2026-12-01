# Task 15: MCP Data Resources & Resource Templates (`pik://`)

- **Status:** `todo`
- **Area:** MCP Protocol Capabilities
- **Parent:** [Missing Features](../missing-features.md#3-mcp-protocol-capabilities)

## Goal
Expose browsable read-only MCP data resources and URI templates alongside the existing `ui://` gallery resources (`internal/adapter/in/mcp/ui.go`).

## Scope
1. **Static resources & templates (`internal/adapter/in/mcp/resources.go`):**
   - `pik://categories` — cached category tree JSON.
   - `pik://locations` — cached countries/cantons JSON.
   - `pik://watches` — current user's saved watches and unseen event counts (respecting per-user OAuth isolation).
   - `pik://me/overview` — authenticated account overview (returns auth error cleanly if unauthenticated).
   - Resource template `pik://listing/{id}` — hydrated listing detail JSON.
2. **Registration (`internal/adapter/in/mcp/server.go`):**
   - Register via `server.AddResource` / `server.AddResourceTemplate`.

## Acceptance Criteria
- [ ] `resources/list` and `resources/templates/list` expose the new URIs alongside `ui://pik/*`.
- [ ] `resources/read` returns valid `application/json` payloads and respects per-user `RequestAuth` isolation in OAuth mode.
- [ ] Unit tests cover static resources, URI template parsing, invalid IDs, and unauthenticated error handling.
