package olx

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"

	"github.com/mustafaGlobal/pik-mcp/internal/core/domain"
	"github.com/mustafaGlobal/pik-mcp/internal/core/port"
)

const defaultDeviceName = "pik-mcp"

type storedAuth struct {
	Token    string    `json:"token"`
	Username string    `json:"username,omitempty"`
	SavedAt  time.Time `json:"saved_at"`
}

type resolvedCreds struct {
	source      domain.AuthSource
	bearer      string
	clientID    string
	clientToken string
	username    string
	savedAt     *time.Time
}

func (r resolvedCreds) isEmpty() bool {
	return r.bearer == "" && (r.clientID == "" || r.clientToken == "")
}

func (r resolvedCreds) applyHeaders(req *http.Request) {
	if r.bearer != "" {
		req.Header.Set("Authorization", "Bearer "+r.bearer)
		return
	}
	if r.clientID != "" && r.clientToken != "" {
		req.Header.Set("OLX-CLIENT-ID", r.clientID)
		req.Header.Set("OLX-CLIENT-TOKEN", r.clientToken)
	}
}

type authState struct {
	mu          sync.RWMutex
	memToken    string
	memSource   domain.AuthSource
	memUsername string
	memSavedAt  *time.Time
	sf          singleflight.Group
}

func newAuthState() *authState {
	return &authState{memSource: domain.AuthSourceNone}
}

func authFilePath() (string, error) {
	if dir := strings.TrimSpace(os.Getenv("OLX_CONFIG_DIR")); dir != "" {
		return filepath.Join(dir, "auth.json"), nil
	}
	if dir := strings.TrimSpace(os.Getenv("OLX_MCP_CONFIG_DIR")); dir != "" {
		return filepath.Join(dir, "auth.json"), nil
	}
	base, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("resolve config directory: %w", err)
	}
	return filepath.Join(base, "olx-ba", "auth.json"), nil
}

func readAuthFile(path string) (storedAuth, bool, error) {
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return storedAuth{}, false, nil
	}
	if err != nil {
		return storedAuth{}, false, fmt.Errorf("read auth file %s: %w", path, err)
	}
	var a storedAuth
	if err := json.Unmarshal(raw, &a); err != nil {
		return storedAuth{}, false, fmt.Errorf("parse auth file %s: %w", path, err)
	}
	a.Token = strings.TrimSpace(a.Token)
	if a.Token == "" {
		return storedAuth{}, false, nil
	}
	return a, true, nil
}

func writeAuthFile(path string, a storedAuth) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create auth directory %s: %w", dir, err)
	}
	raw, err := json.MarshalIndent(a, "", "  ")
	if err != nil {
		return fmt.Errorf("encode auth file: %w", err)
	}
	raw = append(raw, '\n')

	tmp, err := os.CreateTemp(dir, ".auth-*.tmp")
	if err != nil {
		return fmt.Errorf("create temp auth file: %w", err)
	}
	tmpName := tmp.Name()
	cleanup := func() { _ = os.Remove(tmpName) }

	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		cleanup()
		return fmt.Errorf("chmod temp auth file: %w", err)
	}
	if _, err := tmp.Write(raw); err != nil {
		_ = tmp.Close()
		cleanup()
		return fmt.Errorf("write temp auth file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		cleanup()
		return fmt.Errorf("close temp auth file: %w", err)
	}
	if err := os.Rename(tmpName, path); err != nil {
		cleanup()
		return fmt.Errorf("replace auth file %s: %w", path, err)
	}
	if err := os.Chmod(path, 0o600); err != nil {
		return fmt.Errorf("chmod auth file %s: %w", path, err)
	}
	return nil
}

func removeAuthFile(path string) error {
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("remove auth file %s: %w", path, err)
	}
	return nil
}

func (s *authState) setMemory(token string, source domain.AuthSource, username string, savedAt *time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.memToken = token
	s.memSource = source
	s.memUsername = username
	s.memSavedAt = savedAt
}

func (s *authState) snapshot() (token string, source domain.AuthSource, username string, savedAt *time.Time) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.memToken, s.memSource, s.memUsername, s.memSavedAt
}

func (s *authState) clear() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.memToken = ""
	s.memSource = domain.AuthSourceNone
	s.memUsername = ""
	s.memSavedAt = nil
}

