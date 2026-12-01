package pik

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/mustafaGlobal/pik-mcp/internal/core/domain"
	"github.com/mustafaGlobal/pik-mcp/internal/core/port"
)

func TestMessagingConversationsAndThread(t *testing.T) {
	t.Setenv("PIK_CONFIG_DIR", t.TempDir())
	t.Setenv("PIK_TOKEN", "tok-msg")

	var seenRequests []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tok-msg" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		seenRequests = append(seenRequests, r.Method+" "+r.URL.RequestURI())
		switch r.URL.Path {
		case "/conversations":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{
					{
						"id":              317692172,
						"seen":            false,
						"saved":           false,
						"unread_messages": 2,
						"sender": map[string]any{
							"id":            73195,
							"type":          "user",
							"username":      "vujs",
							"fast_response": true,
						},
						"last_message": map[string]any{
							"id":      1000153621,
							"type":    "listing",
							"content": "Pozdrav, je li dostupan?",
						},
						"listing": map[string]any{
							"id":            79571154,
							"title":         "Laptop Lenovo i5",
							"slug":          "laptop-lenovo-i5-79571154",
							"display_price": "500 KM",
							"price":         500,
							"user_id":       73195,
							"status":        "active",
						},
						"created_at": 1795254327,
						"updated_at": 1796139466,
					},
				},
			})
		case "/conversations/saved":
			_ = json.NewEncoder(w).Encode(map[string]any{"data": []map[string]any{}})
		case "/conversations/search":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{
					{
						"id":     317196894,
						"seen":   true,
						"sender": map[string]any{"id": 4366863, "username": "fargo123"},
					},
				},
			})
		case "/conversations/317196894/messages":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{
					{
						"id":         1000211433,
						"type":       "text",
						"status":     "sent",
						"content":    "test mcp",
						"sender":     map[string]any{"id": 680848, "username": "mustafa1234567"},
						"sender_id":  680848,
						"created_at": 1796139466,
					},
				},
				"meta": map[string]any{"saved": true},
			})
		case "/conversations/317196894/seen":
			_ = json.NewEncoder(w).Encode(map[string]any{"message": "success"})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	client := newSellerTestClient(srv.URL, t.TempDir(), true)
	ctx := context.Background()

	inbox, err := client.ListConversations(ctx, "inbox", "", 1)
	if err != nil {
		t.Fatalf("ListConversations(inbox): %v", err)
	}
	if len(inbox.Conversations) != 1 || inbox.Conversations[0].ID != 317692172 {
		t.Fatalf("unexpected inbox conversations: %+v", inbox)
	}
	if inbox.Conversations[0].Listing == nil || inbox.Conversations[0].Listing.URL != "https://olx.ba/artikal/laptop-lenovo-i5-79571154" {
		t.Fatalf("unexpected listing summary: %+v", inbox.Conversations[0].Listing)
	}
	if inbox.Conversations[0].UnreadCount != 2 {
		t.Fatalf("expected unread=2, got %d", inbox.Conversations[0].UnreadCount)
	}

	saved, err := client.ListConversations(ctx, "saved", "", 2)
	if err != nil {
		t.Fatalf("ListConversations(saved): %v", err)
	}
	if saved.Filter != "saved" || saved.Page != 2 || len(saved.Conversations) != 0 {
		t.Fatalf("unexpected saved result: %+v", saved)
	}

	found, err := client.ListConversations(ctx, "", "fargo", 1)
	if err != nil {
		t.Fatalf("ListConversations(search): %v", err)
	}
	if found.Filter != "search" || found.Query != "fargo" || len(found.Conversations) != 1 || found.Conversations[0].Sender.Username != "fargo123" {
		t.Fatalf("unexpected search result: %+v", found)
	}

	thread, err := client.ListMessages(ctx, 317196894, 1)
	if err != nil {
		t.Fatalf("ListMessages: %v", err)
	}
	if !thread.Saved || len(thread.Messages) != 1 || thread.Messages[0].Content != "test mcp" || thread.Messages[0].Sender.Username != "mustafa1234567" {
		t.Fatalf("unexpected thread: %+v", thread)
	}

	if err := client.MarkConversationSeen(ctx, 317196894); err != nil {
		t.Fatalf("MarkConversationSeen: %v", err)
	}

	wantPaths := []string{
		"GET /conversations?page=1",
		"GET /conversations/saved?page=2",
		"GET /conversations/search?page=1&q=fargo",
		"GET /conversations/317196894/messages?page=1",
		"POST /conversations/317196894/seen",
	}
	if len(seenRequests) != len(wantPaths) {
		t.Fatalf("requests mismatch: got %v, want %v", seenRequests, wantPaths)
	}
	for i, w := range wantPaths {
		if seenRequests[i] != w {
			t.Fatalf("request[%d] = %q, want %q", i, seenRequests[i], w)
		}
	}
}

