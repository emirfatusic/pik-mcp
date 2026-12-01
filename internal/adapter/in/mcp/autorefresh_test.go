package mcp

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/mustafaGlobal/pik-mcp/internal/adapter/out/pik"
	"github.com/mustafaGlobal/pik-mcp/internal/core/port"
	"github.com/mustafaGlobal/pik-mcp/internal/core/service"
)

func TestMCPAutoRefreshDryRunAndExecution(t *testing.T) {
	cfgDir := t.TempDir()
	t.Setenv("PIK_CONFIG_DIR", cfgDir)
	t.Setenv("PIK_TOKEN", "tok-autorefresh")

	now := time.Now().UTC()
	var (
		mu           sync.Mutex
		refreshedIDs []int
		freeLimit    = 5
		freeCount    = 1 // 4 remaining
	)

	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/me":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"user": map[string]any{"id": 42, "username": "mustafa", "credit": 25.0},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/listing/refresh/limits":
			mu.Lock()
			fl, fc := freeLimit, freeCount
			mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{
				"free_limit":    fl,
				"free_count":    fc,
				"paid_count":    0,
				"listing_count": 5,
			})
		case r.Method == http.MethodGet && r.URL.Path == "/users/mustafa/listings":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{
					{"id": 101, "title": "Oldest Car", "category_id": 18, "date": now.Add(-96 * time.Hour).Unix(), "status": "active", "available": true},
					{"id": 102, "title": "Second Car", "category_id": 18, "date": now.Add(-72 * time.Hour).Unix(), "status": "active", "available": true},
					{"id": 103, "title": "Third Car", "category_id": 18, "date": now.Add(-60 * time.Hour).Unix(), "status": "active", "available": true},
					{"id": 104, "title": "Too Fresh Car", "category_id": 18, "date": now.Add(-6 * time.Hour).Unix(), "status": "active", "available": true},
					{"id": 105, "title": "Other Category", "category_id": 39, "date": now.Add(-120 * time.Hour).Unix(), "status": "active", "available": true},
				},
				"meta": map[string]any{"total": 5, "last_page": 1, "current_page": 1, "per_page": 20},
			})
		case r.Method == http.MethodPut && strings.HasPrefix(r.URL.Path, "/listings/") && strings.HasSuffix(r.URL.Path, "/refresh"):
			idStr := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/listings/"), "/refresh")
			var id int
			_ = json.Unmarshal([]byte(idStr), &id)
			mu.Lock()
			refreshedIDs = append(refreshedIDs, id)
			freeCount++
			mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{"id": id, "status": "active", "message": "ok"})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer api.Close()

	gw := pik.NewClientWithOptions(port.HTTPOptions{
		BaseURL:     api.URL,
		NoCache:     true,
		RPS:         100,
		Concurrency: 4,
		MaxRetries:  0,
	})
	srv := NewServerWithOptions(gw, ServerOptions{EnableWrites: true})

	ctx := context.Background()
	st, ct := mcpsdk.NewInMemoryTransports()
	ss, err := srv.Connect(ctx, st, nil)
	if err != nil {
		t.Fatalf("server connect: %v", err)
	}
	defer ss.Close()

	client := mcpsdk.NewClient(&mcpsdk.Implementation{Name: "autorefresh-test", Version: "1.0.0"}, nil)
	cs, err := client.Connect(ctx, ct, nil)
	if err != nil {
		t.Fatalf("client connect: %v", err)
	}
	defer cs.Close()

	// 1. Default dry_run=true with min_age=48h, reserve_free=2 (free_remaining=4 -> budget=2), category_ids=[18].
	// Eligible in category 18 with age>=48h: 101, 102, 103 (3 eligible, 104 too fresh, 105 wrong category).
	// Budget=2 caps planned refreshes to [101, 102].
	dryRes, err := cs.CallTool(ctx, &mcpsdk.CallToolParams{
		Name: "auto_refresh_listings",
		Arguments: map[string]any{
			"min_age":      "48h",
			"reserve_free": 2,
			"category_ids": []int{18},
		},
	})
	if err != nil || dryRes.IsError {
		t.Fatalf("dry-run failed: err=%v res=%+v", err, dryRes)
	}
	var dryOut service.AutoRefreshRunResult
	if err := json.Unmarshal([]byte(assertToolText(t, dryRes)), &dryOut); err != nil {
		t.Fatalf("unmarshal dry-run result: %v", err)
	}
	if !dryOut.DryRun {
		t.Fatalf("expected dry_run=true by default")
	}
	if dryOut.FreeLimit != 5 || dryOut.FreeUsedBefore != 1 || dryOut.FreeRemaining != 4 {
		t.Fatalf("unexpected quota fields: limit=%d used=%d remaining=%d", dryOut.FreeLimit, dryOut.FreeUsedBefore, dryOut.FreeRemaining)
	}
	if dryOut.Budget != 2 || dryOut.EligibleCount != 3 {
		t.Fatalf("expected budget=2 eligible_count=3, got budget=%d eligible_count=%d", dryOut.Budget, dryOut.EligibleCount)
	}
	if len(dryOut.Refreshed) != 2 || dryOut.Refreshed[0].ListingID != 101 || dryOut.Refreshed[1].ListingID != 102 {
		t.Fatalf("unexpected planned refreshes: %+v", dryOut.Refreshed)
	}
	if dryOut.Refreshed[0].Status != "dry_run" {
		t.Fatalf("expected status=dry_run, got %q", dryOut.Refreshed[0].Status)
	}
	mu.Lock()
	callsAfterDry := len(refreshedIDs)
	mu.Unlock()
	if callsAfterDry != 0 {
		t.Fatalf("dry-run must not call PUT /listings/:id/refresh, got %d calls", callsAfterDry)
	}
	statePath := filepath.Join(cfgDir, "autorefresh-state.json")
	if _, err := os.Stat(statePath); !os.IsNotExist(err) {
		t.Fatalf("dry-run must not create autorefresh-state.json, stat err=%v", err)
	}

	// 2. Live execution (dry_run=false) with reserve_free=2 -> strictly bumps only 2 listings even though 3 are eligible.
	liveRes, err := cs.CallTool(ctx, &mcpsdk.CallToolParams{
		Name: "auto_refresh_listings",
		Arguments: map[string]any{
			"min_age":      "48h",
			"reserve_free": 2,
			"category_ids": []int{18},
			"dry_run":      false,
		},
	})
	if err != nil || liveRes.IsError {
		t.Fatalf("live execution failed: err=%v res=%+v", err, liveRes)
	}
	var liveOut service.AutoRefreshRunResult
	if err := json.Unmarshal([]byte(assertToolText(t, liveRes)), &liveOut); err != nil {
		t.Fatalf("unmarshal live result: %v", err)
	}
	if liveOut.DryRun {
		t.Fatalf("expected dry_run=false")
	}
	if liveOut.Budget != 2 || liveOut.EligibleCount != 3 || liveOut.FreeRemaining != 2 {
		t.Fatalf("unexpected live quota: budget=%d eligible=%d remaining=%d", liveOut.Budget, liveOut.EligibleCount, liveOut.FreeRemaining)
	}
	if len(liveOut.Refreshed) != 2 || liveOut.Refreshed[0].ListingID != 101 || liveOut.Refreshed[1].ListingID != 102 {
		t.Fatalf("unexpected live refreshes: %+v", liveOut.Refreshed)
	}
	mu.Lock()
	gotIDs := append([]int(nil), refreshedIDs...)
	mu.Unlock()
	if len(gotIDs) != 2 || gotIDs[0] != 101 || gotIDs[1] != 102 {
		t.Fatalf("API refresh calls = %v, want [101 102]", gotIDs)
	}

	// 3. Re-running with reserve_free=2 now sees free_remaining=2 -> budget=0, 0 API refresh calls.
	zeroRes, err := cs.CallTool(ctx, &mcpsdk.CallToolParams{
		Name: "auto_refresh_listings",
		Arguments: map[string]any{
			"min_age":      "48h",
			"reserve_free": 2,
			"category_ids": []int{18},
			"dry_run":      false,
		},
	})
	if err != nil || zeroRes.IsError {
		t.Fatalf("reserved-budget run failed: err=%v res=%+v", err, zeroRes)
	}
	var zeroOut service.AutoRefreshRunResult
	if err := json.Unmarshal([]byte(assertToolText(t, zeroRes)), &zeroOut); err != nil {
		t.Fatalf("unmarshal zero-budget result: %v", err)
	}
	if zeroOut.Budget != 0 || zeroOut.FreeRemaining != 2 || len(zeroOut.Refreshed) != 0 {
		t.Fatalf("expected budget=0 remaining=2 refreshed=0, got %+v", zeroOut)
	}

	// 4. Verify audit.jsonl recorded dry_run and success entries.
	entries := readAuditEntries(t, filepath.Join(cfgDir, "audit.jsonl"))
	var foundDry, foundLive int
	for _, e := range entries {
		if e.Tool != "auto_refresh_listings" {
			continue
		}
		switch e.Outcome {
		case "dry_run":
			foundDry++
		case "success":
			foundLive++
		}
	}
	if foundDry != 1 || foundLive != 2 {
		t.Fatalf("audit entries for auto_refresh_listings: dry_run=%d success=%d, want 1 and 2 (all=%+v)", foundDry, foundLive, entries)
	}
}