// Login implements port.OlxAuthGateway.
func (c *Client) Login(ctx context.Context, username, password, deviceName string) (domain.AuthStatus, error) {
	username = strings.TrimSpace(username)
	if username == "" {
		return domain.AuthStatus{}, fmt.Errorf("username is required")
	}
	if password == "" {
		return domain.AuthStatus{}, fmt.Errorf("password is required")
	}
	if strings.TrimSpace(deviceName) == "" {
		deviceName = defaultDeviceName
	}

	res, err := c.exchangeCredentials(ctx, username, password, deviceName)
	if err != nil {
		return domain.AuthStatus{}, err
	}

	resolvedUser := username
	var profile *domain.UserProfile
	if res.User != nil {
		p := res.User.toDomain()
		profile = &p
		if strings.TrimSpace(p.Username) != "" {
			resolvedUser = p.Username
		}
	}

	now := time.Now().UTC()
	path, err := authFilePath()
	if err != nil {
		return domain.AuthStatus{}, err
	}
	if err := writeAuthFile(path, storedAuth{
		Token:    res.Token,
		Username: resolvedUser,
		SavedAt:  now,
	}); err != nil {
		return domain.AuthStatus{}, err
	}
	c.auth.setMemory(res.Token, domain.AuthSourceMemory, resolvedUser, &now)

	return domain.AuthStatus{
		Authenticated: true,
		Source:        domain.AuthSourceMemory,
		Username:      resolvedUser,
		ConfigPath:    path,
		SavedAt:       &now,
		Profile:       profile,
	}, nil
}

// Logout implements port.OlxAuthGateway.
func (c *Client) Logout(ctx context.Context) error {
	_ = ctx
	c.auth.clear()
	path, err := authFilePath()
	if err != nil {
		return err
	}
	return removeAuthFile(path)
}

// AuthStatus implements port.OlxAuthGateway.
func (c *Client) AuthStatus(ctx context.Context, verify bool) (domain.AuthStatus, error) {
	path, pathErr := authFilePath()
	status := domain.AuthStatus{
		Source:     domain.AuthSourceNone,
		ConfigPath: path,
	}

	creds, err := c.inspectCreds(path, pathErr)
	if err != nil {
		status.Error = err.Error()
		return status, err
	}
	status.Source = creds.source
	status.Username = creds.username
	status.SavedAt = creds.savedAt

	if creds.source == domain.AuthSourceNone {
		return status, nil
	}
	if !verify {
		status.Authenticated = true
		return status, nil
	}

	// Verify live against GET /me without interactive elicitation.
	profile, err := c.meWithOptions(ctx, false)
	if err != nil {
		status.Error = err.Error()
		return status, err
	}
	status.Authenticated = true
	status.Profile = &profile
	if profile.Username != "" {
		status.Username = profile.Username
	}
	// Refresh source snapshot in case AuthSourceEnvCreds exchanged a token.
	_, src, uname, savedAt := c.auth.snapshot()
	if src != domain.AuthSourceNone {
		status.Source = src
		if uname != "" && status.Username == "" {
			status.Username = uname
		}
		if savedAt != nil {
			status.SavedAt = savedAt
		}
	}
	return status, nil
}

// Me implements port.OlxAuthGateway.
func (c *Client) Me(ctx context.Context) (domain.UserProfile, error) {
	return c.meWithOptions(ctx, true)
}

func (c *Client) meWithOptions(ctx context.Context, allowElicit bool) (domain.UserProfile, error) {
	body, err := c.doAuthed(ctx, http.MethodGet, c.baseURL()+"/me", nil, true, allowElicit)
	if err != nil {
		return domain.UserProfile{}, err
	}
	return decodeUserProfile(body)
}

// inspectCreds reports the highest-precedence configured credential without
// performing network calls or elicitation.
func (c *Client) inspectCreds(path string, pathErr error) (resolvedCreds, error) {
	memTok, memSrc, memUser, memSaved := c.auth.snapshot()
	if memTok != "" && (memSrc == domain.AuthSourceMemory || memSrc == domain.AuthSourceEnvCreds) {
		return resolvedCreds{
			source:   memSrc,
			bearer:   memTok,
			username: memUser,
			savedAt:  memSaved,
		}, nil
	}

	if tok := strings.TrimSpace(os.Getenv("OLX_TOKEN")); tok != "" {
		return resolvedCreds{source: domain.AuthSourceEnvToken, bearer: tok}, nil
	}

	if pathErr == nil && path != "" {
		if a, ok, err := readAuthFile(path); err != nil {
			return resolvedCreds{}, err
		} else if ok {
			saved := a.SavedAt
			return resolvedCreds{
				source:   domain.AuthSourceFile,
				bearer:   a.Token,
				username: a.Username,
				savedAt:  &saved,
			}, nil
		}
	}

	if u, p := strings.TrimSpace(os.Getenv("OLX_USERNAME")), os.Getenv("OLX_PASSWORD"); u != "" && p != "" {
		return resolvedCreds{source: domain.AuthSourceEnvCreds, username: u}, nil
	}

	if id, tok := strings.TrimSpace(os.Getenv("OLX_CLIENT_ID")), strings.TrimSpace(os.Getenv("OLX_CLIENT_TOKEN")); id != "" && tok != "" {
		return resolvedCreds{source: domain.AuthSourceLegacy, clientID: id, clientToken: tok}, nil
	}

	return resolvedCreds{source: domain.AuthSourceNone}, nil
}

