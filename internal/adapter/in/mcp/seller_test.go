package mcp

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/mustafaGlobal/pik-mcp/internal/adapter/out/pik"
	"github.com/mustafaGlobal/pik-mcp/internal/core/domain"
	"github.com/mustafaGlobal/pik-mcp/internal/core/port"
)

func TestMCPSellerAccountAndWriteTools(t *testing.T) {
	t.Setenv("PIK_CONFIG_DIR", t.TempDir())
	t.Setenv("PIK_TOKEN", "tok-mcp-seller")

	var deleteCalls atomic.Int32
	var imgDeleteCalls atomic.Int32
	var sponsorCalls atomic.Int32

	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/me":
			_ = json.NewEncoder(w).Encode(map[string]any{"user": map[string]any{"id": 42, "username": "mustafa", "credit": 50.0}})
		case r.Method == http.MethodGet && r.URL.Path == "/users/42/listings/hidden":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{{"id": 901, "title": "Hidden Item", "price": 100, "available": false, "status": "hidden"}},
				"meta": map[string]any{"total": 1, "last_page": 1, "current_page": 1, "per_page": 20},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/listing-limits":
			_ = json.NewEncoder(w).Encode(map[string]any{"cars": map[string]any{"limit": 3, "used": 1, "remaining": 2}})
		case r.Method == http.MethodGet && r.URL.Path == "/listing/refresh/limits":
			_ = json.NewEncoder(w).Encode(map[string]any{"free_limit": 5, "free_count": 2, "paid_count": 0, "listing_count": 2})
		case r.Method == http.MethodGet && r.URL.Path == "/categories/18/attributes":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{{"id": 7, "type": "enum", "name": "gorivo", "display_name": "Gorivo", "options": []string{"Dizel", "Benzin"}}},
			})
		case r.Method == http.MethodPost && r.URL.Path == "/listings":
			_ = json.NewEncoder(w).Encode(map[string]any{"id": 999, "status": "draft"})
		case r.Method == http.MethodPut && r.URL.Path == "/listings/999":
			_ = json.NewEncoder(w).Encode(map[string]any{"id": 999, "status": "active"})
		case r.Method == http.MethodPost && r.URL.Path == "/listings/999/publish":
			_ = json.NewEncoder(w).Encode(map[string]any{"id": 999, "status": "active"})
		case r.Method == http.MethodPost && r.URL.Path == "/listings/999/finish":
			_ = json.NewEncoder(w).Encode(map[string]any{"id": 999, "status": "finished"})
		case r.Method == http.MethodPost && r.URL.Path == "/listings/999/hide":
			_ = json.NewEncoder(w).Encode(map[string]any{"id": 999, "status": "hidden"})
		case r.Method == http.MethodPost && r.URL.Path == "/listings/999/unhide":
			_ = json.NewEncoder(w).Encode(map[string]any{"id": 999, "status": "active"})
		case r.Method == http.MethodPut && r.URL.Path == "/listings/999/refresh":
			_ = json.NewEncoder(w).Encode(map[string]any{"id": 999, "status": "active"})
		case r.Method == http.MethodDelete && r.URL.Path == "/listings/999":
			deleteCalls.Add(1)
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true})
		case r.Method == http.MethodPost && r.URL.Path == "/listings/999/image-upload":
			_ = json.NewEncoder(w).Encode(map[string]any{"images": []string{"pic.png"}})
		case r.Method == http.MethodPost && r.URL.Path == "/listings/999/image-delete":
			imgDeleteCalls.Add(1)
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true})
		case r.Method == http.MethodPost && r.URL.Path == "/listings/999/image-main":
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true})
		case r.Method == http.MethodGet && r.URL.Path == "/listings/999/sponsore/price":
			_ = json.NewEncoder(w).Encode(map[string]any{"search": 6.0, "refresh": 2.0, "locations": 4.0, "extras": 0.0, "total": 12.0})
		case r.Method == http.MethodPost && r.URL.Path == "/listings/999/sponsore":
			sponsorCalls.Add(1)
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true})
		case r.Method == http.MethodPost && r.URL.Path == "/listings/999/discount":
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true})
		case r.Method == http.MethodPost && r.URL.Path == "/listings/999/discount/finish":
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true})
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

	client := mcpsdk.NewClient(&mcpsdk.Implementation{Name: "seller-test", Version: "1.0.0"}, nil)
	cs, err := client.Connect(ctx, ct, nil)
	if err != nil {
		t.Fatalf("client connect: %v", err)
	}
	defer cs.Close()

	initRes := cs.InitializeResult()
	if !strings.Contains(initRes.Instructions, "DRAFT") {
		t.Errorf("expected write-enabled instructions to warn about DRAFT auto-publish")
	}

	toolsRes, err := cs.ListTools(ctx, nil)
	if err != nil {
		t.Fatalf("ListTools: %v", err)
	}
	if len(toolsRes.Tools) != 52 {
		t.Fatalf("expected 52 tools with EnableWrites=true, got %d", len(toolsRes.Tools))
	}

	annByName := make(map[string]*mcpsdk.ToolAnnotations, len(toolsRes.Tools))
	for _, tool := range toolsRes.Tools {
		if tool.Annotations == nil {
			t.Fatalf("tool %s missing annotations", tool.Name)
		}
		annByName[tool.Name] = tool.Annotations
	}
	for _, name := range []string{"delete_listing", "delete_listing_image", "sponsor_listing", "set_discount"} {
		a := annByName[name]
		if a.ReadOnlyHint || a.DestructiveHint == nil || !*a.DestructiveHint {
			t.Errorf("tool %s must be DestructiveHint=true, ReadOnlyHint=false: %+v", name, a)
		}
	}
	for _, name := range []string{"create_listing", "upload_listing_images", "refresh_listing", "refresh_listings_bulk", "auto_refresh_listings", "sync_listings_catalog"} {
		a := annByName[name]
		if a.ReadOnlyHint || a.IdempotentHint || (a.DestructiveHint != nil && *a.DestructiveHint) {
			t.Errorf("tool %s expected non-idempotent non-destructive write annotations: %+v", name, a)
		}
	}

	// Read-only account tools
	myRes, err := cs.CallTool(ctx, &mcpsdk.CallToolParams{Name: "list_my_listings", Arguments: map[string]any{"state": "hidden"}})
	if err != nil || myRes.IsError || !strings.Contains(assertToolText(t, myRes), "Hidden Item") {
		t.Fatalf("list_my_listings failed: err=%v res=%+v", err, myRes)
	}
	limRes, err := cs.CallTool(ctx, &mcpsdk.CallToolParams{Name: "get_listing_limits", Arguments: map[string]any{}})
	if err != nil || limRes.IsError || !strings.Contains(assertToolText(t, limRes), `"limit":3`) {
		t.Fatalf("get_listing_limits failed: err=%v res=%+v", err, limRes)
	}
	refLimRes, err := cs.CallTool(ctx, &mcpsdk.CallToolParams{Name: "get_refresh_limits", Arguments: map[string]any{}})
	if err != nil || refLimRes.IsError || !strings.Contains(assertToolText(t, refLimRes), `"free_limit":5`) {
		t.Fatalf("get_refresh_limits failed: err=%v res=%+v", err, refLimRes)
	}

	// Create + Update (DRAFT warning)
	createRes, err := cs.CallTool(ctx, &mcpsdk.CallToolParams{
		Name:      "create_listing",
		Arguments: map[string]any{"title": "Golf 6", "category_id": 18, "attrs": []string{"gorivo:benzin"}},
	})
	if err != nil || createRes.IsError || !strings.Contains(assertToolText(t, createRes), `"id":999`) {
		t.Fatalf("create_listing failed: err=%v res=%+v", err, createRes)
	}
	updRes, err := cs.CallTool(ctx, &mcpsdk.CallToolParams{
		Name:      "update_listing",
		Arguments: map[string]any{"id": 999, "title": "Golf 6 1.4"},
	})
	if err != nil || updRes.IsError {
		t.Fatalf("update_listing failed: err=%v res=%+v", err, updRes)
	}
	var updMut domain.ListingMutationResult
	_ = json.Unmarshal([]byte(assertToolText(t, updRes)), &updMut)
	if updMut.Warning == "" {
		t.Errorf("expected update_listing to surface DRAFT auto-publish warning")
	}

	// Confirmation guards: delete_listing, delete_listing_image, sponsor_listing
	delNoConfirm, _ := cs.CallTool(ctx, &mcpsdk.CallToolParams{Name: "delete_listing", Arguments: map[string]any{"id": 999}})
	if !delNoConfirm.IsError || deleteCalls.Load() != 0 {
		t.Fatalf("delete_listing without confirm=true must fail without hitting API")
	}
	delOK, _ := cs.CallTool(ctx, &mcpsdk.CallToolParams{Name: "delete_listing", Arguments: map[string]any{"id": 999, "confirm": true}})
	if delOK.IsError || deleteCalls.Load() != 1 {
		t.Fatalf("delete_listing with confirm=true failed: %+v", delOK)
	}

	imgDelNoConfirm, _ := cs.CallTool(ctx, &mcpsdk.CallToolParams{Name: "delete_listing_image", Arguments: map[string]any{"id": 999, "image_id": "img-1"}})
	if !imgDelNoConfirm.IsError || imgDeleteCalls.Load() != 0 {
		t.Fatalf("delete_listing_image without confirm=true must fail")
	}
	imgDelOK, _ := cs.CallTool(ctx, &mcpsdk.CallToolParams{Name: "delete_listing_image", Arguments: map[string]any{"id": 999, "image_id": "img-1", "confirm": true}})
	if imgDelOK.IsError || imgDeleteCalls.Load() != 1 {
		t.Fatalf("delete_listing_image with confirm=true failed: %+v", imgDelOK)
	}

	spNoConfirm, _ := cs.CallTool(ctx, &mcpsdk.CallToolParams{Name: "sponsor_listing", Arguments: map[string]any{"id": 999, "type": 1, "days": 7}})
	if !spNoConfirm.IsError || !strings.Contains(assertToolText(t, spNoConfirm), "12.00 KM") || sponsorCalls.Load() != 0 {
		t.Fatalf("sponsor_listing without confirm=true must return price check and abort: %+v", spNoConfirm)
	}
	spBadTotal, _ := cs.CallTool(ctx, &mcpsdk.CallToolParams{Name: "sponsor_listing", Arguments: map[string]any{"id": 999, "type": 1, "days": 7, "confirm": true, "expected_total": 5.0}})
	if !spBadTotal.IsError || sponsorCalls.Load() != 0 {
		t.Fatalf("sponsor_listing with mismatched expected_total must abort")
	}
	spOK, _ := cs.CallTool(ctx, &mcpsdk.CallToolParams{Name: "sponsor_listing", Arguments: map[string]any{"id": 999, "type": 1, "days": 7, "confirm": true, "expected_total": 12.0}})
	if spOK.IsError || sponsorCalls.Load() != 1 {
		t.Fatalf("sponsor_listing with confirm=true failed: %+v", spOK)
	}

	// Upload image + set main + lifecycle + discount
	imgFile := filepath.Join(t.TempDir(), "pic.png")
	_ = os.WriteFile(imgFile, []byte{0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A}, 0o600)
	upRes, _ := cs.CallTool(ctx, &mcpsdk.CallToolParams{Name: "upload_listing_images", Arguments: map[string]any{"id": 999, "sources": []string{imgFile}}})
	if upRes.IsError {
		t.Fatalf("upload_listing_images failed: %s", assertToolText(t, upRes))
	}
	for _, call := range []struct {
		name string
		args map[string]any
	}{
		{"publish_listing", map[string]any{"id": 999}},
		{"finish_listing", map[string]any{"id": 999}},
		{"hide_listing", map[string]any{"id": 999}},
		{"unhide_listing", map[string]any{"id": 999}},
		{"refresh_listing", map[string]any{"id": 999}},
		{"set_main_listing_image", map[string]any{"id": 999, "image_id": "img-2"}},
		{"set_discount", map[string]any{"id": 999, "price": 5000, "days": 7, "confirm": true}},
		{"finish_discount", map[string]any{"id": 999}},
	} {
		r, err := cs.CallTool(ctx, &mcpsdk.CallToolParams{Name: call.name, Arguments: call.args})
		if err != nil || r.IsError {
			t.Errorf("%s failed: err=%v res=%+v", call.name, err, r)
		}
	}
}

