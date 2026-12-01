package mcp

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/mustafaGlobal/pik-mcp/internal/adapter/out/pik"
	"github.com/mustafaGlobal/pik-mcp/internal/core/port"
	"github.com/mustafaGlobal/pik-mcp/internal/core/service"
)

func TestMCPCloneAndRelistTools(t *testing.T) {
	cfgDir := t.TempDir()
	t.Setenv("PIK_CONFIG_DIR", cfgDir)
	t.Setenv("PIK_TOKEN", "tok-mcp-clone")
	t.Setenv("XDG_CACHE_HOME", t.TempDir())

	var createCalls atomic.Int32
	var uploadCalls atomic.Int32
	var publishCalls atomic.Int32
	var unhideCalls atomic.Int32

	tinyJPEG := []byte{0xFF, 0xD8, 0xFF, 0xE0, 0x00, 0x10, 'J', 'F', 'I', 'F', 0x00, 0x01, 0x01, 0x00, 0x00, 0x01, 0x00, 0x01, 0x00, 0x00, 0xFF, 0xD9}

	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/img/a.jpg":
			w.Header().Set("Content-Type", "image/jpeg")
			_, _ = w.Write(tinyJPEG)
		case r.Method == http.MethodGet && r.URL.Path == "/listings/101":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":          101,
				"title":       "Golf 7 Paid",
				"category_id": 18,
				"category":    map[string]any{"id": 18, "name": "Automobili"},
				"price":       20000,
				"show_price":  true,
				"status":      "expired",
				"state":       "used",
				"images":      []string{srv.URL + "/img/a.jpg"},
				"attributes": []map[string]any{
					{"id": 7, "attr_code": "gorivo", "type": "string", "value": "Dizel"},
				},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/listings/102":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":          102,
				"title":       "Free Keyboard",
				"category_id": 20,
				"category":    map[string]any{"id": 20, "name": "Racunari"},
				"price":       80,
				"show_price":  true,
				"status":      "finished",
				"state":       "used",
			})
		case r.Method == http.MethodGet && r.URL.Path == "/listings/103":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":          103,
				"title":       "Hidden Mouse",
				"category_id": 20,
				"category":    map[string]any{"id": 20, "name": "Racunari"},
				"price":       40,
				"show_price":  true,
				"status":      "hidden",
				"state":       "new",
			})
		case r.Method == http.MethodGet && r.URL.Path == "/category/18":
			_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"id": 18, "name": "Automobili", "listing_fee": 15.0}})
		case r.Method == http.MethodGet && r.URL.Path == "/category/20":
			_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"id": 20, "name": "Racunari", "listing_fee": 0}})
		case r.Method == http.MethodGet && r.URL.Path == "/categories/18/attributes":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{
					{"id": 7, "type": "enum", "name": "gorivo", "display_name": "Gorivo", "options": []string{"Dizel", "Benzin"}},
				},
			})
		case r.Method == http.MethodPost && r.URL.Path == "/listings":
			id := 8000 + int(createCalls.Add(1))
			_ = json.NewEncoder(w).Encode(map[string]any{"id": id, "status": "draft"})
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/image-upload"):
			uploadCalls.Add(1)
			_ = json.NewEncoder(w).Encode(map[string]any{"images": []string{"uploaded.jpg"}})
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/publish"):
			publishCalls.Add(1)
			_ = json.NewEncoder(w).Encode(map[string]any{"id": 8001, "status": "active"})
		case r.Method == http.MethodPost && r.URL.Path == "/listings/103/unhide":
			unhideCalls.Add(1)
			_ = json.NewEncoder(w).Encode(map[string]any{"id": 103, "status": "active"})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	gw := pik.NewClientWithOptions(port.HTTPOptions{
		BaseURL:     srv.URL,
		NoCache:     true,
		RPS:         200,
		Concurrency: 4,
	})

	ctx := context.Background()

	// 0. Not registered when EnableWrites=false.
	roServer := NewServer(gw)
	roClient := mcpsdk.NewClient(&mcpsdk.Implementation{Name: "test-ro", Version: "1"}, nil)
	t1, t2 := mcpsdk.NewInMemoryTransports()
	if _, err := roServer.Connect(ctx, t1, nil); err != nil {
		t.Fatalf("ro connect: %v", err)
	}
	roCS, err := roClient.Connect(ctx, t2, nil)
	if err != nil {
		t.Fatalf("ro client connect: %v", err)
	}
	defer roCS.Close()
	roTools, err := roCS.ListTools(ctx, nil)
	if err != nil {
		t.Fatalf("ro ListTools: %v", err)
	}
	for _, tool := range roTools.Tools {
		if tool.Name == "clone_listing" || tool.Name == "relist_listing" {
			t.Fatalf("tool %q must not be registered without EnableWrites", tool.Name)
		}
	}

	// Connect with EnableWrites=true.
	rwServer := NewServerWithOptions(gw, ServerOptions{EnableWrites: true})
	rwClient := mcpsdk.NewClient(&mcpsdk.Implementation{Name: "test-rw", Version: "1"}, nil)
	t3, t4 := mcpsdk.NewInMemoryTransports()
	if _, err := rwServer.Connect(ctx, t3, nil); err != nil {
		t.Fatalf("rw connect: %v", err)
	}
	cs, err := rwClient.Connect(ctx, t4, nil)
	if err != nil {
		t.Fatalf("rw client connect: %v", err)
	}
	defer cs.Close()

	// 1. clone_listing dry_run on paid category.
	dryRes, err := cs.CallTool(ctx, &mcpsdk.CallToolParams{
		Name: "clone_listing",
		Arguments: map[string]any{
			"source_id":   101,
			"title":       "Golf 7 Cloned",
			"price":       19500,
			"attrs":       []string{"gorivo:Benzin"},
			"copy_images": true,
			"dry_run":     true,
		},
	})
	if err != nil || dryRes.IsError {
		t.Fatalf("clone_listing dry_run failed: err=%v res=%+v", err, dryRes)
	}
	var cloneDry service.CloneListingResult
	if err := json.Unmarshal([]byte(assertToolText(t, dryRes)), &cloneDry); err != nil {
		t.Fatalf("unmarshal clone dry-run: %v", err)
	}
	if !cloneDry.DryRun || !cloneDry.Fee.IsPaid || cloneDry.Fee.EstimatedFee != 15.0 {
		t.Fatalf("unexpected clone dry-run: %+v", cloneDry)
	}
	if createCalls.Load() != 0 {
		t.Fatalf("dry_run mutated PIK")
	}

	// 2. clone_listing live on paid category without confirm=true is blocked.
	blockPaid, err := cs.CallTool(ctx, &mcpsdk.CallToolParams{
		Name:      "clone_listing",
		Arguments: map[string]any{"source_id": 101},
	})
	if err != nil || !blockPaid.IsError {
		t.Fatalf("expected confirm_required error for paid category clone, got err=%v res=%+v", err, blockPaid)
	}

	// 3. clone_listing live on free category with publish=true without confirm=true is blocked.
	blockPub, err := cs.CallTool(ctx, &mcpsdk.CallToolParams{
		Name:      "clone_listing",
		Arguments: map[string]any{"source_id": 102, "publish": true},
	})
	if err != nil || !blockPub.IsError {
		t.Fatalf("expected confirm_required error for publish=true clone, got err=%v res=%+v", err, blockPub)
	}

	// 4. clone_listing live on paid category with copy_images=true, publish=true, confirm=true succeeds.
	liveClone, err := cs.CallTool(ctx, &mcpsdk.CallToolParams{
		Name: "clone_listing",
		Arguments: map[string]any{
			"source_id":   101,
			"copy_images": true,
			"publish":     true,
			"confirm":     true,
		},
	})
	if err != nil || liveClone.IsError {
		t.Fatalf("clone_listing live failed: err=%v res=%+v", err, liveClone)
	}
	if createCalls.Load() != 1 || uploadCalls.Load() != 1 || publishCalls.Load() != 1 {
		t.Fatalf("expected 1 create, 1 upload, 1 publish; got %d/%d/%d", createCalls.Load(), uploadCalls.Load(), publishCalls.Load())
	}

	// 5. relist_listing dry_run on expired paid listing.
	relistDry, err := cs.CallTool(ctx, &mcpsdk.CallToolParams{
		Name:      "relist_listing",
		Arguments: map[string]any{"id": 101, "dry_run": true},
	})
	if err != nil || relistDry.IsError {
		t.Fatalf("relist_listing dry_run failed: err=%v res=%+v", err, relistDry)
	}

	// 6. relist_listing live on expired paid listing without confirm=true is blocked.
	relistBlock, err := cs.CallTool(ctx, &mcpsdk.CallToolParams{
		Name:      "relist_listing",
		Arguments: map[string]any{"id": 101},
	})
	if err != nil || !relistBlock.IsError {
		t.Fatalf("expected confirm_required error for paid relist, got err=%v res=%+v", err, relistBlock)
	}

	// 7. relist_listing live on expired paid listing with confirm=true succeeds.
	relistLive, err := cs.CallTool(ctx, &mcpsdk.CallToolParams{
		Name:      "relist_listing",
		Arguments: map[string]any{"id": 101, "confirm": true},
	})
	if err != nil || relistLive.IsError {
		t.Fatalf("relist_listing live failed: err=%v res=%+v", err, relistLive)
	}
	if createCalls.Load() != 2 || uploadCalls.Load() != 2 || publishCalls.Load() != 2 {
		t.Fatalf("expected 2 creates/uploads/publishes; got %d/%d/%d", createCalls.Load(), uploadCalls.Load(), publishCalls.Load())
	}

	// 8. relist_listing on hidden listing unhides directly without confirm=true.
	relistHidden, err := cs.CallTool(ctx, &mcpsdk.CallToolParams{
		Name:      "relist_listing",
		Arguments: map[string]any{"id": 103},
	})
	if err != nil || relistHidden.IsError {
		t.Fatalf("relist_listing hidden failed: err=%v res=%+v", err, relistHidden)
	}
	if unhideCalls.Load() != 1 {
		t.Fatalf("expected 1 unhide call, got %d", unhideCalls.Load())
	}

	// 9. Verify audit.jsonl captured dry_run, confirm_required (with dry_run_total=15), and success.
	entries := readAuditEntries(t, filepath.Join(cfgDir, "audit.jsonl"))
	var foundPaidCloneConfirm, foundPaidRelistConfirm, foundCloneSuccess, foundRelistSuccess bool
	for _, e := range entries {
		if e.Tool == "clone_listing" && e.Outcome == "confirm_required" && e.DryRunTotal != nil && *e.DryRunTotal == 15.0 {
			foundPaidCloneConfirm = true
		}
		if e.Tool == "relist_listing" && e.Outcome == "confirm_required" && e.DryRunTotal != nil && *e.DryRunTotal == 15.0 {
			foundPaidRelistConfirm = true
		}
		if e.Tool == "clone_listing" && e.Outcome == "success" && e.ListingID == 8001 {
			foundCloneSuccess = true
		}
		if e.Tool == "relist_listing" && e.Outcome == "success" && e.ListingID == 8002 {
			foundRelistSuccess = true
		}
	}
	if !foundPaidCloneConfirm || !foundPaidRelistConfirm || !foundCloneSuccess || !foundRelistSuccess {
		t.Fatalf("missing expected audit.jsonl entries: paidCloneConfirm=%v paidRelistConfirm=%v cloneSuccess=%v relistSuccess=%v\nentries=%+v",
			foundPaidCloneConfirm, foundPaidRelistConfirm, foundCloneSuccess, foundRelistSuccess, entries)
	}
}