func TestMessagingSendAndErrorStatuses(t *testing.T) {
	t.Setenv("PIK_CONFIG_DIR", t.TempDir())
	t.Setenv("PIK_TOKEN", "tok-send")

	var mode atomic.Int32 // 0=201, 1=422, 2=401, 3=429
	var lastPayload map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/message" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_ = json.NewDecoder(r.Body).Decode(&lastPayload)
		switch mode.Load() {
		case 0:
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":         1000213490,
				"type":       "text",
				"status":     "sent",
				"content":    lastPayload["content"],
				"sender":     map[string]any{"id": 680848, "username": "mustafa1234567"},
				"sender_id":  680848,
				"created_at": 1796139974,
			})
		case 1:
			w.WriteHeader(http.StatusUnprocessableEntity)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"error": map[string]any{
					"type":    "validation_failed",
					"status":  422,
					"message": "Podaci koje ste poslali nisu potpuni.",
				},
			})
		case 2:
			w.WriteHeader(http.StatusUnauthorized)
			_ = json.NewEncoder(w).Encode(map[string]any{"message": "Unauthenticated."})
		case 3:
			w.Header().Set("Retry-After", "0")
			w.WriteHeader(http.StatusTooManyRequests)
			_ = json.NewEncoder(w).Encode(map[string]any{"message": "Too Many Attempts."})
		}
	}))
	defer srv.Close()

	client := newSellerTestClient(srv.URL, t.TempDir(), true)
	ctx := context.Background()

	// Validation before HTTP
	if _, err := client.SendMessage(ctx, domain.SendMessageInput{Content: "hi"}); err == nil {
		t.Fatal("expected error when recipient is missing")
	}
	if _, err := client.SendMessage(ctx, domain.SendMessageInput{ReceiverUsername: "fargo123"}); err == nil {
		t.Fatal("expected error when content is empty")
	}

	// 201 Created
	msg, err := client.SendMessage(ctx, domain.SendMessageInput{
		ReceiverUsername: "fargo123",
		Content:          "Pozdrav!",
		ListingID:        79571154,
		ConversationID:   317196894,
	})
	if err != nil {
		t.Fatalf("SendMessage 201: %v", err)
	}
	if msg.ID != 1000213490 || msg.Content != "Pozdrav!" || msg.ConversationID != 317196894 {
		t.Fatalf("unexpected sent message: %+v", msg)
	}
	if lastPayload["receiver_username"] != "fargo123" || lastPayload["listing_id"] != float64(79571154) {
		t.Fatalf("unexpected request payload: %+v", lastPayload)
	}

	// 422 Validation
	mode.Store(1)
	if _, err := client.SendMessage(ctx, domain.SendMessageInput{ReceiverUsername: "fargo123", Content: "x"}); !errors.Is(err, port.ErrValidation) {
		t.Fatalf("expected ErrValidation on 422, got %v", err)
	}

	// 401 Unauthorized
	mode.Store(2)
	if _, err := client.SendMessage(ctx, domain.SendMessageInput{ReceiverUsername: "fargo123", Content: "x"}); !errors.Is(err, port.ErrUnauthorized) {
		t.Fatalf("expected ErrUnauthorized on 401, got %v", err)
	}

	// 429 Rate limited
	mode.Store(3)
	if _, err := client.SendMessage(ctx, domain.SendMessageInput{ReceiverUsername: "fargo123", Content: "x"}); !errors.Is(err, port.ErrRateLimited) {
		t.Fatalf("expected ErrRateLimited on 429, got %v", err)
	}
}