func TestMCPStdioEnableWritesFlagAndEnv(t *testing.T) {
	binPath := filepath.Join(t.TempDir(), "pik")
	build := exec.Command("go", "build", "-o", binPath, "github.com/mustafaGlobal/pik-mcp/cmd/pik")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("go build ./cmd/pik failed: %v\n%s", err, out)
	}

	ctx := context.Background()
	for _, tc := range []struct {
		name string
		args []string
		env  []string
	}{
		{name: "flag", args: []string{"mcp", "--enable-writes"}},
		{name: "env", args: []string{"mcp"}, env: []string{"PIK_MCP_ENABLE_WRITES=1"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cmd := exec.Command(binPath, tc.args...)
			cmd.Env = append(os.Environ(), tc.env...)
			client := mcpsdk.NewClient(&mcpsdk.Implementation{Name: "writes-smoke", Version: "1.0.0"}, nil)
			cs, err := client.Connect(ctx, &mcpsdk.CommandTransport{Command: cmd}, nil)
			if err != nil {
				t.Fatalf("connect stdio subprocess: %v", err)
			}
			defer cs.Close()
			toolsRes, err := cs.ListTools(ctx, nil)
			if err != nil {
				t.Fatalf("ListTools: %v", err)
			}
			if len(toolsRes.Tools) != 52 {
				t.Fatalf("expected 52 tools with %s, got %d", tc.name, len(toolsRes.Tools))
			}
		})
	}
}