func TestMCPAutoRefreshQuotaExhaustion(t *testing.T) {
	cfgDir := t.TempDir()
	t.Setenv("PIK_CONFIG_DIR", cfgDir)
	t.Setenv("PIK_TOKEN", "tok-exhausted")

	now := time.Now().UTC()
	var refreshCalls atomic.Int32
	var freeCount atomic.Int32
	freeCount.Store(5) // free_limit=5 -> already exhausted

	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/me":
			_ = json.NewEncoder(w).Encode(map[string]any{"user": map[string]any{"id": 42, "username": "mustafa"}})
		case r.Method == http.MethodGet && r.URL.Path == "/listing/refresh/limits":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"free_limit":    5,
				"free_count":    int(freeCount.Load()),
				"paid_count":    0,
				"listing_count": 3,
			})
		case r.Method == http.MethodGet && r.URL.Path == "/users/mustafa/listings":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{
					{"id": 201, "title": "Item 1", "date": now.Add(-72 * time.Hour).Unix(), "status": "active", "available": true},
					{"id": 202, "title": "Item 2", "date": now.Add(-60 * time.Hour).Unix(), "status": "active", "available": true},
				},
				"meta": map[string]any{"total": 2, "last_page": 1, "current_page": 1, "per_page": 20},
			})
		case r.Method == http.MethodPut && strings.HasPrefix(r.URL.Path, "/listings/") && strings.HasSuffix(r.URL.Path, "/refresh"):
			refreshCalls.Add(1)
			w.WriteHeader(http.StatusPaymentRequired)
			_ = json.NewEncoder(w).Encode(map[string]any{"message": "free refresh limit exhausted"})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer api.Close()

	gw := pik.NewClientWithOptions(port.HTTPOptions{
		BaseURL:    api.URL,
		NoCache:    true,
		RPS:        100,
		MaxRetries: 0,
	})
	srv := NewServerWithOptions(gw, ServerOptions{EnableWrites: true})

	ctx := context.Background()
	st, ct := mcpsdk.NewInMemoryTransports()
	ss, err := srv.Connect(ctx, st, nil)
	if err != nil {
		t.Fatalf("server connect: %v", err)
	}
	defer ss.Close()
	client := mcpsdk.NewClient(&mcpsdk.Implementation{Name: "exhaust-test", Version: "1.0.0"}, nil)
	cs, err := client.Connect(ctx, ct, nil)
	if err != nil {
		t.Fatalf("client connect: %v", err)
	}
	defer cs.Close()

	// Case A: free_count == free_limit -> fail closed before any refresh call.
	resA, err := cs.CallTool(ctx, &mcpsdk.CallToolParams{
		Name:      "auto_refresh_listings",
		Arguments: map[string]any{"dry_run": false},
	})
	if err != nil || resA.IsError {
		t.Fatalf("quota-exhausted call failed: err=%v res=%+v", err, resA)
	}
	var outA service.AutoRefreshRunResult
	_ = json.Unmarshal([]byte(assertToolText(t, resA)), &outA)
	if outA.FreeRemaining != 0 || outA.Budget != 0 || len(outA.Refreshed) != 0 || refreshCalls.Load() != 0 {
		t.Fatalf("expected zero budget and zero refresh calls, got out=%+v calls=%d", outA, refreshCalls.Load())
	}

	// Case B: mid-run 402 Payment Required -> hard stop on first failure, second listing never attempted.
	freeCount.Store(3) // 2 remaining reported by /limits, but server returns 402 on first refresh
	resB, err := cs.CallTool(ctx, &mcpsdk.CallToolParams{
		Name:      "auto_refresh_listings",
		Arguments: map[string]any{"dry_run": false},
	})
	if err != nil || resB.IsError {
		t.Fatalf("mid-run quota error call failed: err=%v res=%+v", err, resB)
	}
	var outB service.AutoRefreshRunResult
	_ = json.Unmarshal([]byte(assertToolText(t, resB)), &outB)
	if outB.StoppedReason != "quota_exhausted" || refreshCalls.Load() != 1 || len(outB.Errors) != 1 {
		t.Fatalf("expected hard stop on quota_exhausted after 1 call, got out=%+v calls=%d", outB, refreshCalls.Load())
	}
}

