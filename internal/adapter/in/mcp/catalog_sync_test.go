package mcp

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/mustafaGlobal/pik-mcp/internal/adapter/out/pik"
	"github.com/mustafaGlobal/pik-mcp/internal/core/port"
	"github.com/mustafaGlobal/pik-mcp/internal/core/service"
)

func TestMCPSyncListingsCatalogDryRunConfirmPaidAndExecute(t *testing.T) {
	cfgDir := t.TempDir()
	t.Setenv("PIK_CONFIG_DIR", cfgDir)
	t.Setenv("PIK_TOKEN", "tok-sync-test")

	var createCalls atomic.Int32
	var publishCalls atomic.Int32
	var updateCalls atomic.Int32
	var finishCalls atomic.Int32

	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/me":
			_ = json.NewEncoder(w).Encode(map[string]any{"user": map[string]any{"id": 42, "username": "mustafa", "credit": 100.0}})
		case r.Method == http.MethodGet && r.URL.Path == "/users/mustafa/listings":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{
					{"id": 101, "title": "Same Item", "price": 100, "status": "active", "available": true},
					{"id": 102, "title": "Changed Item", "price": 200, "status": "active", "available": true},
					{"id": 103, "title": "Removed Item", "price": 50, "status": "active", "available": true},
				},
				"meta": map[string]any{"total": 3, "last_page": 1, "current_page": 1, "per_page": 20},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/users/42/listings/inactive":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{},
				"meta": map[string]any{"total": 0, "last_page": 1, "current_page": 1, "per_page": 20},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/listings/101":
			_ = json.NewEncoder(w).Encode(map[string]any{"id": 101, "title": "Same Item", "price": 100, "quantity": 5, "sku_number": "SKU-SAME", "status": "active"})
		case r.Method == http.MethodGet && r.URL.Path == "/listings/102":
			_ = json.NewEncoder(w).Encode(map[string]any{"id": 102, "title": "Changed Item", "price": 200, "quantity": 2, "sku_number": "SKU-UPD", "status": "active"})
		case r.Method == http.MethodGet && r.URL.Path == "/listings/103":
			_ = json.NewEncoder(w).Encode(map[string]any{"id": 103, "title": "Removed Item", "price": 50, "quantity": 1, "sku_number": "SKU-GONE", "status": "active"})
		case r.Method == http.MethodGet && r.URL.Path == "/category/39":
			_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"id": 39, "name": "Laptopi", "listing_fee": 0, "base_listing_price": 0}})
		case r.Method == http.MethodGet && r.URL.Path == "/category/18":
			_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"id": 18, "name": "Automobili", "listing_fee": 15.0, "base_listing_price": 15.0}})
		case r.Method == http.MethodPost && r.URL.Path == "/listings":
			createCalls.Add(1)
			_ = json.NewEncoder(w).Encode(map[string]any{"id": 1001, "status": "draft"})
		case r.Method == http.MethodPost && r.URL.Path == "/listings/1001/publish":
			publishCalls.Add(1)
			_ = json.NewEncoder(w).Encode(map[string]any{"id": 1001, "status": "active"})
		case r.Method == http.MethodPut && r.URL.Path == "/listings/102":
			updateCalls.Add(1)
			_ = json.NewEncoder(w).Encode(map[string]any{"id": 102, "status": "active"})
		case r.Method == http.MethodPost && r.URL.Path == "/listings/103/finish":
			finishCalls.Add(1)
			_ = json.NewEncoder(w).Encode(map[string]any{"id": 103, "status": "finished"})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer api.Close()

	gw := pik.NewClientWithOptions(port.HTTPOptions{BaseURL: api.URL, NoCache: true, RPS: 100})
	srv := NewServerWithOptions(gw, ServerOptions{EnableWrites: true})

	ctx := context.Background()
	st, ct := mcpsdk.NewInMemoryTransports()
	ss, err := srv.Connect(ctx, st, nil)
	if err != nil {
		t.Fatalf("server connect: %v", err)
	}
	defer ss.Close()

	client := mcpsdk.NewClient(&mcpsdk.Implementation{Name: "sync-test", Version: "1.0.0"}, nil)
	cs, err := client.Connect(ctx, ct, nil)
	if err != nil {
		t.Fatalf("client connect: %v", err)
	}
	defer cs.Close()

	items := []map[string]any{
		{"sku": "SKU-SAME", "title": "Same Item", "price": 100, "quantity": 5},
		{"sku": "SKU-UPD", "title": "Changed Item", "price": 175, "quantity": 4},
		{"sku": "SKU-NEW", "title": "Brand New Laptop", "category_id": 39, "price": 1200, "quantity": 1},
	}

	// 1. Default dry_run (omitted -> true): returns create/update/finish/skip diff with zero writes.
	dryRes, err := cs.CallTool(ctx, &mcpsdk.CallToolParams{
		Name: "sync_listings_catalog",
		Arguments: map[string]any{
			"items":          items,
			"publish":        true,
			"finish_missing": true,
		},
	})
	if err != nil || dryRes.IsError {
		t.Fatalf("sync_listings_catalog dry-run failed: err=%v res=%+v", err, dryRes)
	}
	if createCalls.Load() != 0 || publishCalls.Load() != 0 || updateCalls.Load() != 0 || finishCalls.Load() != 0 {
		t.Fatalf("dry-run must perform zero mutations")
	}

	var drySummary service.BulkSummary
	if err := json.Unmarshal([]byte(assertToolText(t, dryRes)), &drySummary); err != nil {
		t.Fatalf("unmarshal dry-run summary: %v", err)
	}
	if !drySummary.DryRun || drySummary.Total != 4 || drySummary.Skipped != 1 || drySummary.Succeeded != 3 || drySummary.Failed != 0 {
		t.Fatalf("unexpected dry-run summary: %+v", drySummary)
	}
	if drySummary.Items[0].Action != "skip" || drySummary.Items[1].Action != "update" || drySummary.Items[2].Action != "create" || drySummary.Items[3].Action != "finish" {
		t.Fatalf("expected skip/update/create/finish actions, got %+v", drySummary.Items)
	}
	if drySummary.Items[3].SKU != "SKU-GONE" || drySummary.Items[3].ListingID != 103 {
		t.Fatalf("expected finish item for listing 103 SKU-GONE, got %+v", drySummary.Items[3])
	}

	// 2. dry_run=false without confirm=true -> rejected (confirm_required), zero writes.
	unconfirmedRes, err := cs.CallTool(ctx, &mcpsdk.CallToolParams{
		Name: "sync_listings_catalog",
		Arguments: map[string]any{
			"items":          items,
			"dry_run":        false,
			"finish_missing": true,
		},
	})
	if err != nil || !unconfirmedRes.IsError || !strings.Contains(assertToolText(t, unconfirmedRes), "confirm=true") {
		t.Fatalf("expected confirm=true guard error, got err=%v res=%+v", err, unconfirmedRes)
	}
	if createCalls.Load() != 0 || updateCalls.Load() != 0 || finishCalls.Load() != 0 {
		t.Fatalf("unconfirmed call must perform zero mutations")
	}

	// 3. Paid-category confirmation guard: dry_run=false without confirm=true on paid category 18.
	paidRes, err := cs.CallTool(ctx, &mcpsdk.CallToolParams{
		Name: "sync_listings_catalog",
		Arguments: map[string]any{
			"items": []map[string]any{
				{"sku": "SKU-CAR", "title": "VW Golf 7", "category_id": 18, "price": 22000},
			},
			"dry_run": false,
			"publish": true,
		},
	})
	if err != nil || !paidRes.IsError {
		t.Fatalf("expected paid-category confirmation error, got err=%v res=%+v", err, paidRes)
	}
	paidMsg := assertToolText(t, paidRes)
	if !strings.Contains(paidMsg, "paid category") || !strings.Contains(paidMsg, "Automobili") || !strings.Contains(paidMsg, "confirm=true") {
		t.Fatalf("unexpected paid-category error message: %s", paidMsg)
	}
	if createCalls.Load() != 0 || publishCalls.Load() != 0 {
		t.Fatalf("paid-category guard must prevent writes")
	}

	// 4. Live execution with dry_run=false and confirm=true: applies create+publish, update, finish, skip.
	liveRes, err := cs.CallTool(ctx, &mcpsdk.CallToolParams{
		Name: "sync_listings_catalog",
		Arguments: map[string]any{
			"items":          items,
			"dry_run":        false,
			"confirm":        true,
			"publish":        true,
			"finish_missing": true,
		},
	})
	if err != nil || liveRes.IsError {
		t.Fatalf("live sync_listings_catalog failed: err=%v res=%+v", err, liveRes)
	}
	if createCalls.Load() != 1 || publishCalls.Load() != 1 || updateCalls.Load() != 1 || finishCalls.Load() != 1 {
		t.Fatalf("expected 1 create, 1 publish, 1 update, 1 finish; got create=%d publish=%d update=%d finish=%d",
			createCalls.Load(), publishCalls.Load(), updateCalls.Load(), finishCalls.Load())
	}
	var liveSummary service.BulkSummary
	if err := json.Unmarshal([]byte(assertToolText(t, liveRes)), &liveSummary); err != nil {
		t.Fatalf("unmarshal live summary: %v", err)
	}
	if liveSummary.DryRun || liveSummary.Total != 4 || liveSummary.Succeeded != 3 || liveSummary.Skipped != 1 || liveSummary.Failed != 0 {
		t.Fatalf("unexpected live summary: %+v", liveSummary)
	}

	// 5. Verify audit.jsonl recorded dry_run, confirm_required (including paid dry_run_total=15), and success.
	entries := readAuditEntries(t, filepath.Join(cfgDir, "audit.jsonl"))
	var sawDry, sawConfirmGeneric, sawConfirmPaid, sawSuccess bool
	for _, e := range entries {
		if e.Tool != "sync_listings_catalog" {
			continue
		}
		switch e.Outcome {
		case "dry_run":
			sawDry = true
		case "confirm_required":
			if e.DryRunTotal != nil && *e.DryRunTotal == 15.0 {
				sawConfirmPaid = true
			} else {
				sawConfirmGeneric = true
			}
		case "success":
			sawSuccess = true
		}
	}
	if !sawDry || !sawConfirmGeneric || !sawConfirmPaid || !sawSuccess {
		t.Fatalf("missing expected audit entries (dry=%v confirmGeneric=%v confirmPaid=%v success=%v): %+v",
			sawDry, sawConfirmGeneric, sawConfirmPaid, sawSuccess, entries)
	}
}

