package mcp

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	oauth2 "github.com/go-oauth2/oauth2/v4"
	oauth2errors "github.com/go-oauth2/oauth2/v4/errors"
	"github.com/go-oauth2/oauth2/v4/manage"
	"github.com/go-oauth2/oauth2/v4/models"
	oauthserver "github.com/go-oauth2/oauth2/v4/server"
	"github.com/go-oauth2/oauth2/v4/store"
	"github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/oauthex"

	"github.com/mustafaGlobal/pik-mcp/internal/core/port"
)

const (
	oauthAccessTokenExp  = 24 * time.Hour
	oauthRefreshTokenExp = 30 * 24 * time.Hour
	oauthCodeExp         = 10 * time.Minute

	// maxRegisteredClients caps dynamic client registrations so an
	// unauthenticated caller cannot grow clients.json without bound.
	maxRegisteredClients = 256
	maxRedirectURIs      = 16
)

// oauthServer is an embedded OAuth 2.0 authorization server (authorization
// code + PKCE, public clients via dynamic registration) fronting the MCP
// endpoint. Every user signs in with their own OLX.ba account on the consent
// page, their OAuth grant is bound to their OLX.ba user ID, and all MCP
// requests strictly require that user's OLX.ba session (no anonymous fallback).
type oauthServer struct {
	srv          *oauthserver.Server
	issuer       string
	gateToken    string
	bearerToken  string
	clients      *fileClientStore
	enableWrites bool
	exchanger    port.OlxCredentialExchanger
	users        *userAuthStore
}

type oauthOptions struct {
	EnableWrites bool
	Exchanger    port.OlxCredentialExchanger
}

func newOAuthServerWithConfig(issuer, gateToken, dataDir string, opts oauthOptions) (*oauthServer, error) {
	if opts.Exchanger == nil {
		return nil, errors.New("OAuth requires an OLX credential exchanger")
	}
	mgr := manage.NewDefaultManager()
	mgr.SetAuthorizeCodeExp(oauthCodeExp)
	mgr.SetAuthorizeCodeTokenCfg(&manage.Config{
		AccessTokenExp:    oauthAccessTokenExp,
		RefreshTokenExp:   oauthRefreshTokenExp,
		IsGenerateRefresh: true,
	})

	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return nil, err
	}
	ts, err := store.NewFileTokenStore(filepath.Join(dataDir, "tokens.json"))
	if err != nil {
		return nil, fmt.Errorf("token store: %w", err)
	}
	mgr.MustTokenStorage(ts, err)

	clients, err := newFileClientStore(filepath.Join(dataDir, "clients.json"))
	if err != nil {
		return nil, fmt.Errorf("client store: %w", err)
	}
	mgr.MapClientStorage(clients)
	// The library's default validator only checks that the redirect host ends
	// with the host of the client's first registered URI (so "evilexample.com"
	// passes for "example.com" and any path is accepted). Redirect URIs are
	// instead matched exactly against the registered list in authorize(); the
	// token endpoint is protected because each code is bound to the redirect
	// URI it was issued for.
	mgr.SetValidateURIHandler(func(string, string) error { return nil })

	srv := oauthserver.NewServer(oauthserver.NewConfig(), mgr)
	// Public clients authenticate either with HTTP Basic (empty secret) or by
	// sending client_id in the token request body; accept both.
	srv.ClientInfoHandler = func(r *http.Request) (string, string, error) {
		if id, secret, ok := r.BasicAuth(); ok {
			return id, secret, nil
		}
		id := r.FormValue("client_id")
		if id == "" {
			return "", "", oauth2errors.ErrInvalidClient
		}
		return id, r.FormValue("client_secret"), nil
	}
	srv.Config.AllowedResponseTypes = []oauth2.ResponseType{oauth2.Code}
	srv.Config.AllowedGrantTypes = []oauth2.GrantType{oauth2.AuthorizationCode, oauth2.Refreshing}
	srv.Config.AllowedCodeChallengeMethods = []oauth2.CodeChallengeMethod{
		oauth2.CodeChallengeS256, oauth2.CodeChallengePlain,
	}
	srv.Config.ForcePKCE = true

	o := &oauthServer{
		srv:          srv,
		issuer:       strings.TrimSuffix(issuer, "/"),
		gateToken:    gateToken,
		clients:      clients,
		enableWrites: opts.EnableWrites,
		exchanger:    opts.Exchanger,
		users:        newUserAuthStore(dataDir),
	}
	srv.SetUserAuthorizationHandler(func(w http.ResponseWriter, r *http.Request) (string, error) {
		return o.consent(w, r)
	})
	srv.SetAuthorizeScopeHandler(func(_ http.ResponseWriter, r *http.Request) (string, error) {
		return normalizeGrantedScope(r.FormValue("granted_scope"), r.FormValue("scope"))
	})
	srv.SetRefreshingScopeHandler(func(tgr *oauth2.TokenGenerateRequest, oldScope string) (bool, error) {
		if strings.TrimSpace(tgr.Scope) == "" {
			return true, nil
		}
		return isScopeSubset(tgr.Scope, oldScope), nil
	})
	return o, nil
}

