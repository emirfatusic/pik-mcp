# Task 25: Extended Messaging Filters & Saved Conversations (`Poruke`)

- **Status:** `todo`
- **Area:** OLX.ba / PIK.ba Platform Features
- **Parent:** [Missing Features](../missing-features.md#1-olxba--pikba-platform-features)

## Goal
Extend `pik-mcp`'s direct messaging support with the high-value inbox views and actions users actually rely on daily: filtering unread conversations, viewing the Q&A inbox (`Pitanja`), and saving/unsaving conversations (`Spasi razgovor`).

> **Note:** Conversation tag/label management (`Oznake`) is intentionally out of scope as a UI-only organizational feature.

## Scope
1. **Outbound Port & Adapter (`internal/core/port/pik.go`, `internal/adapter/out/pik/messaging.go`):**
   - Extend `ListConversations` filter modes to support `unread` (`mode=unread`) and `questions` (`mode=questions` — Q&A inbox).
   - Add `SaveConversation` (`Spasi razgovor`) and `UnsaveConversation`.
2. **CLI & MCP Parity (`internal/adapter/in/cli/messaging.go`, `internal/adapter/in/mcp/`):**
   - Add `--filter unread|questions` to `pik messages list` and `list_conversations`.
   - Add `pik messages save <id>` / `pik messages unsave <id>` and matching MCP tools (`save_conversation`, `unsave_conversation`).

## Acceptance Criteria
- [ ] `pik messages list` and `list_conversations` support `inbox`, `saved`, `unread`, and `questions` modes.
- [ ] Conversations can be saved and unsaved from both CLI and MCP.
- [ ] Unit tests cover the new filter modes, query parameters, and response decoding.
