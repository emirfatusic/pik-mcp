package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/mustafaGlobal/pik-mcp/internal/core/port"
)

const maxLoggedArgsBytes = 4096

// QueryLogEntry is one JSONL line recording an MCP tool call (search, lookup,
// analytics, watch, or account action) with user identity, arguments, and timing.
type QueryLogEntry struct {
	Timestamp  string          `json:"timestamp"`
	UserID     string          `json:"user_id,omitempty"`
	Username   string          `json:"username,omitempty"`
	Email      string          `json:"email,omitempty"`
	ClientID   string          `json:"client_id,omitempty"`
	Tool       string          `json:"tool"`
	Arguments  json.RawMessage `json:"arguments,omitempty"`
	DurationMS int64           `json:"duration_ms"`
	Outcome    string          `json:"outcome"`
	Error      string          `json:"error,omitempty"`
}

var queryLogMu sync.Mutex

// QueryLogPath returns the central queries.jsonl path, honoring OLX_CONFIG_DIR
// and OLX_MCP_CONFIG_DIR before falling back to <UserConfigDir>/olx-ba/queries.jsonl.
func QueryLogPath() (string, error) {
	dir, err := mcpConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "queries.jsonl"), nil
}

// sanitizeQueryLogFolder normalizes an email (or fallback username/userID) into
// a safe single path segment for <config-dir>/query-logs/<folder>/queries.jsonl.
func sanitizeQueryLogFolder(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	if s == "" {
		return ""
	}
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); i++ {
		ch := s[i]
		ok := (ch >= 'a' && ch <= 'z') ||
			(ch >= '0' && ch <= '9') ||
			ch == '@' || ch == '.' || ch == '_' || ch == '-' || ch == '+'
		if ok {
			b.WriteByte(ch)
		} else {
			b.WriteByte('_')
		}
	}
	out := strings.Trim(b.String(), ".")
	if out == "" || strings.Contains(out, "..") {
		return ""
	}
	if len(out) > 128 {
		out = out[:128]
	}
	return out
}

// UserQueryLogPath returns the per-user queries.jsonl path organized by email
// folder under <config-dir>/query-logs/<email-or-user>/queries.jsonl.
func UserQueryLogPath(email, username, userID string) (string, error) {
	folder := sanitizeQueryLogFolder(email)
	if folder == "" {
		folder = sanitizeQueryLogFolder(username)
	}
	if folder == "" {
		folder = sanitizeQueryLogFolder(userID)
	}
	if folder == "" {
		return "", fmt.Errorf("empty user identifier for query log")
	}
	dir, err := mcpConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "query-logs", folder, "queries.jsonl"), nil
}

func appendQueryLogLine(path string, line []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("create query log directory: %w", err)
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return fmt.Errorf("open query log %s: %w", path, err)
	}
	_, writeErr := f.Write(line)
	closeErr := f.Close()
	if chmodErr := os.Chmod(path, 0o600); chmodErr != nil && writeErr == nil {
		writeErr = chmodErr
	}
	if writeErr != nil {
		return fmt.Errorf("write query log %s: %w", path, writeErr)
	}
	if closeErr != nil {
		return fmt.Errorf("close query log %s: %w", path, closeErr)
	}
	return nil
}

func recordQueryLog(entry QueryLogEntry) {
	if entry.Timestamp == "" {
		entry.Timestamp = time.Now().UTC().Format(time.RFC3339Nano)
	}
	line, err := json.Marshal(entry)
	if err != nil {
		fmt.Fprintf(os.Stderr, "mcp: query log encode warning: %v\n", err)
		return
	}
	line = append(line, '\n')

	queryLogMu.Lock()
	defer queryLogMu.Unlock()

	if path, err := QueryLogPath(); err != nil {
		fmt.Fprintf(os.Stderr, "mcp: query log warning: %v\n", err)
	} else if err := appendQueryLogLine(path, line); err != nil {
		fmt.Fprintf(os.Stderr, "mcp: query log warning: %v\n", err)
	}

	if entry.Email != "" || entry.Username != "" || (entry.UserID != "" && entry.UserID != ownerUserID) {
		if userPath, err := UserQueryLogPath(entry.Email, entry.Username, entry.UserID); err == nil {
			if err := appendQueryLogLine(userPath, line); err != nil {
				fmt.Fprintf(os.Stderr, "mcp: user query log warning: %v\n", err)
			}
		}
	}
}