// Handler returns the full HTTP routing: the MCP endpoint protected by OAuth
// bearer-token validation, plus the OAuth endpoints (discovery, dynamic client
// registration, authorize, token) that are public.
func (o *oauthServer) Handler(mcpHandler http.Handler) http.Handler {
	mux := http.NewServeMux()

	// The middleware and PRM are built per request so they always reflect the
	// current issuer (known only once the tunnel URL or test server exists).
	mux.Handle("/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "" && o.bearerToken != "" && constEqual(r.Header.Get("X-MCP-Token"), o.bearerToken) {
			clone := r.Clone(r.Context())
			clone.Header.Set("Authorization", "Bearer "+o.bearerToken)
			r = clone
		}
		auth.RequireBearerToken(o.verifier, &auth.RequireBearerTokenOptions{
			ResourceMetadataURL: o.issuer + "/oauth/resource_metadata",
		})(o.attachUserAuth(mcpHandler)).ServeHTTP(w, r)
	}))

	prmHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth.ProtectedResourceMetadataHandler(&oauthex.ProtectedResourceMetadata{
			Resource:               o.issuer + "/",
			AuthorizationServers:   []string{o.issuer},
			ResourceName:           "OLX.ba MCP",
			ScopesSupported:        []string{scopeRead, scopeWrite},
			BearerMethodsSupported: []string{"header"},
		}).ServeHTTP(w, r)
	})
	mux.Handle("/oauth/resource_metadata", prmHandler)
	mux.Handle("/.well-known/oauth-protected-resource", prmHandler)

	mux.HandleFunc("/.well-known/oauth-authorization-server", o.handleDiscovery)
	mux.HandleFunc("/oauth/authorize", func(w http.ResponseWriter, r *http.Request) {
		if err := o.checkRedirectURI(r); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		if err := o.srv.HandleAuthorizeRequest(w, r); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
		}
	})
	mux.HandleFunc("/oauth/token", func(w http.ResponseWriter, r *http.Request) {
		if err := o.srv.HandleTokenRequest(w, r); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
		}
	})
	mux.HandleFunc("/oauth/register", o.handleRegister)
	return mux
}

// checkRedirectURI rejects authorize requests whose redirect_uri is not one of
// the client's registered redirect URIs (exact string match, RFC 6749 §3.1.2.3).
// An empty redirect_uri is left to the library, which falls back to the
// client's first registered URI.
func (o *oauthServer) checkRedirectURI(r *http.Request) error {
	redirect := r.FormValue("redirect_uri")
	if redirect == "" {
		return nil
	}
	ci, err := o.clients.GetByID(r.Context(), r.FormValue("client_id"))
	if err != nil || ci == nil {
		// Unknown clients are rejected by the authorization server itself.
		return nil
	}
	rc, ok := ci.(*registeredClient)
	if !ok {
		return oauth2errors.ErrInvalidRedirectURI
	}
	for _, registered := range rc.RedirectURIs {
		if redirect == registered {
			return nil
		}
	}
	return oauth2errors.ErrInvalidRedirectURI
}

