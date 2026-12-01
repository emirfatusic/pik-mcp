package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/mustafaGlobal/pik-mcp/internal/core/domain"
	"github.com/mustafaGlobal/pik-mcp/internal/core/port"
)

type messagingStubGateway struct {
	port.PikGateway
	profile          string
	lastFilter       string
	lastQuery        string
	lastPage         int
	markedSeenID     int
	lastSent         domain.SendMessageInput
	lastPostedQ      domain.PostQuestionInput
	conversations    domain.ConversationList
	thread           domain.MessageThread
	questionsPage    domain.ListingQuestionsPage
	sentMessage      domain.DirectMessage
	postedQuestion   domain.ListingQuestion
}

func (g *messagingStubGateway) SetProfile(profile string) error {
	g.profile = profile
	return nil
}

func (g *messagingStubGateway) ListConversations(_ context.Context, filter, query string, page int) (domain.ConversationList, error) {
	g.lastFilter = filter
	g.lastQuery = query
	g.lastPage = page
	return g.conversations, nil
}

func (g *messagingStubGateway) ListMessages(_ context.Context, conversationID, page int) (domain.MessageThread, error) {
	g.lastPage = page
	res := g.thread
	res.ConversationID = conversationID
	return res, nil
}

func (g *messagingStubGateway) SendMessage(_ context.Context, input domain.SendMessageInput) (domain.DirectMessage, error) {
	g.lastSent = input
	return g.sentMessage, nil
}

func (g *messagingStubGateway) MarkConversationSeen(_ context.Context, conversationID int) error {
	g.markedSeenID = conversationID
	return nil
}

func (g *messagingStubGateway) ListListingQuestions(_ context.Context, listingID, page int) (domain.ListingQuestionsPage, error) {
	g.lastPage = page
	res := g.questionsPage
	res.ListingID = listingID
	return res, nil
}

func (g *messagingStubGateway) PostListingQuestion(_ context.Context, input domain.PostQuestionInput) (domain.ListingQuestion, error) {
	g.lastPostedQ = input
	return g.postedQuestion, nil
}

var _ port.PikMessagingGateway = (*messagingStubGateway)(nil)
var _ port.PikQAGateway = (*messagingStubGateway)(nil)
var _ port.ProfileConfigurable = (*messagingStubGateway)(nil)

func TestCLIMessagesCommands(t *testing.T) {
	gw := &messagingStubGateway{
		conversations: domain.ConversationList{
			Filter: "inbox",
			Page:   1,
			Conversations: []domain.Conversation{
				{
					ID:     317196894,
					Seen:   true,
					Sender: domain.MessageParticipant{ID: 4366863, Username: "fargo123"},
					LastMessage: &domain.MessagePreview{
						ID:      1000211433,
						Type:    "text",
						Content: "Pozdrav!",
					},
					UpdatedAt: 1796139466,
				},
			},
		},
		thread: domain.MessageThread{
			Page: 1,
			Messages: []domain.DirectMessage{
				{
					ID:        1000211433,
					Content:   "Pozdrav!",
					Sender:    domain.MessageParticipant{ID: 4366863, Username: "fargo123"},
					CreatedAt: 1796139466,
				},
			},
		},
		sentMessage: domain.DirectMessage{
			ID:        1000213490,
			Content:   "Radi test",
			CreatedAt: 1796139974,
		},
	}

	// messages list --profile work --json
	var out bytes.Buffer
	code := Run(context.Background(), []string{"pik", "--profile", "work", "messages", "list", "--json"}, gw, &out)
	if code != 0 {
		t.Fatalf("messages list exit=%d out=%s", code, out.String())
	}
	if gw.profile != "work" {
		t.Fatalf("expected profile=work, got %q", gw.profile)
	}
	var gotList domain.ConversationList
	if err := json.Unmarshal(out.Bytes(), &gotList); err != nil {
		t.Fatalf("decode list json: %v (raw=%s)", err, out.String())
	}
	if len(gotList.Conversations) != 1 || gotList.Conversations[0].ID != 317196894 {
		t.Fatalf("unexpected list output: %+v", gotList)
	}

	// messages list --jsonl
	out.Reset()
	code = Run(context.Background(), []string{"pik", "messages", "list", "--jsonl"}, gw, &out)
	if code != 0 || !strings.Contains(out.String(), `"fargo123"`) {
		t.Fatalf("messages list --jsonl failed: code=%d out=%s", code, out.String())
	}

	// messages read 317196894 --mark-seen --json
	out.Reset()
	code = Run(context.Background(), []string{"pik", "messages", "read", "317196894", "--mark-seen", "--json"}, gw, &out)
	if code != 0 {
		t.Fatalf("messages read exit=%d out=%s", code, out.String())
	}
	if gw.markedSeenID != 317196894 {
		t.Fatalf("expected MarkConversationSeen(317196894), got %d", gw.markedSeenID)
	}

	// messages send --to fargo123 --listing 79571154 -m "Radi test" --json
	out.Reset()
	code = Run(context.Background(), []string{"pik", "messages", "send", "--to", "fargo123", "--listing", "79571154", "-m", "Radi test", "--json"}, gw, &out)
	if code != 0 {
		t.Fatalf("messages send exit=%d out=%s", code, out.String())
	}
	if gw.lastSent.ReceiverUsername != "fargo123" || gw.lastSent.ListingID != 79571154 || gw.lastSent.Content != "Radi test" {
		t.Fatalf("unexpected SendMessage input: %+v", gw.lastSent)
	}
}

