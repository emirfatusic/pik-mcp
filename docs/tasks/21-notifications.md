# Task 21: Account Notifications (`Obavještenja`)

- **Status:** `todo`
- **Area:** OLX.ba / PIK.ba Platform Features
- **Parent:** [Missing Features](../missing-features.md#1-olxba--pikba-platform-features)

## Goal
Expose OLX.ba account notifications (`Obavještenja`) across the gateway, CLI, and MCP server so users and agents can inspect incoming order, message, and listing alerts and clear read notifications.

## Scope
1. **Domain & Outbound Port (`internal/core/domain/notifications.go`, `internal/core/port/pik.go`):**
   - Define `Notification` and `NotificationsPage` types plus `PikNotificationsGateway` (`ListNotifications`, `DeleteNotification`, `ClearReadNotifications`).
2. **PIK HTTP Adapter (`internal/adapter/out/pik/notifications.go`):**
   - Implement `GET /notifications` (observed on web via `GET /api/notifications`) and the delete/clear-read mutation endpoints, respecting auth and XSRF/header conventions.
3. **CLI & MCP Parity (`internal/adapter/in/cli/notifications.go`, `internal/adapter/in/mcp/`):**
   - Add `pik notifications list`, `pik notifications delete <id>`, and `pik notifications clear-read` (with `--json`).
   - Add matching MCP tools (`list_notifications`, `delete_notification`, `clear_read_notifications`) with write confirmation/audit logging for mutations.

## Acceptance Criteria
- [ ] `pik notifications list` and `list_notifications` return structured notifications with unread status, timestamp, category, and target URL/ID.
- [ ] Deleting an individual notification and clearing read notifications work in both CLI and MCP.
- [ ] Unit tests cover gateway DTO decoding, CLI formatting, and MCP tool handlers.