// verifier validates an OAuth bearer token against the authorization server,
// or falls back to the optional static bearer token when configured.
func (o *oauthServer) verifier(ctx context.Context, token string, req *http.Request) (*auth.TokenInfo, error) {
	if o.bearerToken != "" && constEqual(token, o.bearerToken) {
		scopes := []string{scopeRead}
		if o.enableWrites {
			scopes = append(scopes, scopeWrite)
		}
		return &auth.TokenInfo{
			Scopes:     scopes,
			Expiration: time.Now().Add(time.Hour),
			UserID:     "owner",
			Extra: map[string]any{
				"client_id": "bearer-token",
			},
		}, nil
	}
	clone := req.Clone(ctx)
	clone.Header.Set("Authorization", "Bearer "+token)
	ti, err := o.srv.ValidationBearerToken(clone)
	if err != nil {
		return nil, auth.ErrInvalidToken
	}
	return &auth.TokenInfo{
		Scopes:     strings.Fields(ti.GetScope()),
		Expiration: ti.GetAccessCreateAt().Add(ti.GetAccessExpiresIn()),
		UserID:     ti.GetUserID(),
		Extra: map[string]any{
			"client_id": ti.GetClientID(),
		},
	}, nil
}

func (o *oauthServer) writeUnauthorized(w http.ResponseWriter) {
	w.Header().Set("WWW-Authenticate", fmt.Sprintf(`Bearer resource_metadata="%s/oauth/resource_metadata"`, o.issuer))
	http.Error(w, "OLX.ba authentication required", http.StatusUnauthorized)
}

// attachUserAuth enforces strict per-user OLX.ba authentication: every request
// must have a valid stored OLX.ba session, stale single-user "owner" OAuth
// grants are rejected, and anonymous fallback is disabled on all OLX requests.
func (o *oauthServer) attachUserAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ti := auth.TokenInfoFromContext(r.Context())
		if ti == nil {
			o.writeUnauthorized(w)
			return
		}
		uid := strings.TrimSpace(ti.UserID)
		isStaticBearer := ti.Extra != nil && ti.Extra["client_id"] == "bearer-token"
		if isStaticBearer && uid == ownerUserID {
			r = r.WithContext(port.WithRequestAuth(r.Context(), port.RequestAuth{
				UserID:      ownerUserID,
				RequireAuth: true,
			}))
		} else {
			if uid == "" || uid == ownerUserID || o.users == nil {
				o.writeUnauthorized(w)
				return
			}
			stored, ok, err := o.users.Load(uid)
			if err != nil || !ok || strings.TrimSpace(stored.Token) == "" {
				o.writeUnauthorized(w)
				return
			}
			r = r.WithContext(port.WithRequestAuth(r.Context(), port.RequestAuth{
				UserID:      uid,
				BearerToken: stored.Token,
				Username:    stored.Username,
				Strict:      true,
				RequireAuth: true,
			}))
		}
		next.ServeHTTP(w, r)
	})
}

// consent is the UserAuthorizationHandler: the approval page.
// GET renders the form; POST approves when the gate token and the caller's
// OLX.ba credentials are valid.
func (o *oauthServer) consent(w http.ResponseWriter, r *http.Request) (string, error) {
	switch r.Method {
	case http.MethodGet:
		o.consentPage(w, r, "")
		return "", nil
	case http.MethodPost:
		if o.gateToken != "" {
			got := r.FormValue("gate_token")
			if !constEqual(got, o.gateToken) {
				o.consentPage(w, r, "invalid access token")
				return "", nil
			}
		}
		if _, err := normalizeGrantedScope(r.FormValue("granted_scope"), r.FormValue("scope")); err != nil {
			o.consentPage(w, r, err.Error())
			return "", nil
		}

		username := strings.TrimSpace(r.FormValue("olx_username"))
		password := r.FormValue("olx_password")
		if username == "" || password == "" {
			o.consentPage(w, r, "OLX.ba username/email and password are required")
			return "", nil
		}
		if o.exchanger == nil || o.users == nil {
			o.consentPage(w, r, "OLX.ba login is not configured on this server")
			return "", nil
		}

		tok, profile, err := o.exchanger.ExchangeCredentials(r.Context(), username, password, "olx-ba-mcp")
		if err != nil {
			o.consentPage(w, r, "OLX.ba sign-in failed: "+err.Error())
			return "", nil
		}
		resolvedUser := strings.TrimSpace(profile.Username)
		if resolvedUser == "" {
			resolvedUser = username
		}
		userID := deriveMultiUserID(profile, resolvedUser)
		if err := o.users.Save(userID, tok, resolvedUser); err != nil {
			o.consentPage(w, r, "failed to save OLX.ba session: "+err.Error())
			return "", nil
		}
		return userID, nil
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return "", nil
	}
}