func TestMCPSyncListingsCatalogStopOnErrorAndFileInput(t *testing.T) {
	cfgDir := t.TempDir()
	t.Setenv("PIK_CONFIG_DIR", cfgDir)
	t.Setenv("PIK_TOKEN", "tok-sync-stop")

	var createCalls atomic.Int32
	var finishCalls atomic.Int32

	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/me":
			_ = json.NewEncoder(w).Encode(map[string]any{"user": map[string]any{"id": 42, "username": "mustafa"}})
		case r.Method == http.MethodGet && r.URL.Path == "/users/mustafa/listings":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{
					{"id": 201, "title": "Existing Missing", "price": 90, "status": "active", "available": true},
				},
				"meta": map[string]any{"total": 1, "last_page": 1, "current_page": 1, "per_page": 20},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/users/42/listings/inactive":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{},
				"meta": map[string]any{"total": 0, "last_page": 1, "current_page": 1, "per_page": 20},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/listings/201":
			_ = json.NewEncoder(w).Encode(map[string]any{"id": 201, "title": "Existing Missing", "price": 90, "sku_number": "SKU-MISSING", "status": "active"})
		case r.Method == http.MethodPost && r.URL.Path == "/listings":
			if createCalls.Add(1) == 1 {
				w.WriteHeader(http.StatusInternalServerError)
				_, _ = w.Write([]byte(`{"message":"create boom"}`))
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"id": 1002, "status": "draft"})
		case r.Method == http.MethodPost && r.URL.Path == "/listings/201/finish":
			finishCalls.Add(1)
			_ = json.NewEncoder(w).Encode(map[string]any{"id": 201, "status": "finished"})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer api.Close()

	gw := pik.NewClientWithOptions(port.HTTPOptions{BaseURL: api.URL, NoCache: true, RPS: 100, MaxRetries: 0})
	srv := NewServerWithOptions(gw, ServerOptions{EnableWrites: true})

	ctx := context.Background()
	st, ct := mcpsdk.NewInMemoryTransports()
	ss, err := srv.Connect(ctx, st, nil)
	if err != nil {
		t.Fatalf("server connect: %v", err)
	}
	defer ss.Close()

	client := mcpsdk.NewClient(&mcpsdk.Implementation{Name: "sync-stop-test", Version: "1.0.0"}, nil)
	cs, err := client.Connect(ctx, ct, nil)
	if err != nil {
		t.Fatalf("client connect: %v", err)
	}
	defer cs.Close()

	// Write a JSON catalog file to test `file` input in local mode.
	catFile := filepath.Join(t.TempDir(), "catalog.json")
	if err := os.WriteFile(catFile, []byte(`[
		{"sku":"SKU-FAIL","title":"First Create Fails","category_id":39,"price":100},
		{"sku":"SKU-SECOND","title":"Second Should Not Run","category_id":39,"price":200}
	]`), 0o600); err != nil {
		t.Fatalf("write catalog file: %v", err)
	}

	res, err := cs.CallTool(ctx, &mcpsdk.CallToolParams{
		Name: "sync_listings_catalog",
		Arguments: map[string]any{
			"file":           catFile,
			"dry_run":        false,
			"confirm":        true,
			"finish_missing": true,
			"stop_on_error":  true,
		},
	})
	if err != nil || res.IsError {
		t.Fatalf("sync_listings_catalog stop_on_error call failed: err=%v res=%+v", err, res)
	}

	var sum service.BulkSummary
	if err := json.Unmarshal([]byte(assertToolText(t, res)), &sum); err != nil {
		t.Fatalf("unmarshal summary: %v", err)
	}
	if sum.Total != 1 || sum.Failed != 1 || sum.Succeeded != 0 {
		t.Fatalf("expected stop_on_error to halt after 1st failed item, got %+v", sum)
	}
	if createCalls.Load() != 1 || finishCalls.Load() != 0 {
		t.Fatalf("expected 1 create attempt and 0 finishes after stop_on_error, got create=%d finish=%d", createCalls.Load(), finishCalls.Load())
	}

	// Validation: neither items nor file -> error.
	emptyRes, err := cs.CallTool(ctx, &mcpsdk.CallToolParams{
		Name:      "sync_listings_catalog",
		Arguments: map[string]any{},
	})
	if err != nil || !emptyRes.IsError || !strings.Contains(assertToolText(t, emptyRes), "items") {
		t.Fatalf("expected validation error when neither items nor file provided, got err=%v res=%+v", err, emptyRes)
	}

	// Validation: both items and file -> error.
	bothRes, err := cs.CallTool(ctx, &mcpsdk.CallToolParams{
		Name: "sync_listings_catalog",
		Arguments: map[string]any{
			"file":  catFile,
			"items": []map[string]any{{"sku": "SKU-1", "title": "A"}},
		},
	})
	if err != nil || !bothRes.IsError || !strings.Contains(assertToolText(t, bothRes), "not both") {
		t.Fatalf("expected mutual exclusion error when both items and file provided, got err=%v res=%+v", err, bothRes)
	}
}

