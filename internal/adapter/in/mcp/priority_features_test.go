package mcp

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/mustafaGlobal/pik-mcp/internal/adapter/out/pik"
	"github.com/mustafaGlobal/pik-mcp/internal/core/domain"
	"github.com/mustafaGlobal/pik-mcp/internal/core/port"
	"github.com/mustafaGlobal/pik-mcp/internal/core/service"
)

func TestMCPPriority1And2Features(t *testing.T) {
	t.Setenv("PIK_CONFIG_DIR", t.TempDir())
	t.Setenv("PIK_TOKEN", "tok-priority-test")

	var createCalls atomic.Int32
	var publishCalls atomic.Int32
	var updateCalls atomic.Int32
	var discountCalls atomic.Int32
	var refreshCalls atomic.Int32

	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/me":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"user": map[string]any{
					"id":       42,
					"username": "mustafa",
					"credit":   8.5,
					"shop": map[string]any{
						"package": "Gold",
						"ends_at": "2099-01-01T00:00:00Z",
					},
				},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/users/platinumshop":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":                777,
				"type":              "shop",
				"username":          "platinumshop",
				"avg_response_time": 12,
				"medals":            []string{"platinum_shop", "verified_phone"},
				"feedbacks":         map[string]any{"positive": 320, "negative": 1, "total": 321},
				"location":          map[string]any{"city_id": 120, "name": "Tuzla", "lat": "44.538", "lon": "18.676"},
				"shop": map[string]any{
					"package":       "Platinum",
					"registered":    true,
					"business_name": "Platinum Auto d.o.o.",
					"web":           "https://platinum.example.ba",
					"ends_at":       1900000000,
				},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/category/18":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": map[string]any{
					"id":                 18,
					"name":               "Automobili",
					"brand_required":     true,
					"model_required":     true,
					"show_condition":     true,
					"show_price":         true,
					"listing_fee":        70.0,
					"base_listing_price": 18.0,
				},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/categories/18/attributes":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{
					{"id": 7, "type": "enum", "name": "gorivo", "display_name": "Gorivo", "input_type": "select", "options": []string{"Dizel", "Benzin"}, "required": true},
				},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/listings/500":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":          500,
				"title":       "Golf 7",
				"category_id": 18,
				"price":       15000.0,
				"status":      "draft",
			})
		case r.Method == http.MethodGet && r.URL.Path == "/listings/501":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":          501,
				"title":       "ThinkPad T14",
				"category_id": 39,
				"price":       1000.0,
				"status":      "active",
			})
		case r.Method == http.MethodGet && r.URL.Path == "/users/mustafa/listings":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{
					{"id": 501, "title": "ThinkPad T14", "category_id": 39, "price": 1000.0, "available": true, "status": "active", "date": 1700000000},
					{"id": 502, "title": "ThinkPad X1", "category_id": 39, "price": 2000.0, "available": true, "status": "active", "date": 1700000500},
				},
				"meta": map[string]any{"total": 2, "last_page": 1, "current_page": 1, "per_page": 20},
			})
		case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/users/42/listings/"):
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{},
				"meta": map[string]any{"total": 1, "last_page": 1, "current_page": 1, "per_page": 20},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/listing-limits":
			_ = json.NewEncoder(w).Encode(map[string]any{"cars": map[string]any{"limit": 3, "used": 3, "remaining": 0}})
		case r.Method == http.MethodGet && r.URL.Path == "/listing/refresh/limits":
			_ = json.NewEncoder(w).Encode(map[string]any{"free_limit": 5, "free_count": 2, "paid_count": 0, "listing_count": 2})
		case r.Method == http.MethodPost && r.URL.Path == "/listings":
			createCalls.Add(1)
			_ = json.NewEncoder(w).Encode(map[string]any{"id": 500, "status": "draft"})
		case r.Method == http.MethodPost && r.URL.Path == "/listings/500/publish":
			publishCalls.Add(1)
			_ = json.NewEncoder(w).Encode(map[string]any{"id": 500, "status": "active"})
		case r.Method == http.MethodPut && strings.HasPrefix(r.URL.Path, "/listings/"):
			if strings.HasSuffix(r.URL.Path, "/refresh") {
				refreshCalls.Add(1)
				_ = json.NewEncoder(w).Encode(map[string]any{"status": "active"})
				return
			}
			updateCalls.Add(1)
			_ = json.NewEncoder(w).Encode(map[string]any{"status": "active"})
		case r.Method == http.MethodPost && r.URL.Path == "/listings/501/discount":
			discountCalls.Add(1)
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
	client := mcpsdk.NewClient(&mcpsdk.Implementation{Name: "priority-test", Version: "1.0.0"}, nil)
	cs, err := client.Connect(ctx, ct, nil)
	if err != nil {
		t.Fatalf("client connect: %v", err)
	}
	defer cs.Close()

	// 1. Public get_user_profile
	profRes, err := cs.CallTool(ctx, &mcpsdk.CallToolParams{
		Name:      "get_user_profile",
		Arguments: map[string]any{"username": "platinumshop"},
	})
	if err != nil || profRes.IsError {
		t.Fatalf("get_user_profile failed: err=%v res=%+v", err, profRes)
	}
	var prof domain.UserProfile
	_ = json.Unmarshal([]byte(assertToolText(t, profRes)), &prof)
	if prof.Shop == nil || prof.Shop.Package != "Platinum" || prof.Feedbacks == nil || prof.Feedbacks.Positive != 320 {
		t.Fatalf("unexpected public profile: %+v", prof)
	}

	// 2. validate_listing_draft
	valRes, err := cs.CallTool(ctx, &mcpsdk.CallToolParams{
		Name:      "validate_listing_draft",
		Arguments: map[string]any{"title": "Golf 7", "category_id": 18},
	})
	if err != nil || valRes.IsError {
		t.Fatalf("validate_listing_draft failed: err=%v res=%+v", err, valRes)
	}
	var draft domain.DraftValidationResult
	_ = json.Unmarshal([]byte(assertToolText(t, valRes)), &draft)
	if draft.Valid || !draft.Fee.IsPaid || !draft.RequiresConfirm || len(draft.MissingRequiredAttributes) != 1 {
		t.Fatalf("unexpected draft validation result: %+v", draft)
	}

	// 3. Paid category confirmation guards (create, publish, update)
	crNoConf, _ := cs.CallTool(ctx, &mcpsdk.CallToolParams{
		Name:      "create_listing",
		Arguments: map[string]any{"title": "Golf 7", "category_id": 18},
	})
	if !crNoConf.IsError || createCalls.Load() != 0 || !strings.Contains(assertToolText(t, crNoConf), "confirm=true") {
		t.Fatalf("paid create_listing without confirm must fail: %+v", crNoConf)
	}
	crOK, _ := cs.CallTool(ctx, &mcpsdk.CallToolParams{
		Name:      "create_listing",
		Arguments: map[string]any{"title": "Golf 7", "category_id": 18, "confirm": true},
	})
	if crOK.IsError || createCalls.Load() != 1 {
		t.Fatalf("paid create_listing with confirm=true failed: %+v", crOK)
	}

	pubNoConf, _ := cs.CallTool(ctx, &mcpsdk.CallToolParams{
		Name:      "publish_listing",
		Arguments: map[string]any{"id": 500},
	})
	if !pubNoConf.IsError || publishCalls.Load() != 0 {
		t.Fatalf("paid publish_listing without confirm must fail: %+v", pubNoConf)
	}
	pubOK, _ := cs.CallTool(ctx, &mcpsdk.CallToolParams{
		Name:      "publish_listing",
		Arguments: map[string]any{"id": 500, "confirm": true},
	})
	if pubOK.IsError || publishCalls.Load() != 1 {
		t.Fatalf("paid publish_listing with confirm=true failed: %+v", pubOK)
	}

	updNoConf, _ := cs.CallTool(ctx, &mcpsdk.CallToolParams{
		Name:      "update_listing",
		Arguments: map[string]any{"id": 501, "category_id": 18},
	})
	if !updNoConf.IsError || updateCalls.Load() != 0 {
		t.Fatalf("update_listing to paid category without confirm must fail: %+v", updNoConf)
	}

	// 4. set_discount confirmation guard
	discNoConf, _ := cs.CallTool(ctx, &mcpsdk.CallToolParams{
		Name:      "set_discount",
		Arguments: map[string]any{"id": 501, "price": 890, "days": 7},
	})
	if !discNoConf.IsError || discountCalls.Load() != 0 || !strings.Contains(assertToolText(t, discNoConf), "confirm=true") {
		t.Fatalf("set_discount without confirm=true must fail: %+v", discNoConf)
	}
	discOK, _ := cs.CallTool(ctx, &mcpsdk.CallToolParams{
		Name:      "set_discount",
		Arguments: map[string]any{"id": 501, "price": 890, "days": 7, "confirm": true},
	})
	if discOK.IsError || discountCalls.Load() != 1 {
		t.Fatalf("set_discount with confirm=true failed: %+v", discOK)
	}

	// 5. get_account_overview
	ovRes, err := cs.CallTool(ctx, &mcpsdk.CallToolParams{
		Name:      "get_account_overview",
		Arguments: map[string]any{},
	})
	if err != nil || ovRes.IsError {
		t.Fatalf("get_account_overview failed: err=%v res=%+v", err, ovRes)
	}
	var ov domain.AccountOverview
	_ = json.Unmarshal([]byte(assertToolText(t, ovRes)), &ov)
	if ov.Inventory.Active != 2 || ov.Refresh == nil || ov.Refresh.FreeRemaining != 3 || len(ov.Alerts) == 0 {
		t.Fatalf("unexpected account overview: %+v", ov)
	}

	// 6. refresh_listings_bulk: dry-run then live with limit=1
	rbDry, err := cs.CallTool(ctx, &mcpsdk.CallToolParams{
		Name:      "refresh_listings_bulk",
		Arguments: map[string]any{"limit": 1},
	})
	if err != nil || rbDry.IsError || refreshCalls.Load() != 0 {
		t.Fatalf("refresh_listings_bulk dry-run failed: err=%v res=%+v calls=%d", err, rbDry, refreshCalls.Load())
	}
	rbLive, err := cs.CallTool(ctx, &mcpsdk.CallToolParams{
		Name:      "refresh_listings_bulk",
		Arguments: map[string]any{"limit": 1, "confirm": true},
	})
	if err != nil || rbLive.IsError || refreshCalls.Load() != 1 {
		t.Fatalf("refresh_listings_bulk live failed: err=%v res=%+v calls=%d", err, rbLive, refreshCalls.Load())
	}

	// 7. update_prices_bulk: dry-run preview then live -10%
	beforeUpdates := updateCalls.Load()
	bpDry, err := cs.CallTool(ctx, &mcpsdk.CallToolParams{
		Name:      "update_prices_bulk",
		Arguments: map[string]any{"category_id": 39, "mode": "percent", "amount": -10},
	})
	if err != nil || bpDry.IsError || updateCalls.Load() != beforeUpdates {
		t.Fatalf("update_prices_bulk dry-run failed: err=%v res=%+v", err, bpDry)
	}
	var drySum service.BulkSummary
	_ = json.Unmarshal([]byte(assertToolText(t, bpDry)), &drySum)
	if !drySum.DryRun || drySum.Succeeded != 2 || drySum.Items[0].NewPrice == nil || *drySum.Items[0].NewPrice != 900 {
		t.Fatalf("unexpected dry-run price summary: %+v", drySum)
	}

	bpLive, err := cs.CallTool(ctx, &mcpsdk.CallToolParams{
		Name:      "update_prices_bulk",
		Arguments: map[string]any{"ids": []int{501}, "mode": "fixed", "amount": -100, "confirm": true},
	})
	if err != nil || bpLive.IsError || updateCalls.Load() != beforeUpdates+1 {
		t.Fatalf("update_prices_bulk live failed: err=%v res=%+v", err, bpLive)
	}
}