func splitScopeTokens(raw string) []string {
	return strings.FieldsFunc(raw, func(r rune) bool {
		return r == ' ' || r == '\t' || r == ','
	})
}

func normalizeGrantedScope(granted, requested string) (string, error) {
	source := strings.TrimSpace(granted)
	explicit := source != ""
	if !explicit {
		source = strings.TrimSpace(requested)
	}
	if source == "" {
		return scopeRead, nil
	}
	hasWrite := false
	hasRead := false
	for _, tok := range splitScopeTokens(source) {
		switch strings.ToLower(tok) {
		case scopeRead:
			hasRead = true
		case scopeWrite:
			hasWrite = true
		default:
			if explicit {
				return "", fmt.Errorf("unsupported scope %q (allowed: read, read write)", tok)
			}
		}
	}
	if hasWrite {
		return scopeRead + " " + scopeWrite, nil
	}
	if hasRead || !explicit {
		return scopeRead, nil
	}
	return scopeRead, nil
}

func isScopeSubset(requested, granted string) bool {
	allowed := map[string]bool{}
	for _, tok := range splitScopeTokens(granted) {
		allowed[strings.ToLower(tok)] = true
	}
	for _, tok := range splitScopeTokens(requested) {
		if !allowed[strings.ToLower(tok)] {
			return false
		}
	}
	return true
}

type consentData struct {
	ClientName       string
	RedirectURI      string
	RequestedScope   string
	DefaultGrant     string
	EnableWrites     bool
	RequireGateToken bool
	OLXUsername      string
	Error            string
	Fields           map[string]string // hidden echo of the authorize params
}

var consentTmpl = template.Must(template.New("consent").Parse(`<!doctype html>
<html lang="en">
<head><meta charset="utf-8"><title>Authorize OLX MCP</title>
<meta name="viewport" content="width=device-width, initial-scale=1"></head>
<body style="font-family: system-ui, sans-serif; max-width: 36rem; margin: 4rem auto; padding: 0 1rem">
<h1>Authorize OLX MCP</h1>
{{if .Error}}<p style="color: #b00"><strong>{{.Error}}</strong></p>{{end}}
<p><strong>{{.ClientName}}</strong> is requesting access to your OLX.ba MCP server.</p>
<p>Redirect URI: <code>{{.RedirectURI}}</code></p>
{{if .RequestedScope}}<p>Requested scope: <code>{{.RequestedScope}}</code></p>{{end}}
<form method="post" action="/oauth/authorize">
{{range $k, $v := .Fields}}<input type="hidden" name="{{$k}}" value="{{$v}}">{{end}}
<fieldset style="margin: 1rem 0; padding: .75rem 1rem; border: 1px solid #ccc">
<legend>Access scope</legend>
<p style="margin: .4rem 0"><label><input type="radio" name="granted_scope" value="read"{{if eq .DefaultGrant "read"}} checked{{end}}> <strong><code>read</code></strong> — Search, analytics, watches, and read-only account inspection</label></p>
<p style="margin: .4rem 0"><label><input type="radio" name="granted_scope" value="read write"{{if eq .DefaultGrant "read write"}} checked{{end}}> <strong><code>read write</code></strong> — Includes seller write mutations on your own account (create, edit, publish, delete, sponsor)</label></p>
</fieldset>
{{if .RequireGateToken}}
<p><label for="gate_token">Server invite token:<br>
<input type="password" id="gate_token" name="gate_token" autocomplete="off" required style="width: 100%; padding: .5rem"></label></p>
{{end}}
<fieldset style="margin: 1rem 0; padding: .75rem 1rem; border: 1px solid #ccc">
<legend>Your OLX.ba account</legend>
<p style="margin: .4rem 0"><label for="olx_username">OLX.ba username or email:<br>
<input type="text" id="olx_username" name="olx_username" value="{{.OLXUsername}}" autocomplete="username" required style="width: 100%; padding: .5rem"></label></p>
<p style="margin: .4rem 0"><label for="olx_password">OLX.ba password:<br>
<input type="password" id="olx_password" name="olx_password" autocomplete="current-password" required style="width: 100%; padding: .5rem"></label></p>
<p style="margin: .4rem 0; font-size: .85rem; color: #555">Your password is sent directly to OLX.ba to obtain a session token and is never stored on this server.</p>
</fieldset>
<p><button type="submit" style="padding: .5rem 1.5rem">Allow access</button></p>
</form>
</body></html>`))