func TestMCPSyncListingsCatalogOAuthScopeAndFileRestriction(t *testing.T) {
	cfgDir := t.TempDir()
	t.Setenv("PIK_CONFIG_DIR", cfgDir)

	pikAPI := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/auth/login":
			_ = json.NewEncoder(w).Encode(map[string]any{"token": "pik-tok-sync"})
		case r.Method == http.MethodGet && r.URL.Path == "/me":
			_ = json.NewEncoder(w).Encode(map[string]any{"user": map[string]any{"id": 42, "username": "mustafa"}})
		case r.Method == http.MethodGet && r.URL.Path == "/users/mustafa/listings":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{},
				"meta": map[string]any{"total": 0, "last_page": 1, "current_page": 1, "per_page": 20},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/users/42/listings/inactive":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{},
				"meta": map[string]any{"total": 0, "last_page": 1, "current_page": 1, "per_page": 20},
			})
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
		Name: "sync_listings_catalog",
		Arguments: map[string]any{
			"items": []map[string]any{{"sku": "SKU-1", "title": "Item", "category_id": 39, "price": 100}},
		},
	})
	if err != nil || !deniedRes.IsError || !strings.Contains(assertToolText(t, deniedRes), "insufficient OAuth scope") {
		t.Fatalf("expected insufficient OAuth scope error, got err=%v res=%+v", err, deniedRes)
	}

	// 2. Read+write OAuth token cannot use `file` parameter in remote mode.
	writeTok, _ := authorizeAndExchangeToken(t, ts, clientID, "read write", "read write")
	writeCS := connectMCPHTTPClient(t, ts.URL, writeTok)
	fileRes, err := writeCS.CallTool(ctx, &mcpsdk.CallToolParams{
		Name: "sync_listings_catalog",
		Arguments: map[string]any{
			"file": "/etc/passwd",
		},
	})
	if err != nil || !fileRes.IsError || !strings.Contains(assertToolText(t, fileRes), "local/stdio mode") {
		t.Fatalf("expected remote file restriction error, got err=%v res=%+v", err, fileRes)
	}

	// 3. Read+write OAuth token succeeds with structured items in dry_run.
	okRes, err := writeCS.CallTool(ctx, &mcpsdk.CallToolParams{
		Name: "sync_listings_catalog",
		Arguments: map[string]any{
			"items": []map[string]any{{"sku": "SKU-1", "title": "Remote Item", "category_id": 39, "price": 100}},
		},
	})
	if err != nil || okRes.IsError {
		t.Fatalf("expected read+write sync_listings_catalog dry-run to succeed, got err=%v res=%+v", err, okRes)
	}

	entries := readAuditEntries(t, filepath.Join(cfgDir, "audit.jsonl"))
	var sawDenied, sawDryRun bool
	for _, e := range entries {
		if e.Tool != "sync_listings_catalog" {
			continue
		}
		if e.Outcome == "denied_scope" && e.ClientID == clientID {
			sawDenied = true
		}
		if e.Outcome == "dry_run" && e.ClientID == clientID && e.UserID != "" {
			sawDryRun = true
		}
	}
	if !sawDenied || !sawDryRun {
		t.Fatalf("expected denied_scope and dry_run audit entries, got %+v", entries)
	}
}

func TestMCPSyncListingsCatalogNotRegisteredWithoutWrites(t *testing.T) {
	gw := pik.NewClientWithOptions(port.HTTPOptions{BaseURL: "http://127.0.0.1:1", NoCache: true})
	srv := NewServerWithOptions(gw, ServerOptions{EnableWrites: false})

	ctx := context.Background()
	st, ct := mcpsdk.NewInMemoryTransports()
	ss, err := srv.Connect(ctx, st, nil)
	if err != nil {
		t.Fatalf("server connect: %v", err)
	}
	defer ss.Close()

	client := mcpsdk.NewClient(&mcpsdk.Implementation{Name: "sync-nowrite", Version: "1.0.0"}, nil)
	cs, err := client.Connect(ctx, ct, nil)
	if err != nil {
		t.Fatalf("client connect: %v", err)
	}
	defer cs.Close()

	toolsRes, err := cs.ListTools(ctx, nil)
	if err != nil {
		t.Fatalf("ListTools: %v", err)
	}
	for _, tool := range toolsRes.Tools {
		if tool.Name == "sync_listings_catalog" {
			t.Fatalf("sync_listings_catalog must not be registered when EnableWrites=false")
		}
	}
}
