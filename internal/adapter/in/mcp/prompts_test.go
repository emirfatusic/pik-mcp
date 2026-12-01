package mcp

import (
	"context"
	"regexp"
	"strings"
	"testing"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestMCPPromptsListAndGet(t *testing.T) {
	ctx := context.Background()
	s := NewServer(&stubGateway{})
	t1, t2 := mcpsdk.NewInMemoryTransports()
	ss, err := s.Connect(ctx, t1, nil)
	if err != nil {
		t.Fatalf("server connect: %v", err)
	}
	defer ss.Close()

	client := mcpsdk.NewClient(&mcpsdk.Implementation{Name: "prompts-test", Version: "1.0.0"}, nil)
	cs, err := client.Connect(ctx, t2, nil)
	if err != nil {
		t.Fatalf("client connect: %v", err)
	}
	defer cs.Close()

	// Collect all registered tool names so we can assert prompts only reference real tools.
	toolsRes, err := cs.ListTools(ctx, nil)
	if err != nil {
		t.Fatalf("ListTools: %v", err)
	}
	registeredTools := make(map[string]bool, len(toolsRes.Tools))
	for _, tool := range toolsRes.Tools {
		registeredTools[tool.Name] = true
	}

	// 1. Verify prompts/list metadata and arguments.
	listRes, err := cs.ListPrompts(ctx, nil)
	if err != nil {
		t.Fatalf("ListPrompts: %v", err)
	}

	wantPrompts := map[string][]struct {
		name     string
		required bool
	}{
		"hunt_deals": {
			{name: "category", required: true},
			{name: "location", required: false},
			{name: "budget_km", required: false},
			{name: "notes", required: false},
		},
		"audit_my_listings": {
			{name: "state", required: false},
		},
		"draft_new_listing": {
			{name: "item_description", required: true},
			{name: "location", required: false},
		},
		"setup_price_watch": {
			{name: "query_description", required: true},
			{name: "min_discount", required: false},
		},
	}

	if len(listRes.Prompts) != len(wantPrompts) {
		t.Fatalf("ListPrompts returned %d prompts, want %d", len(listRes.Prompts), len(wantPrompts))
	}

	byName := make(map[string]*mcpsdk.Prompt, len(listRes.Prompts))
	for _, p := range listRes.Prompts {
		byName[p.Name] = p
	}
	for name, wantArgs := range wantPrompts {
		p, ok := byName[name]
		if !ok {
			t.Fatalf("missing prompt %q in ListPrompts", name)
		}
		if strings.TrimSpace(p.Description) == "" {
			t.Errorf("prompt %q has empty description", name)
		}
		if len(p.Arguments) != len(wantArgs) {
			t.Fatalf("prompt %q has %d arguments, want %d", name, len(p.Arguments), len(wantArgs))
		}
		for i, wa := range wantArgs {
			got := p.Arguments[i]
			if got.Name != wa.name || got.Required != wa.required {
				t.Errorf("prompt %q arg[%d] = (%q, required=%v), want (%q, required=%v)",
					name, i, got.Name, got.Required, wa.name, wa.required)
			}
			if strings.TrimSpace(got.Description) == "" {
				t.Errorf("prompt %q arg %q has empty description", name, got.Name)
			}
		}
	}

	// Known non-tool backticked field/parameter tokens that may appear in prompt instructions.
	allowedNonToolTokens := map[string]bool{
		"category_id":     true,
		"city_id":         true,
		"canton_id":       true,
		"brand_id":        true,
		"model_id":        true,
		"price":           true,
		"state":           true,
		"verified_active": true,
		"created_at":      true,
		"id_or_url":       true,
	}
	backtickIdentRe := regexp.MustCompile("`([a-z][a-z0-9_]+)`")

	// 2. Verify prompts/get renders structured messages referencing only real registered tools.
	cases := []struct {
		name           string
		args           map[string]string
		wantSubstrings []string
		wantTools      []string
	}{
		{
			name: "hunt_deals",
			args: map[string]string{
				"category":  "Automobili",
				"location":  "Sarajevo",
				"budget_km": "18000",
				"notes":     "dizel, 2016+, do 200000 km",
			},
			wantSubstrings: []string{"Automobili", "Sarajevo", "18000", "dizel, 2016+"},
			wantTools:      []string{"find_category", "list_cities", "find_deals", "get_listings_batch", "compare_listings"},
		},
		{
			name:           "audit_my_listings",
			args:           map[string]string{},
			wantSubstrings: []string{`"active"`},
			wantTools:      []string{"get_account_overview", "list_my_listings", "suggest_listing_price"},
		},
		{
			name:           "audit_my_listings",
			args:           map[string]string{"state": "expired"},
			wantSubstrings: []string{`"expired"`},
			wantTools:      []string{"get_account_overview", "list_my_listings", "suggest_listing_price"},
		},
		{
			name: "draft_new_listing",
			args: map[string]string{
				"item_description": "MacBook Pro 14 M3 16GB/512GB, odlicno stanje",
				"location":         "Tuzla",
			},
			wantSubstrings: []string{"MacBook Pro 14 M3", "Tuzla"},
			wantTools:      []string{"suggest_category", "get_category", "list_attributes", "suggest_listing_price", "validate_listing_draft"},
		},
		{
			name: "setup_price_watch",
			args: map[string]string{
				"query_description": "ThinkPad T14 16GB RAM u Sarajevu do 900 KM",
				"min_discount":      "15%",
			},
			wantSubstrings: []string{"ThinkPad T14", "15%"},
			wantTools:      []string{"find_category", "search_listings", "watch_add", "watch_run"},
		},
	}

	for _, tc := range cases {
		res, err := cs.GetPrompt(ctx, &mcpsdk.GetPromptParams{
			Name:      tc.name,
			Arguments: tc.args,
		})
		if err != nil {
			t.Fatalf("GetPrompt(%s, %v) failed: %v", tc.name, tc.args, err)
		}
		if strings.TrimSpace(res.Description) == "" {
			t.Errorf("GetPrompt(%s) returned empty description", tc.name)
		}
		if len(res.Messages) == 0 {
			t.Fatalf("GetPrompt(%s) returned no messages", tc.name)
		}
		var fullText strings.Builder
		for i, msg := range res.Messages {
			if msg.Role != "user" {
				t.Errorf("GetPrompt(%s) message[%d] role = %q, want %q", tc.name, i, msg.Role, "user")
			}
			tcContent, ok := msg.Content.(*mcpsdk.TextContent)
			if !ok {
				t.Fatalf("GetPrompt(%s) message[%d] content type = %T, want *TextContent", tc.name, i, msg.Content)
			}
			if strings.TrimSpace(tcContent.Text) == "" {
				t.Errorf("GetPrompt(%s) message[%d] has empty text", tc.name, i)
			}
			fullText.WriteString(tcContent.Text)
			fullText.WriteByte('\n')
		}
		rendered := fullText.String()

		for _, sub := range tc.wantSubstrings {
			if !strings.Contains(rendered, sub) {
				t.Errorf("GetPrompt(%s) output missing substring %q:\n%s", tc.name, sub, rendered)
			}
		}
		for _, toolName := range tc.wantTools {
			if !registeredTools[toolName] {
				t.Fatalf("test expected tool %q which is not registered", toolName)
			}
			if !strings.Contains(rendered, "`"+toolName+"`") {
				t.Errorf("GetPrompt(%s) output missing tool reference `%s`:\n%s", tc.name, toolName, rendered)
			}
		}

		// Verify every backticked snake_case identifier is either a registered tool or an allowed field token.
		for _, m := range backtickIdentRe.FindAllStringSubmatch(rendered, -1) {
			ident := m[1]
			if !registeredTools[ident] && !allowedNonToolTokens[ident] {
				t.Errorf("GetPrompt(%s) references unregistered identifier `%s`", tc.name, ident)
			}
		}
	}

	// 3. Verify argument validation errors.
	errCases := []struct {
		name string
		args map[string]string
	}{
		{name: "hunt_deals", args: map[string]string{}},
		{name: "hunt_deals", args: map[string]string{"category": "Laptopi", "budget_km": "abc"}},
		{name: "hunt_deals", args: map[string]string{"category": "Laptopi", "budget_km": "-50"}},
		{name: "audit_my_listings", args: map[string]string{"state": "unknown"}},
		{name: "draft_new_listing", args: map[string]string{}},
		{name: "setup_price_watch", args: map[string]string{}},
		{name: "setup_price_watch", args: map[string]string{"query_description": "Golf 7", "min_discount": "150"}},
	}
	for _, tc := range errCases {
		if _, err := cs.GetPrompt(ctx, &mcpsdk.GetPromptParams{
			Name:      tc.name,
			Arguments: tc.args,
		}); err == nil {
			t.Errorf("GetPrompt(%s, %v) expected error, got nil", tc.name, tc.args)
		}
	}
}