func (o *oauthServer) consentPage(w http.ResponseWriter, r *http.Request, errMsg string) {
	name := r.FormValue("client_id")
	if c, err := o.clients.GetByID(r.Context(), r.FormValue("client_id")); err == nil && c != nil {
		if rc, ok := c.(*registeredClient); ok && rc.Name != "" {
			name = rc.Name
		}
	}
	reqScope := strings.TrimSpace(r.FormValue("scope"))
	defaultGrant := scopeRead
	if r.FormValue("granted_scope") != "" {
		if granted, err := normalizeGrantedScope(r.FormValue("granted_scope"), reqScope); err == nil && granted == scopeRead+" "+scopeWrite {
			defaultGrant = granted
		}
	}
	fields := map[string]string{
		"client_id":             r.FormValue("client_id"),
		"redirect_uri":          r.FormValue("redirect_uri"),
		"response_type":         r.FormValue("response_type"),
		"scope":                 r.FormValue("scope"),
		"state":                 r.FormValue("state"),
		"code_challenge":        r.FormValue("code_challenge"),
		"code_challenge_method": r.FormValue("code_challenge_method"),
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	if err := consentTmpl.Execute(w, consentData{
		ClientName:       name,
		RedirectURI:      r.FormValue("redirect_uri"),
		RequestedScope:   reqScope,
		DefaultGrant:     defaultGrant,
		EnableWrites:     o.enableWrites,
		RequireGateToken: o.gateToken != "",
		OLXUsername:      strings.TrimSpace(r.FormValue("olx_username")),
		Error:            errMsg,
		Fields:           fields,
	}); err != nil {
		// Body already started; nothing useful to do.
		return
	}
}

// handleDiscovery serves RFC 8414 authorization server metadata.
func (o *oauthServer) handleDiscovery(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Access-Control-Allow-Origin", "*")
	json.NewEncoder(w).Encode(map[string]any{ //nolint:errcheck // response encoding
		"issuer":                                o.issuer,
		"authorization_endpoint":                o.issuer + "/oauth/authorize",
		"token_endpoint":                        o.issuer + "/oauth/token",
		"registration_endpoint":                 o.issuer + "/oauth/register",
		"scopes_supported":                      []string{scopeRead, scopeWrite},
		"response_types_supported":              []string{"code"},
		"grant_types_supported":                 []string{"authorization_code", "refresh_token"},
		"token_endpoint_auth_methods_supported": []string{"none"},
		"code_challenge_methods_supported":      []string{"S256", "plain"},
	})
}

// dcrRequest is RFC 7591 dynamic client registration metadata.
type dcrRequest struct {
	ClientName        string   `json:"client_name"`
	RedirectURIs      []string `json:"redirect_uris"`
	TokenEndpointAuth string   `json:"token_endpoint_auth_method"`
	ApplicationType   string   `json:"application_type"`
}

// handleRegister implements RFC 7591 for public clients only. Clients get no
// secret; all authorization uses PKCE.
func (o *oauthServer) handleRegister(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var dcr dcrRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&dcr); err != nil {
		http.Error(w, "invalid client metadata: "+err.Error(), http.StatusBadRequest)
		return
	}
	if dcr.TokenEndpointAuth != "" && dcr.TokenEndpointAuth != "none" {
		http.Error(w, "only public clients (token_endpoint_auth_method: none) are supported", http.StatusBadRequest)
		return
	}
	if len(dcr.RedirectURIs) == 0 {
		http.Error(w, "redirect_uris is required", http.StatusBadRequest)
		return
	}
	if len(dcr.RedirectURIs) > maxRedirectURIs {
		http.Error(w, fmt.Sprintf("at most %d redirect_uris are allowed", maxRedirectURIs), http.StatusBadRequest)
		return
	}
	for _, raw := range dcr.RedirectURIs {
		if err := validateRedirectURI(raw); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
	}
	client, err := o.clients.Create(dcr.ClientName, dcr.RedirectURIs)
	if errors.Is(err, errTooManyClients) {
		http.Error(w, err.Error(), http.StatusServiceUnavailable)
		return
	}
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	json.NewEncoder(w).Encode(map[string]any{ //nolint:errcheck // response encoding
		"client_id":                  client.ID,
		"client_id_issued_at":        time.Now().Unix(),
		"client_name":                client.Name,
		"redirect_uris":              client.RedirectURIs,
		"grant_types":                []string{"authorization_code", "refresh_token"},
		"token_endpoint_auth_method": "none",
	})
}