// resolveCreds resolves credentials according to the strict precedence order:
// 1. In-memory token (runtime login / env login)
// 2. OLX_TOKEN env var
// 3. auth.json on disk (re-read lazily while no runtime token is held)
// 4. OLX_USERNAME + OLX_PASSWORD env vars -> single-flight POST /auth/login (in-memory only)
// 5. Legacy OLX_CLIENT_ID + OLX_CLIENT_TOKEN env headers
// 6. MCP elicitation (when allowElicit is true and ctx has an ElicitorFunc)
func (c *Client) resolveCreds(ctx context.Context, allowEnvLogin, allowElicit bool) (resolvedCreds, error) {
	memTok, memSrc, memUser, memSaved := c.auth.snapshot()
	if memTok != "" && (memSrc == domain.AuthSourceMemory || memSrc == domain.AuthSourceEnvCreds) {
		return resolvedCreds{
			source:   memSrc,
			bearer:   memTok,
			username: memUser,
			savedAt:  memSaved,
		}, nil
	}

	if tok := strings.TrimSpace(os.Getenv("OLX_TOKEN")); tok != "" {
		return resolvedCreds{source: domain.AuthSourceEnvToken, bearer: tok}, nil
	}

	path, pathErr := authFilePath()
	if pathErr == nil && path != "" {
		a, ok, err := readAuthFile(path)
		if err != nil {
			return resolvedCreds{}, err
		}
		if ok {
			saved := a.SavedAt
			c.auth.setMemory(a.Token, domain.AuthSourceFile, a.Username, &saved)
			return resolvedCreds{
				source:   domain.AuthSourceFile,
				bearer:   a.Token,
				username: a.Username,
				savedAt:  &saved,
			}, nil
		}
		// auth.json was removed externally (e.g. `pik logout` in another terminal).
		if memSrc == domain.AuthSourceFile {
			c.auth.clear()
		}
	}

	if allowEnvLogin {
		if u, p := strings.TrimSpace(os.Getenv("OLX_USERNAME")), os.Getenv("OLX_PASSWORD"); u != "" && p != "" {
			return c.singleFlightEnvLogin(ctx, u, p)
		}
	}

	if id, tok := strings.TrimSpace(os.Getenv("OLX_CLIENT_ID")), strings.TrimSpace(os.Getenv("OLX_CLIENT_TOKEN")); id != "" && tok != "" {
		return resolvedCreds{source: domain.AuthSourceLegacy, clientID: id, clientToken: tok}, nil
	}

	if allowElicit {
		if elicit, ok := port.ElicitorFromContext(ctx); ok {
			return c.singleFlightElicitLogin(ctx, elicit)
		}
	}

	return resolvedCreds{source: domain.AuthSourceNone}, &port.APIError{
		Status:  http.StatusUnauthorized,
		Message: "not logged in; run `pik login` (no MCP restart required) or set OLX_TOKEN / OLX_USERNAME + OLX_PASSWORD",
		Err:     port.ErrUnauthorized,
	}
}

func (c *Client) singleFlightEnvLogin(ctx context.Context, username, password string) (resolvedCreds, error) {
	v, err, _ := c.auth.sf.Do("login:env", func() (any, error) {
		// Another caller may have completed env login right before we entered.
		if tok, src, uname, saved := c.auth.snapshot(); tok != "" && src == domain.AuthSourceEnvCreds {
			return resolvedCreds{source: src, bearer: tok, username: uname, savedAt: saved}, nil
		}
		res, err := c.exchangeCredentials(ctx, username, password, defaultDeviceName)
		if err != nil {
			return resolvedCreds{}, err
		}
		resolvedUser := username
		if res.User != nil && strings.TrimSpace(res.User.Username) != "" {
			resolvedUser = res.User.Username
		}
		// Env-var login stays strictly in memory and never overwrites auth.json.
		c.auth.setMemory(res.Token, domain.AuthSourceEnvCreds, resolvedUser, nil)
		return resolvedCreds{
			source:   domain.AuthSourceEnvCreds,
			bearer:   res.Token,
			username: resolvedUser,
		}, nil
	})
	if err != nil {
		return resolvedCreds{}, err
	}
	return v.(resolvedCreds), nil
}