func TestListingQuestionsReadAndWrite(t *testing.T) {
	t.Setenv("PIK_CONFIG_DIR", t.TempDir())
	t.Setenv("PIK_TOKEN", "tok-qa")

	var lastPost map[string]any
	var postStatus atomic.Int32
	postStatus.Store(http.StatusCreated)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/listings/4071957/questions" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		switch r.Method {
		case http.MethodGet:
			// Public endpoint: must work even without Authorization header.
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{
					{
						"id":       20452919,
						"question": "jeli prodana",
						"user":     map[string]any{"id": 52721, "username": "elii"},
						"reply": []map[string]any{
							{
								"id":         20457952,
								"question":   "nije",
								"user":       map[string]any{"id": 220947, "username": "ali_"},
								"created_at": 1379113318,
							},
						},
						"created_at": 1379095866,
					},
				},
				"meta": map[string]any{
					"current_page": 1,
					"last_page":    2,
					"per_page":     5,
					"total":        7,
				},
			})
		case http.MethodPost:
			if r.Header.Get("Authorization") != "Bearer tok-qa" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			lastPost = nil
			_ = json.NewDecoder(r.Body).Decode(&lastPost)
			st := int(postStatus.Load())
			w.WriteHeader(st)
			if st == http.StatusCreated {
				_ = json.NewEncoder(w).Encode(map[string]any{
					"data": map[string]any{
						"id":         999001,
						"question":   lastPost["question"],
						"user":       map[string]any{"id": 680848, "username": "mustafa1234567"},
						"created_at": 1796140000,
					},
				})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"error": map[string]any{"status": st, "message": "error"},
			})
		}
	}))
	defer srv.Close()

	client := newSellerTestClient(srv.URL, t.TempDir(), true)
	ctx := context.Background()

	// Public GET
	page, err := client.ListListingQuestions(ctx, 4071957, 1)
	if err != nil {
		t.Fatalf("ListListingQuestions: %v", err)
	}
	if page.Total != 7 || page.LastPage != 2 || len(page.Questions) != 1 {
		t.Fatalf("unexpected questions page: %+v", page)
	}
	if len(page.Questions[0].Replies) != 1 || page.Questions[0].Replies[0].Question != "nije" {
		t.Fatalf("unexpected nested replies: %+v", page.Questions[0].Replies)
	}

	// Ask question
	asked, err := client.PostListingQuestion(ctx, domain.PostQuestionInput{
		ListingID: 4071957,
		Question:  "Može li zamjena?",
	})
	if err != nil {
		t.Fatalf("PostListingQuestion(ask): %v", err)
	}
	if asked.ID != 999001 || asked.Question != "Može li zamjena?" {
		t.Fatalf("unexpected asked question: %+v", asked)
	}
	if _, hasParent := lastPost["parent_id"]; hasParent {
		t.Fatalf("ask should not include parent_id, got %+v", lastPost)
	}

	// Reply to question
	replied, err := client.PostListingQuestion(ctx, domain.PostQuestionInput{
		ListingID: 4071957,
		Question:  "Ne, samo keš.",
		ParentID:  20452919,
	})
	if err != nil {
		t.Fatalf("PostListingQuestion(reply): %v", err)
	}
	if replied.ID != 999001 || lastPost["parent_id"] != float64(20452919) {
		t.Fatalf("expected parent_id=20452919, got payload=%+v res=%+v", lastPost, replied)
	}

	// 403 non-owner reply
	postStatus.Store(http.StatusForbidden)
	if _, err := client.PostListingQuestion(ctx, domain.PostQuestionInput{
		ListingID: 4071957,
		Question:  "odgovor",
		ParentID:  20452919,
	}); !errors.Is(err, port.ErrBlocked) {
		t.Fatalf("expected ErrBlocked on 403, got %v", err)
	}

	// 422 validation
	postStatus.Store(http.StatusUnprocessableEntity)
	if _, err := client.PostListingQuestion(ctx, domain.PostQuestionInput{
		ListingID: 4071957,
		Question:  "x",
	}); !errors.Is(err, port.ErrValidation) {
		t.Fatalf("expected ErrValidation on 422, got %v", err)
	}
}