// validateRedirectURI enforces RFC 6749 §3.1.2: an absolute URI without a
// fragment.
func validateRedirectURI(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme == "" || (u.Host == "" && u.Opaque == "" && u.Path == "") {
		return fmt.Errorf("invalid redirect_uri %q: must be an absolute URI", raw)
	}
	if u.Fragment != "" || strings.Contains(raw, "#") {
		return fmt.Errorf("invalid redirect_uri %q: must not contain a fragment", raw)
	}
	return nil
}

var errTooManyClients = errors.New("too many registered OAuth clients")

func constEqual(a, b string) bool {
	return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}

// registeredClient is a DCR-registered public client, persisted to disk.
type registeredClient struct {
	models.Client
	Name         string   `json:"name"`
	RedirectURIs []string `json:"redirect_uris"`
}

// fileClientStore is an oauth2.ClientStore persisted to JSON; it also records
// the registered redirect URIs and client names for the consent page.
type fileClientStore struct {
	mu   sync.Mutex
	path string
	byID map[string]*registeredClient
}

func newFileClientStore(path string) (*fileClientStore, error) {
	s := &fileClientStore{path: path, byID: map[string]*registeredClient{}}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	if len(data) > 0 {
		if err := json.Unmarshal(data, &s.byID); err != nil {
			return nil, fmt.Errorf("corrupt client store %s: %w", path, err)
		}
	}
	return s, nil
}

func (s *fileClientStore) GetByID(ctx context.Context, id string) (oauth2.ClientInfo, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if c, ok := s.byID[id]; ok {
		return c, nil
	}
	return nil, errors.New("client not found")
}

func (s *fileClientStore) Create(name string, redirectURIs []string) (*registeredClient, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return nil, err
	}
	c := &registeredClient{
		Client:       models.Client{ID: hex.EncodeToString(b), Domain: redirectURIs[0], Public: true},
		Name:         name,
		RedirectURIs: redirectURIs,
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.byID) >= maxRegisteredClients {
		return nil, errTooManyClients
	}
	s.byID[c.ID] = c
	if err := s.saveLocked(); err != nil {
		delete(s.byID, c.ID)
		return nil, err
	}
	return c, nil
}

func (s *fileClientStore) saveLocked() error {
	data, err := json.Marshal(s.byID)
	if err != nil {
		return err
	}
	return os.WriteFile(s.path, data, 0o600)
}