func TestMCPAutoRefreshOAuthScopeAndAuditLog(t *testing.T) {
	cfgDir := t.TempDir()
	t.Setenv("PIK_CONFIG_DIR", cfgDir)

	now := time.Now().UTC()
	var refreshCalls atomic.Int32

	pikAPI := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/auth/login":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"token": "pik-user-tok",
				"user":  map[string]any{"id": 42, "username": "mustafa", "email": "mustafa@example.com"},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/me":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"user": map[string]any{"id": 42, "username": "mustafa", "email": "mustafa@example.com"},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/listing/refresh/limits":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"free_limit": 5, "free_count": 2, "paid_count": 0, "listing_count": 1,
			})
		case r.Method == http.MethodGet && r.URL.Path == "/users/mustafa/listings":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{
					{"id": 501, "title": "OAuth Item", "date": now.Add(-72 * time.Hour).Unix(), "status": "active", "available": true},
				},
				"meta": map[string]any{"total": 1, "last_page": 1, "current_page": 1, "per_page": 20},
			})
		case r.Method == http.MethodPut && r.URL.Path == "/listings/501/refresh":
			refreshCalls.Add(1)
			_ = json.NewEncoder(w).Encode(map[string]any{"id": 501, "status": "active", "message": "ok"})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer pikAPI.Close()

	gw := pik.NewClientWithOptions(port.HTTPOptions{BaseURL: pikAPI.URL, NoCache: true, RPS: 100})
	srv := NewServerWithOptions(gw, ServerOptions{EnableWrites: true})
	streamHandler := mcpsdk.NewStreamableHTTPHandler(
		func(*http.Request) *mcpsdk.Server { return srv },
		&mcpsdk.StreamableHTTPOptions{Stateless: true},
	)

	oa, err := newOAuthServerWithConfig("", "gate-token", cfgDir, oauthOptions{
		EnableWrites: true,
		Exchanger:    gw,
	})
	if err != nil {
		t.Fatalf("newOAuthServerWithConfig: %v", err)
	}
	ts := httptest.NewServer(oa.Handler(streamHandler))
	defer ts.Close()
	oa.issuer = ts.URL

	clientID := registerClient(t, ts)
	ctx := context.Background()

	// 1. Read-only OAuth token must be denied with denied_scope audit entry.
	readTok, _ := authorizeAndExchangeToken(t, ts, clientID, "read write", "read")
	readCS := connectMCPHTTPClient(t, ts.URL, readTok)
	deniedRes, err := readCS.CallTool(ctx, &mcpsdk.CallToolParams{
		Name:      "auto_refresh_listings",
		Arguments: map[string]any{},
	})
	if err != nil || !deniedRes.IsError || !strings.Contains(assertToolText(t, deniedRes), "insufficient OAuth scope") {
		t.Fatalf("expected insufficient OAuth scope error, got err=%v res=%+v", err, deniedRes)
	}

	// 2. Read+write OAuth token succeeds and writes per-user state file.
	writeTok, _ := authorizeAndExchangeToken(t, ts, clientID, "read write", "read write")
	writeCS := connectMCPHTTPClient(t, ts.URL, writeTok)
	okRes, err := writeCS.CallTool(ctx, &mcpsdk.CallToolParams{
		Name:      "auto_refresh_listings",
		Arguments: map[string]any{"dry_run": false},
	})
	if err != nil || okRes.IsError {
		t.Fatalf("expected read+write auto_refresh_listings to succeed, got err=%v res=%+v", err, okRes)
	}
	if refreshCalls.Load() != 1 {
		t.Fatalf("refreshCalls = %d, want 1", refreshCalls.Load())
	}

	// Verify per-user state isolation under users/<uid>/autorefresh-state.json.
	matches, _ := filepath.Glob(filepath.Join(cfgDir, "users", "*", "autorefresh-state.json"))
	if len(matches) != 1 {
		t.Fatalf("expected isolated per-user autorefresh-state.json, found %v", matches)
	}

	// Verify audit.jsonl has both denied_scope and success entries with user_id & client_id.
	entries := readAuditEntries(t, filepath.Join(cfgDir, "audit.jsonl"))
	var sawDenied, sawSuccess bool
	for _, e := range entries {
		if e.Tool != "auto_refresh_listings" {
			continue
		}
		if e.Outcome == "denied_scope" && e.ClientID == clientID {
			sawDenied = true
		}
		if e.Outcome == "success" && e.ClientID == clientID && e.UserID != "" {
			sawSuccess = true
		}
	}
	if !sawDenied || !sawSuccess {
		t.Fatalf("expected both denied_scope and success audit entries, got %+v", entries)
	}
}

