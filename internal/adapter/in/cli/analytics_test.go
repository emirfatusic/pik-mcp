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

type analyticsStubGateway struct {
	port.PikGateway
	stats domain.ListingAnalytics
	txs   domain.CreditTransactionsPage
}

func (g *analyticsStubGateway) ListingAnalytics(_ context.Context, listingID int) (domain.ListingAnalytics, error) {
	s := g.stats
	s.ListingID = listingID
	return s, nil
}

func (g *analyticsStubGateway) CreditTransactions(_ context.Context, page int) (domain.CreditTransactionsPage, error) {
	t := g.txs
	t.Page = page
	return t, nil
}

var _ port.PikAnalyticsGateway = (*analyticsStubGateway)(nil)

func TestCLIAnalyticsAndCreditsCommands(t *testing.T) {
	lid := 79571154
	gw := &analyticsStubGateway{
		stats: domain.ListingAnalytics{
			SchemaVersion: domain.SchemaVersion,
			TotalViews:    15,
			Live:          domain.LiveViewStats{Now: 2, Today: 5},
			Views:         []domain.DailyViewPoint{{Date: "01.12.2026", Count: 15, Sponsored: 0}},
			Platforms:     []domain.AnalyticsBucket{{Label: "Web (100%)", Count: 15}},
			Keywords:      []domain.AnalyticsKeyword{{Keyword: "lenovo", Count: 3}},
		},
		txs: domain.CreditTransactionsPage{
			SchemaVersion: domain.SchemaVersion,
			LastPage:      1,
			Total:         1,
			Transactions: []domain.CreditTransaction{
				{ID: 98725722, Type: "buying", ListingID: &lid, Title: "Bonus dostave", Amount: 20, CreatedAt: 1779529200},
			},
		},
	}

	// pik listings stats 79571154 --json & --csv
	var out bytes.Buffer
	code := Run(context.Background(), []string{"pik", "listings", "stats", "79571154", "--json"}, gw, &out)
	if code != 0 {
		t.Fatalf("listings stats --json exit=%d out=%s", code, out.String())
	}
	var gotStats domain.ListingAnalytics
	if err := json.Unmarshal(out.Bytes(), &gotStats); err != nil {
		t.Fatalf("decode stats json: %v", err)
	}
	if gotStats.ListingID != 79571154 || gotStats.TotalViews != 15 {
		t.Fatalf("unexpected stats: %+v", gotStats)
	}

	out.Reset()
	code = Run(context.Background(), []string{"pik", "listings", "stats", "79571154", "--csv"}, gw, &out)
	if code != 0 || !strings.Contains(out.String(), "01.12.2026,15,0") {
		t.Fatalf("listings stats --csv failed: code=%d out=%s", code, out.String())
	}

	// pik credits history --json & --csv
	out.Reset()
	code = Run(context.Background(), []string{"pik", "credits", "history", "--json"}, gw, &out)
	if code != 0 {
		t.Fatalf("credits history --json exit=%d out=%s", code, out.String())
	}
	var gotTxs domain.CreditTransactionsPage
	if err := json.Unmarshal(out.Bytes(), &gotTxs); err != nil {
		t.Fatalf("decode credits json: %v", err)
	}
	if len(gotTxs.Transactions) != 1 || gotTxs.Transactions[0].Amount != 20 {
		t.Fatalf("unexpected credits: %+v", gotTxs)
	}

	out.Reset()
	code = Run(context.Background(), []string{"pik", "credits", "history", "--csv"}, gw, &out)
	if code != 0 || !strings.Contains(out.String(), "98725722,") || !strings.Contains(out.String(), ",20,79571154,Bonus dostave") {
		t.Fatalf("credits history --csv failed: code=%d out=%s", code, out.String())
	}
}