func (c *Client) singleFlightElicitLogin(ctx context.Context, elicit port.ElicitorFunc) (resolvedCreds, error) {
	v, err, _ := c.auth.sf.Do("login:elicit", func() (any, error) {
		// Re-check disk/memory in case a parallel caller or another terminal logged in.
		if tok, src, uname, saved := c.auth.snapshot(); tok != "" && (src == domain.AuthSourceMemory || src == domain.AuthSourceEnvCreds) {
			return resolvedCreds{source: src, bearer: tok, username: uname, savedAt: saved}, nil
		}
		creds, err := elicit(ctx, "Sign in to OLX.ba to access your account.")
		if err != nil {
			return resolvedCreds{}, err
		}
		res, err := c.exchangeCredentials(ctx, strings.TrimSpace(creds.Username), creds.Password, defaultDeviceName)
		if err != nil {
			return resolvedCreds{}, err
		}
		resolvedUser := strings.TrimSpace(creds.Username)
		if res.User != nil && strings.TrimSpace(res.User.Username) != "" {
			resolvedUser = res.User.Username
		}
		now := time.Now().UTC()
		path, pathErr := authFilePath()
		if pathErr == nil && path != "" {
			if err := writeAuthFile(path, storedAuth{
				Token:    res.Token,
				Username: resolvedUser,
				SavedAt:  now,
			}); err != nil {
				return resolvedCreds{}, err
			}
		}
		c.auth.setMemory(res.Token, domain.AuthSourceMemory, resolvedUser, &now)
		return resolvedCreds{
			source:   domain.AuthSourceMemory,
			bearer:   res.Token,
			username: resolvedUser,
			savedAt:  &now,
		}, nil
	})
	if err != nil {
		return resolvedCreds{}, err
	}
	return v.(resolvedCreds), nil
}

