package mcp

import (
	"bufio"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/mustafaGlobal/pik-mcp/internal/adapter/out/pik"
	"github.com/mustafaGlobal/pik-mcp/internal/core/port"
)

func TestMCPMessagingReadAndWriteGatingAndAudit(t *testing.T) {
	cfgDir := t.TempDir()
	t.Setenv("PIK_CONFIG_DIR", cfgDir)
	t.Setenv("PIK_TOKEN", "tok-mcp-msg")

	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/conversations":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{
					{
						"id":     317196894,
						"seen":   true,
						"sender": map[string]any{"id": 4366863, "username": "fargo123"},
					},
				},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/conversations/317196894/messages":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{
					{
						"id":        1000211433,
						"content":   "hello",
						"sender":    map[string]any{"id": 4366863, "username": "fargo123"},
						"sender_id": 4366863,
					},
				},
				"meta": map[string]any{"saved": false},
			})
		case r.Method == http.MethodPost && r.URL.Path == "/message":
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":        1000213490,
				"content":   "reply text",
				"sender":    map[string]any{"id": 680848, "username": "mustafa1234567"},
				"sender_id": 680848,
			})
		case r.Method == http.MethodPost && r.URL.Path == "/conversations/317196894/seen":
			_ = json.NewEncoder(w).Encode(map[string]any{"message": "success"})
		case r.Method == http.MethodGet && r.URL.Path == "/listings/4071957/questions":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{
					{
						"id":       20452919,
						"question": "Je li dostupno?",
						"user":     map[string]any{"id": 52721, "username": "elii"},
					},
				},
				"meta": map[string]any{"current_page": 1, "last_page": 1, "per_page": 5, "total": 1},
			})
		case r.Method == http.MethodPost && r.URL.Path == "/listings/4071957/questions":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": map[string]any{
					"id":       999001,
					"question": body["question"],
					"user":     map[string]any{"id": 680848, "username": "mustafa1234567"},
				},
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer api.Close()

	gw := pik.NewClientWithOptions(port.HTTPOptions{
		BaseURL:     api.URL,
		CacheDir:    t.TempDir(),
		NoCache:     true,
		RPS:         100,
		Concurrency: 4,
	})

	ctx := context.Background()

	// 1. Read-only server (EnableWrites: false) must expose read tools only.
	roSrv := NewServerWithOptions(gw, ServerOptions{EnableWrites: false})
	roCT, roST := mcpsdk.NewInMemoryTransports()
	if _, err := roSrv.Connect(ctx, roST, nil); err != nil {
		t.Fatalf("connect read-only server: %v", err)
	}
	roClient := mcpsdk.NewClient(&mcpsdk.Implementation{Name: "test", Version: "1.0"}, nil)
	roSess, err := roClient.Connect(ctx, roCT, nil)
	if err != nil {
		t.Fatalf("connect read-only client: %v", err)
	}
	defer roSess.Close()

	roTools, err := roSess.ListTools(ctx, &mcpsdk.ListToolsParams{})
	if err != nil {
		t.Fatalf("ListTools(read-only): %v", err)
	}
	toolSet := map[string]bool{}
	for _, tool := range roTools.Tools {
		toolSet[tool.Name] = true
	}
	for _, want := range []string{"list_conversations", "read_conversation", "list_listing_questions"} {
		if !toolSet[want] {
			t.Fatalf("read-only server missing %q", want)
		}
	}
	for _, forbidden := range []string{"send_message", "mark_conversation_seen", "ask_listing_question", "reply_listing_question"} {
		if toolSet[forbidden] {
			t.Fatalf("read-only server must not expose write tool %q", forbidden)
		}
	}

	// Verify read tools work on read-only server.
	res, err := roSess.CallTool(ctx, &mcpsdk.CallToolParams{Name: "list_conversations", Arguments: map[string]any{}})
	if err != nil || res.IsError {
		t.Fatalf("list_conversations failed: err=%v res=%+v", err, res)
	}
	res, err = roSess.CallTool(ctx, &mcpsdk.CallToolParams{Name: "read_conversation", Arguments: map[string]any{"conversation_id": 317196894}})
	if err != nil || res.IsError {
		t.Fatalf("read_conversation failed: err=%v res=%+v", err, res)
	}
	res, err = roSess.CallTool(ctx, &mcpsdk.CallToolParams{Name: "list_listing_questions", Arguments: map[string]any{"listing_id": 4071957}})
	if err != nil || res.IsError {
		t.Fatalf("list_listing_questions failed: err=%v res=%+v", err, res)
	}

	// 2. Write-enabled server (EnableWrites: true) exposes write tools and emits audit.jsonl entries.
	rwSrv := NewServerWithOptions(gw, ServerOptions{EnableWrites: true})
	rwCT, rwST := mcpsdk.NewInMemoryTransports()
	if _, err := rwSrv.Connect(ctx, rwST, nil); err != nil {
		t.Fatalf("connect write server: %v", err)
	}
	rwClient := mcpsdk.NewClient(&mcpsdk.Implementation{Name: "test", Version: "1.0"}, nil)
	rwSess, err := rwClient.Connect(ctx, rwCT, nil)
	if err != nil {
		t.Fatalf("connect write client: %v", err)
	}
	defer rwSess.Close()

	calls := []struct {
		name string
		args map[string]any
	}{
		{"send_message", map[string]any{"receiver_username": "fargo123", "content": "reply text", "listing_id": 4071957}},
		{"mark_conversation_seen", map[string]any{"conversation_id": 317196894}},
		{"ask_listing_question", map[string]any{"listing_id": 4071957, "question": "Je li dostupno?"}},
		{"reply_listing_question", map[string]any{"listing_id": 4071957, "question_id": 20452919, "reply": "Jeste!"}},
	}
	for _, tc := range calls {
		r, callErr := rwSess.CallTool(ctx, &mcpsdk.CallToolParams{Name: tc.name, Arguments: tc.args})
		if callErr != nil || r.IsError {
			t.Fatalf("%s failed: err=%v res=%+v", tc.name, callErr, r)
		}
	}

	// Check audit.jsonl recorded all 4 write calls.
	auditPath := filepath.Join(cfgDir, "audit.jsonl")
	f, err := os.Open(auditPath)
	if err != nil {
		t.Fatalf("open audit.jsonl: %v", err)
	}
	defer f.Close()

	audited := map[string]string{}
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		var entry AuditEntry
		if err := json.Unmarshal(sc.Bytes(), &entry); err != nil {
			t.Fatalf("decode audit entry: %v", err)
		}
		audited[entry.Tool] = entry.Outcome
	}
	for _, tc := range calls {
		if audited[tc.name] != "success" {
			t.Fatalf("expected audit outcome=success for %q, got %q (all=%+v)", tc.name, audited[tc.name], audited)
		}
	}
}
