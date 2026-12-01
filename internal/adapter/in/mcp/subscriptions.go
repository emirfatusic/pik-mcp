package mcp

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"sync"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	resourceUpdatedNotificationMethod = "notifications/resources/updated"
	watchNotifyOwnerMetaKey           = "_pik_watch_owner"
)

// watchSubscriptionHub tracks MCP resource subscriptions per user and session
// so notifications/resources/updated events are delivered only to the owning
// user's subscribed sessions and cleaned up on unsubscribe or session close.
type watchSubscriptionHub struct {
	mu     sync.RWMutex
	server *mcpsdk.Server

	// bySession maps session -> subscribed URI -> owning user ID.
	bySession map[*mcpsdk.ServerSession]map[string]string
	// byUserURI maps owning user ID -> subscribed URI -> set of sessions.
	byUserURI map[string]map[string]map[*mcpsdk.ServerSession]struct{}
	// watched tracks sessions for which a disconnect cleanup goroutine is active.
	watched map[*mcpsdk.ServerSession]struct{}
}

func newWatchSubscriptionHub() *watchSubscriptionHub {
	return &watchSubscriptionHub{
		bySession: make(map[*mcpsdk.ServerSession]map[string]string),
		byUserURI: make(map[string]map[string]map[*mcpsdk.ServerSession]struct{}),
		watched:   make(map[*mcpsdk.ServerSession]struct{}),
	}
}

func (h *watchSubscriptionHub) attachServer(server *mcpsdk.Server) {
	h.mu.Lock()
	h.server = server
	h.mu.Unlock()
}

func validateWatchSubscriptionURI(uri string) error {
	if uri == watchesResourceURI {
		return nil
	}
	if strings.HasPrefix(uri, watchResourcePrefix) {
		_, err := parseWatchResourceURI(uri)
		return err
	}
	return fmt.Errorf("[UNSUPPORTED_SUBSCRIPTION_URI] resource %q does not support subscriptions (supported: %s, %s)", uri, watchesResourceURI, watchResourceTemplate)
}

func (h *watchSubscriptionHub) subscribe(ctx context.Context, req *mcpsdk.SubscribeRequest) error {
	if req == nil || req.Params == nil || req.Session == nil {
		return fmt.Errorf("[INVALID_SUBSCRIPTION] subscribe request requires an active session and resource URI")
	}
	uri := req.Params.URI
	if err := validateWatchSubscriptionURI(uri); err != nil {
		return err
	}
	userID := watchOwnerForContext(ctx, req.Extra)
	sess := req.Session

	startWatcher := false
	h.mu.Lock()
	if uris, ok := h.bySession[sess]; ok {
		if prevUser, exists := uris[uri]; exists && prevUser != userID {
			h.removeUserURISessionLocked(prevUser, uri, sess)
		}
	} else {
		h.bySession[sess] = make(map[string]string)
	}
	h.bySession[sess][uri] = userID

	if h.byUserURI[userID] == nil {
		h.byUserURI[userID] = make(map[string]map[*mcpsdk.ServerSession]struct{})
	}
	if h.byUserURI[userID][uri] == nil {
		h.byUserURI[userID][uri] = make(map[*mcpsdk.ServerSession]struct{})
	}
	h.byUserURI[userID][uri][sess] = struct{}{}

	if _, alreadyWatched := h.watched[sess]; !alreadyWatched {
		h.watched[sess] = struct{}{}
		startWatcher = true
	}
	h.mu.Unlock()

	if startWatcher {
		go func(s *mcpsdk.ServerSession) {
			_ = s.Wait()
			h.removeSession(s)
		}(sess)
	}
	return nil
}

func (h *watchSubscriptionHub) unsubscribe(_ context.Context, req *mcpsdk.UnsubscribeRequest) error {
	if req == nil || req.Params == nil || req.Session == nil {
		return nil
	}
	uri := req.Params.URI
	sess := req.Session

	h.mu.Lock()
	if uris, ok := h.bySession[sess]; ok {
		if userID, exists := uris[uri]; exists {
			delete(uris, uri)
			h.removeUserURISessionLocked(userID, uri, sess)
		}
		if len(uris) == 0 {
			delete(h.bySession, sess)
		}
	}
	h.mu.Unlock()
	return nil
}

func (h *watchSubscriptionHub) removeSession(sess *mcpsdk.ServerSession) {
	if sess == nil {
		return
	}
	h.mu.Lock()
	if uris, ok := h.bySession[sess]; ok {
		for uri, userID := range uris {
			h.removeUserURISessionLocked(userID, uri, sess)
		}
		delete(h.bySession, sess)
	}
	delete(h.watched, sess)
	h.mu.Unlock()
}