func TestMCPAutoRefreshValidationErrors(t *testing.T) {
	cfgDir := t.TempDir()
	t.Setenv("PIK_CONFIG_DIR", cfgDir)
	t.Setenv("PIK_TOKEN", "tok-val")

	var apiCalls atomic.Int32
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		apiCalls.Add(1)
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer api.Close()

	gw := pik.NewClientWithOptions(port.HTTPOptions{BaseURL: api.URL, NoCache: true, MaxRetries: 0})
	srv := NewServerWithOptions(gw, ServerOptions{EnableWrites: true})

	ctx := context.Background()
	st, ct := mcpsdk.NewInMemoryTransports()
	ss, err := srv.Connect(ctx, st, nil)
	if err != nil {
		t.Fatalf("server connect: %v", err)
	}
	defer ss.Close()
	client := mcpsdk.NewClient(&mcpsdk.Implementation{Name: "val-test", Version: "1.0.0"}, nil)
	cs, err := client.Connect(ctx, ct, nil)
	if err != nil {
		t.Fatalf("client connect: %v", err)
	}
	defer cs.Close()

	for _, tc := range []struct {
		name string
		args map[string]any
	}{
		{"negative_reserve_free", map[string]any{"reserve_free": -1}},
		{"negative_max_refreshes", map[string]any{"max_refreshes": -2}},
		{"bad_min_age", map[string]any{"min_age": "not-a-duration"}},
		{"bad_window", map[string]any{"window": "99:99-10:00"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			res, err := cs.CallTool(ctx, &mcpsdk.CallToolParams{
				Name:      "auto_refresh_listings",
				Arguments: tc.args,
			})
			if err != nil || !res.IsError {
				t.Fatalf("expected validation error for %s, got err=%v res=%+v", tc.name, err, res)
			}
		})
	}
	if apiCalls.Load() != 0 {
		t.Fatalf("validation errors must not hit PIK API, got %d calls", apiCalls.Load())
	}
}