// renewOn401 attempts at most one credential renewal after an HTTP 401:
// 1. Reuse a newer in-memory token updated by a parallel request.
// 2. Re-read auth.json in case `pik login` ran in another terminal.
// 3. Re-authenticate via single-flight env login or MCP elicitation.
// Rejected tokens are intentionally preserved on failure so subsequent calls
// do not misreport "not logged in".
func (c *Client) renewOn401(ctx context.Context, sent resolvedCreds, allowElicit bool) (resolvedCreds, bool, error) {
	// 1. Parallel request already rotated the in-memory token.
	memTok, memSrc, memUser, memSaved := c.auth.snapshot()
	if memTok != "" && sent.bearer != "" && memTok != sent.bearer {
		return resolvedCreds{source: memSrc, bearer: memTok, username: memUser, savedAt: memSaved}, true, nil
	}

	// 2. Re-read auth.json if running from auth.json or runtime login (not env override).
	if sent.source == domain.AuthSourceFile || sent.source == domain.AuthSourceMemory {
		if path, err := authFilePath(); err == nil && path != "" {
			if a, ok, err := readAuthFile(path); err == nil && ok && a.Token != sent.bearer {
				saved := a.SavedAt
				c.auth.setMemory(a.Token, domain.AuthSourceFile, a.Username, &saved)
				return resolvedCreds{
					source:   domain.AuthSourceFile,
					bearer:   a.Token,
					username: a.Username,
					savedAt:  &saved,
				}, true, nil
			}
		}
	}

	// 3. Re-authenticate via single-flight env credentials or MCP elicitation.
	if u, p := strings.TrimSpace(os.Getenv("OLX_USERNAME")), os.Getenv("OLX_PASSWORD"); u != "" && p != "" && sent.source != domain.AuthSourceEnvToken {
		v, err, _ := c.auth.sf.Do("renew:env", func() (any, error) {
			if curTok, curSrc, curUser, curSaved := c.auth.snapshot(); curTok != "" && curTok != sent.bearer {
				return resolvedCreds{source: curSrc, bearer: curTok, username: curUser, savedAt: curSaved}, nil
			}
			res, err := c.exchangeCredentials(ctx, u, p, defaultDeviceName)
			if err != nil {
				return resolvedCreds{}, err
			}
			resolvedUser := u
			if res.User != nil && strings.TrimSpace(res.User.Username) != "" {
				resolvedUser = res.User.Username
			}
			c.auth.setMemory(res.Token, domain.AuthSourceEnvCreds, resolvedUser, nil)
			return resolvedCreds{source: domain.AuthSourceEnvCreds, bearer: res.Token, username: resolvedUser}, nil
		})
		if err != nil {
			return resolvedCreds{}, false, err
		}
		return v.(resolvedCreds), true, nil
	}

	if allowElicit && sent.source != domain.AuthSourceEnvToken && sent.source != domain.AuthSourceLegacy {
		if elicit, ok := port.ElicitorFromContext(ctx); ok {
			v, err, _ := c.auth.sf.Do("renew:elicit", func() (any, error) {
				if curTok, curSrc, curUser, curSaved := c.auth.snapshot(); curTok != "" && curTok != sent.bearer {
					return resolvedCreds{source: curSrc, bearer: curTok, username: curUser, savedAt: curSaved}, nil
				}
				creds, err := elicit(ctx, "Your OLX.ba session expired or was rejected. Please sign in again.")
				if err != nil {
					return resolvedCreds{}, err
				}
				res, err := c.exchangeCredentials(ctx, strings.TrimSpace(creds.Username), creds.Password, defaultDeviceName)
				if err != nil {
					return resolvedCreds{}, err
				}
				resolvedUser := strings.TrimSpace(creds.Username)
				if res.User != nil && strings.TrimSpace(res.User.Username) != "" {
					resolvedUser = res.User.Username
				}
				now := time.Now().UTC()
				if path, pathErr := authFilePath(); pathErr == nil && path != "" {
					if err := writeAuthFile(path, storedAuth{
						Token:    res.Token,
						Username: resolvedUser,
						SavedAt:  now,
					}); err != nil {
						return resolvedCreds{}, err
					}
				}
				c.auth.setMemory(res.Token, domain.AuthSourceMemory, resolvedUser, &now)
				return resolvedCreds{source: domain.AuthSourceMemory, bearer: res.Token, username: resolvedUser, savedAt: &now}, nil
			})
			if err != nil {
				return resolvedCreds{}, false, err
			}
			return v.(resolvedCreds), true, nil
		}
	}

	return resolvedCreds{}, false, nil
}

func (c *Client) exchangeCredentials(ctx context.Context, username, password, deviceName string) (loginResponse, error) {
	payload, err := json.Marshal(loginRequest{
		Username:   username,
		Password:   password,
		DeviceName: deviceName,
	})
	if err != nil {
		return loginResponse{}, fmt.Errorf("encode login request: %w", err)
	}

	endpoint := c.baseURL() + "/auth/login"
	body, err := c.doWithRetries(ctx, http.MethodPost, endpoint, payload, resolvedCreds{})
	if err != nil {
		return loginResponse{}, err
	}

	var resp loginResponse
	if err := json.Unmarshal(body, &resp); err != nil {
		return loginResponse{}, fmt.Errorf("decode login response: %w", err)
	}
	if strings.TrimSpace(resp.Token) == "" {
		resp.Token = strings.TrimSpace(resp.AccessToken)
	}
	if resp.Token == "" {
		return loginResponse{}, fmt.Errorf("OLX login response did not include a token")
	}
	return resp, nil
}

// extractErrorSnippet parses a bounded JSON message or falls back to trimmed raw text.
func extractErrorSnippet(body []byte) string {
	const maxLen = 512
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) == 0 {
		return ""
	}
	var obj struct {
		Message string `json:"message"`
		Error   string `json:"error"`
	}
	if json.Unmarshal(trimmed, &obj) == nil {
		msg := strings.TrimSpace(obj.Message)
		if msg == "" {
			msg = strings.TrimSpace(obj.Error)
		}
		if msg != "" {
			if len(msg) > maxLen {
				return msg[:maxLen] + "…"
			}
			return msg
		}
	}
	s := strings.Join(strings.Fields(string(trimmed)), " ")
	if len(s) > maxLen {
		return s[:maxLen] + "…"
	}
	return s
}

func readBoundedSnippet(r io.Reader) string {
	data, err := io.ReadAll(io.LimitReader(r, 4096))
	if err != nil {
		return ""
	}
	return extractErrorSnippet(data)
}
