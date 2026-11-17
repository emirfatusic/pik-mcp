package mcp

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/mustafaGlobal/pik-mcp/internal/core/port"
)

const (
	defaultElicitTimeout = 5 * time.Minute
	olxAuthInputKey      = "olx_auth"
)

type elicitRequiredError struct {
	message string
}

func (e *elicitRequiredError) Error() string {
	return e.message
}

func elicitDisabled() bool {
	v := strings.TrimSpace(strings.ToLower(os.Getenv("OLX_NO_ELICIT")))
	return v == "1" || v == "true" || v == "yes"
}

func elicitTimeout() (time.Duration, bool) {
	raw := strings.TrimSpace(os.Getenv("OLX_ELICIT_TIMEOUT_MS"))
	if raw == "" {
		return defaultElicitTimeout, false
	}
	ms, err := strconv.Atoi(raw)
	if err != nil || ms <= 0 {
		return defaultElicitTimeout, false
	}
	return time.Duration(ms) * time.Millisecond, true
}

// elicitTimeoutMiddleware applies OLX_ELICIT_TIMEOUT_MS (or default 5m when no
// deadline is already present) to tools/call requests so legacy server-side
// elicitation round-trips cannot hang indefinitely.
func elicitTimeoutMiddleware() mcpsdk.Middleware {
	return func(next mcpsdk.MethodHandler) mcpsdk.MethodHandler {
		return func(ctx context.Context, method string, req mcpsdk.Request) (mcpsdk.Result, error) {
			if method == "tools/call" {
				d, explicit := elicitTimeout()
				if _, hasDeadline := ctx.Deadline(); !hasDeadline || explicit {
					var cancel context.CancelFunc
					ctx, cancel = context.WithTimeout(ctx, d)
					defer cancel()
				}
			}
			return next(ctx, method, req)
		}
	}
}

func clientSupportsElicitation(req *mcpsdk.CallToolRequest) bool {
	if req == nil || req.Session == nil {
		return false
	}
	initParams := req.Session.InitializeParams()
	if initParams == nil || initParams.Capabilities == nil {
		return false
	}
	return initParams.Capabilities.Elicitation != nil
}

// attachElicitor binds an MCP elicitation signal onto ctx when the client
// advertised elicitation support, OLX_NO_ELICIT is not set, and this invocation
// is not already a retry carrying InputResponses.
func attachElicitor(ctx context.Context, req *mcpsdk.CallToolRequest) context.Context {
	if req != nil && req.Params != nil && len(req.Params.InputResponses) > 0 {
		return ctx
	}
	if elicitDisabled() || !clientSupportsElicitation(req) {
		return ctx
	}
	return port.WithElicitor(ctx, func(_ context.Context, message string) (port.Credentials, error) {
		return port.Credentials{}, &elicitRequiredError{message: message}
	})
}

// handleElicitInputResponse processes an incoming SEP-2322 / multi-round-trip
// elicitation response if present on req, exchanging the credentials for a
// session token via ag.Login.
func handleElicitInputResponse(ctx context.Context, ag port.OlxAuthGateway, req *mcpsdk.CallToolRequest) error {
	if req == nil || req.Params == nil || len(req.Params.InputResponses) == 0 {
		return nil
	}
	raw, ok := req.Params.InputResponses[olxAuthInputKey]
	if !ok {
		return nil
	}
	res, ok := raw.(*mcpsdk.ElicitResult)
	if !ok || res == nil || res.Action != "accept" {
		return port.ErrElicitationDeclined
	}
	username, _ := res.Content["username"].(string)
	password, _ := res.Content["password"].(string)
	username = strings.TrimSpace(username)
	if username == "" || password == "" {
		return fmt.Errorf("%w: username and password are required", port.ErrElicitationDeclined)
	}
	_, err := ag.Login(ctx, username, password, "olx-ba-mcp")
	return err
}

// maybeElicitResult converts an elicitRequiredError into an MCP CallToolResult
// carrying InputRequests (compatible with both SEP-2322 clients and legacy
// pre-2026-07-28 clients via go-sdk's MultiRoundTrip middleware).
func maybeElicitResult(err error) (*mcpsdk.CallToolResult, bool) {
	var reqErr *elicitRequiredError
	if !errors.As(err, &reqErr) {
		return nil, false
	}
	return &mcpsdk.CallToolResult{
		InputRequests: mcpsdk.InputRequestMap{
			olxAuthInputKey: &mcpsdk.ElicitParams{
				Mode:    "form",
				Message: reqErr.message + " Credentials go directly to OLX.ba and only the session token is saved to auth.json.",
				RequestedSchema: map[string]any{
					"type": "object",
					"properties": map[string]any{
						"username": map[string]any{
							"type":        "string",
							"title":       "Username or email",
							"description": "Your OLX.ba username or email address",
							"minLength":   1,
						},
						"password": map[string]any{
							"type":        "string",
							"title":       "Password",
							"description": "Your OLX.ba password (never stored on disk)",
							"minLength":   1,
						},
					},
					"required": []string{"username", "password"},
				},
			},
		},
	}, true
}
