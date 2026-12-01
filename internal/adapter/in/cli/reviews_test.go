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

type reviewsStubGateway struct {
	port.PikGateway
	lastUser   string
	lastRating string
	lastPage   int
	page       domain.UserReviewsPage
}

func (g *reviewsStubGateway) UserReviews(_ context.Context, username, rating string, page int) (domain.UserReviewsPage, error) {
	g.lastUser = username
	g.lastRating = rating
	g.lastPage = page
	return g.page, nil
}

var _ port.PikReviewsGateway = (*reviewsStubGateway)(nil)

func TestCLIReviewsCommand(t *testing.T) {
	gw := &reviewsStubGateway{
		page: domain.UserReviewsPage{
			Username: "SuperShop",
			Page:     1,
			LastPage: 2,
			Summary:  domain.ReviewSummary{Total: 25, Positive: 24, Neutral: 1, Negative: 0, Verified: 15},
			Reviews: []domain.Review{
				{
					ID:        4903027,
					From:      domain.ReviewAuthor{ID: 237381, Username: "Samsung5G"},
					Text:      "Odlična saradnja!",
					Verified:  true,
					Rating:    5,
					Reply:     "Hvala!",
					CreatedAt: 1791811207,
				},
			},
		},
	}

	// JSON output
	var out bytes.Buffer
	code := Run(context.Background(), []string{"pik", "reviews", "SuperShop", "--rating", "positive", "--page", "1", "--json"}, gw, &out)
	if code != 0 {
		t.Fatalf("reviews --json exit=%d out=%s", code, out.String())
	}
	if gw.lastUser != "SuperShop" || gw.lastRating != "positive" || gw.lastPage != 1 {
		t.Fatalf("unexpected args: user=%q rating=%q page=%d", gw.lastUser, gw.lastRating, gw.lastPage)
	}
	var got domain.UserReviewsPage
	if err := json.Unmarshal(out.Bytes(), &got); err != nil {
		t.Fatalf("decode reviews json: %v", err)
	}
	if got.Summary.Positive != 24 || len(got.Reviews) != 1 || got.Reviews[0].From.Username != "Samsung5G" {
		t.Fatalf("unexpected reviews output: %+v", got)
	}

	// JSONL & human output
	out.Reset()
	code = Run(context.Background(), []string{"pik", "reviews", "SuperShop", "--jsonl"}, gw, &out)
	if code != 0 || !strings.Contains(out.String(), `"Samsung5G"`) {
		t.Fatalf("reviews --jsonl failed: code=%d out=%s", code, out.String())
	}

	out.Reset()
	code = Run(context.Background(), []string{"pik", "reviews", "SuperShop"}, gw, &out)
	if code != 0 || !strings.Contains(out.String(), "+24 / 1 neutral / -0") || !strings.Contains(out.String(), "Reply: Hvala!") {
		t.Fatalf("reviews human output unexpected: code=%d out=%s", code, out.String())
	}
}
