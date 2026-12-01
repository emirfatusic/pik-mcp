# Task 01: OLX.ba Direct Messaging & Public Q&A

- **Status:** `todo`
- **Area:** OLX.ba Platform Features
- **Parent:** [Missing Features](../missing-features.md#1-olxba--pikba-platform-features)

## Goal
Add read and write support for OLX.ba direct messages (buyer–seller conversations) and public listing questions & answers (`pitanja`) across the gateway, CLI, and MCP server.

## Scope
1. **API discovery & port definition:**
   - Verify OLX.ba API endpoints for conversations/messages and listing questions (`pitanja`).
   - Add an optional outbound port (e.g., `PikMessagingGateway` / `PikQAGateway`) in `internal/core/port/pik.go` and domain types in `internal/core/domain/`.
2. **Outbound HTTP adapter (`internal/adapter/out/pik/`):**
   - Implement list conversations, read thread, send message, list listing questions, and post question/reply using `doAuthed`.
3. **CLI commands (`internal/adapter/in/cli/`):**
   - Add `pik messages` (list/read/send) and `pik questions` (list/ask/reply) with `--json` / `--jsonl` output.
4. **MCP tools (`internal/adapter/in/mcp/`):**
   - Read tools enabled by default (when authenticated); send/reply tools gated behind `--enable-writes`, OAuth `read write` scope, and audit logging.

## Acceptance Criteria
- [ ] Unit tests with `httptest.Server` cover all messaging and Q&A endpoints, including 401/422/429 handling.
- [ ] Write operations (sending messages, posting replies) require `--enable-writes` in MCP and emit audit log entries in `audit.jsonl`.
- [ ] CLI supports `--json` output and respects `--profile`.