func (h *watchSubscriptionHub) removeUserURISessionLocked(userID, uri string, sess *mcpsdk.ServerSession) {
	uris := h.byUserURI[userID]
	if uris == nil {
		return
	}
	sessions := uris[uri]
	if sessions == nil {
		return
	}
	delete(sessions, sess)
	if len(sessions) == 0 {
		delete(uris, uri)
	}
	if len(uris) == 0 {
		delete(h.byUserURI, userID)
	}
}

func (h *watchSubscriptionHub) isSubscribed(userID, uri string, sess *mcpsdk.ServerSession) bool {
	if sess == nil {
		return false
	}
	h.mu.RLock()
	defer h.mu.RUnlock()
	uris := h.byUserURI[userID]
	if uris == nil {
		return false
	}
	_, ok := uris[uri][sess]
	return ok
}

func (h *watchSubscriptionHub) subscriberCount(userID, uri string) int {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return len(h.byUserURI[userID][uri])
}

func (h *watchSubscriptionHub) sessionCount() int {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return len(h.bySession)
}

func (h *watchSubscriptionHub) matchingURIs(userID string, watchNames ...string) []string {
	wanted := make(map[string]struct{}, len(watchNames))
	for _, name := range watchNames {
		if trimmed := strings.TrimSpace(name); trimmed != "" {
			wanted[trimmed] = struct{}{}
		}
	}

	h.mu.RLock()
	defer h.mu.RUnlock()

	uris := h.byUserURI[userID]
	if len(uris) == 0 {
		return nil
	}

	out := make([]string, 0, 1+len(wanted))
	for uri, sessions := range uris {
		if len(sessions) == 0 {
			continue
		}
		if uri == watchesResourceURI {
			out = append(out, uri)
			continue
		}
		if len(wanted) == 0 {
			continue
		}
		if name, err := parseWatchResourceURI(uri); err == nil {
			if _, ok := wanted[name]; ok {
				out = append(out, uri)
			}
		}
	}
	sort.Strings(out)
	return out
}

// NotifyWatchUpdated emits notifications/resources/updated for pik://watches
// and any subscribed pik://watches/{name} URIs belonging to userID.
func (h *watchSubscriptionHub) NotifyWatchUpdated(ctx context.Context, userID string, watchNames ...string) {
	if h == nil {
		return
	}
	owner := strings.TrimSpace(userID)
	if owner == "" {
		owner = ownerUserID
	}

	h.mu.RLock()
	server := h.server
	h.mu.RUnlock()
	if server == nil {
		return
	}

	uris := h.matchingURIs(owner, watchNames...)
	for _, uri := range uris {
		_ = server.ResourceUpdated(ctx, &mcpsdk.ResourceUpdatedNotificationParams{
			URI: uri,
			Meta: mcpsdk.Meta{
				watchNotifyOwnerMetaKey: owner,
			},
		})
	}
}

// sendingMiddleware enforces multi-user isolation on notifications/resources/updated
// by suppressing delivery to sessions that do not own the notification and
// stripping the internal routing key before transmitting over JSON-RPC.
func (h *watchSubscriptionHub) sendingMiddleware() mcpsdk.Middleware {
	return func(next mcpsdk.MethodHandler) mcpsdk.MethodHandler {
		return func(ctx context.Context, method string, req mcpsdk.Request) (mcpsdk.Result, error) {
			if method != resourceUpdatedNotificationMethod {
				return next(ctx, method, req)
			}
			params, ok := req.GetParams().(*mcpsdk.ResourceUpdatedNotificationParams)
			if !ok || params == nil || params.Meta == nil {
				return next(ctx, method, req)
			}
			owner, hasOwner := params.Meta[watchNotifyOwnerMetaKey].(string)
			if !hasOwner {
				return next(ctx, method, req)
			}
			ss, ok := req.GetSession().(*mcpsdk.ServerSession)
			if !ok || ss == nil || !h.isSubscribed(owner, params.URI, ss) {
				return nil, nil
			}
			cloned := &mcpsdk.ResourceUpdatedNotificationParams{
				URI: params.URI,
			}
			if len(params.Meta) > 1 {
				meta := make(mcpsdk.Meta, len(params.Meta)-1)
				for k, v := range params.Meta {
					if k == watchNotifyOwnerMetaKey {
						continue
					}
					meta[k] = v
				}
				cloned.Meta = meta
			}
			cleanReq := &mcpsdk.ServerRequest[*mcpsdk.ResourceUpdatedNotificationParams]{
				Session: ss,
				Params:  cloned,
				Extra:   req.GetExtra(),
			}
			return next(ctx, method, cleanReq)
		}
	}
}