func TestCLIQuestionsCommands(t *testing.T) {
	gw := &messagingStubGateway{
		questionsPage: domain.ListingQuestionsPage{
			Page:     1,
			LastPage: 1,
			Total:    1,
			Questions: []domain.ListingQuestion{
				{
					ID:       20452919,
					Question: "Je li dostupno?",
					User:     domain.MessageParticipant{ID: 52721, Username: "elii"},
					Replies: []domain.ListingQuestionReply{
						{
							ID:       20457952,
							Question: "Jeste!",
							User:     domain.MessageParticipant{ID: 220947, Username: "ali_"},
						},
					},
				},
			},
		},
		postedQuestion: domain.ListingQuestion{
			ID:       999001,
			Question: "Može li zamjena?",
		},
	}

	// questions list 4071957 --json
	var out bytes.Buffer
	code := Run(context.Background(), []string{"pik", "questions", "list", "4071957", "--json"}, gw, &out)
	if code != 0 {
		t.Fatalf("questions list exit=%d out=%s", code, out.String())
	}
	var gotPage domain.ListingQuestionsPage
	if err := json.Unmarshal(out.Bytes(), &gotPage); err != nil {
		t.Fatalf("decode questions json: %v", err)
	}
	if gotPage.ListingID != 4071957 || len(gotPage.Questions) != 1 || len(gotPage.Questions[0].Replies) != 1 {
		t.Fatalf("unexpected questions page: %+v", gotPage)
	}

	// questions ask 4071957 "Može li zamjena?" --json
	out.Reset()
	code = Run(context.Background(), []string{"pik", "questions", "ask", "4071957", "Može li zamjena?", "--json"}, gw, &out)
	if code != 0 {
		t.Fatalf("questions ask exit=%d out=%s", code, out.String())
	}
	if gw.lastPostedQ.ListingID != 4071957 || gw.lastPostedQ.Question != "Može li zamjena?" || gw.lastPostedQ.ParentID != 0 {
		t.Fatalf("unexpected ask input: %+v", gw.lastPostedQ)
	}

	// questions reply 4071957 20452919 "Samo keš" --json
	out.Reset()
	code = Run(context.Background(), []string{"pik", "questions", "reply", "4071957", "20452919", "Samo keš", "--json"}, gw, &out)
	if code != 0 {
		t.Fatalf("questions reply exit=%d out=%s", code, out.String())
	}
	if gw.lastPostedQ.ListingID != 4071957 || gw.lastPostedQ.ParentID != 20452919 || gw.lastPostedQ.Question != "Samo keš" {
		t.Fatalf("unexpected reply input: %+v", gw.lastPostedQ)
	}
}