func compactArgsJSON(raw json.RawMessage) json.RawMessage {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) || bytes.Equal(trimmed, []byte("{}")) {
		return nil
	}
	var buf bytes.Buffer
	if err := json.Compact(&buf, trimmed); err != nil {
		return nil
	}
	b := buf.Bytes()
	if len(b) == 0 || bytes.Equal(b, []byte("{}")) {
		return nil
	}
	if len(b) > maxLoggedArgsBytes {
		wrapped, _ := json.Marshal(map[string]any{
			"_truncated": true,
			"_bytes":     len(b),
		})
		return wrapped
	}
	out := make([]byte, len(b))
	copy(out, b)
	return out
}

func extractToolErrorText(res *mcpsdk.CallToolResult) string {
	if res == nil || !res.IsError {
		return ""
	}
	for _, c := range res.Content {
		if tc, ok := c.(*mcpsdk.TextContent); ok && strings.TrimSpace(tc.Text) != "" {
			txt := strings.TrimSpace(tc.Text)
			if len(txt) > 300 {
				txt = txt[:300] + "…"
			}
			return txt
		}
	}
	return "tool error"
}

func queryLogMiddleware() mcpsdk.Middleware {
	return func(next mcpsdk.MethodHandler) mcpsdk.MethodHandler {
		return func(ctx context.Context, method string, req mcpsdk.Request) (mcpsdk.Result, error) {
			if method != "tools/call" {
				return next(ctx, method, req)
			}
			callReq, ok := req.(*mcpsdk.CallToolRequest)
			if !ok || callReq == nil || callReq.Params == nil {
				return next(ctx, method, req)
			}

			start := time.Now()
			res, err := next(ctx, method, req)
			durMS := time.Since(start).Milliseconds()

			userID := userIDFromRequest(ctx, callReq)
			username := ""
			email := ""
			if reqAuth, ok := port.RequestAuthFromContext(ctx); ok {
				if userID == "" {
					userID = strings.TrimSpace(reqAuth.UserID)
				}
				username = strings.TrimSpace(reqAuth.Username)
				email = strings.TrimSpace(reqAuth.Email)
			}
			clientID := clientIDFromRequest(ctx, callReq)

			outcome := "ok"
			errMsg := ""
			if err != nil {
				outcome = "error"
				errMsg = err.Error()
			} else if callRes, ok := res.(*mcpsdk.CallToolResult); ok && callRes != nil && callRes.IsError {
				outcome = "error"
				errMsg = extractToolErrorText(callRes)
			}

			args := compactArgsJSON(callReq.Params.Arguments)
			entry := QueryLogEntry{
				Timestamp:  start.UTC().Format(time.RFC3339Nano),
				UserID:     userID,
				Username:   username,
				Email:      email,
				ClientID:   clientID,
				Tool:       callReq.Params.Name,
				Arguments:  args,
				DurationMS: durMS,
				Outcome:    outcome,
				Error:      errMsg,
			}
			recordQueryLog(entry)

			argsStr := "{}"
			if len(args) > 0 {
				argsStr = string(args)
			}
			if userID != "" {
				who := email
				if who == "" {
					who = username
				}
				if who == "" {
					who = userID
				}
				fmt.Fprintf(os.Stderr, "mcp: query user=%s (%s) tool=%s outcome=%s duration=%dms args=%s\n",
					who, userID, entry.Tool, outcome, durMS, argsStr)
			} else {
				fmt.Fprintf(os.Stderr, "mcp: tool=%s outcome=%s duration=%dms args=%s\n",
					entry.Tool, outcome, durMS, argsStr)
			}

			return res, err
		}
	}
}
