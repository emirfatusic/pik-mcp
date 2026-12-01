package mcp

import (
	"context"
	"fmt"
	"strings"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/mustafaGlobal/pik-mcp/internal/core/domain"
	"github.com/mustafaGlobal/pik-mcp/internal/core/port"
)

type getListingStatsArgs struct {
	ListingID int    `json:"listing_id,omitempty" jsonschema:"listing ID to fetch engagement analytics for"`
	IDOrURL   string `json:"id_or_url,omitempty" jsonschema:"alternative listing ID or OLX.ba listing URL"`
}

func (a getListingStatsArgs) resolveID() (int, error) {
	if a.ListingID > 0 {
		return a.ListingID, nil
	}
	if strings.TrimSpace(a.IDOrURL) != "" {
		return domain.ParseListingID(a.IDOrURL)
	}
	return 0, fmt.Errorf("listing_id or id_or_url is required")
}

type listCreditTransactionsArgs struct {
	Page int `json:"page,omitempty" jsonschema:"result page, 1-based (default 1)"`
}

func registerAnalyticsReadTools(server *mcpsdk.Server, gateway port.PikGateway) {
	mcpsdk.AddTool(server, &mcpsdk.Tool{
		Name:        "get_listing_stats",
		Title:       "Get OLX.ba listing engagement analytics",
		Description: "Fetch authenticated per-listing engagement analytics (30-day daily views, live views, platforms, traffic sources, search keywords, and result page hits) with unformatted numeric values.",
		Annotations: readOnlyAnnotations("Get OLX.ba listing engagement analytics"),
	}, func(ctx context.Context, req *mcpsdk.CallToolRequest, in getListingStatsArgs) (*mcpsdk.CallToolResult, domain.ListingAnalytics, error) {
		ag, ok := port.AsAnalyticsGateway(gateway)
		if !ok {
			return nil, domain.ListingAnalytics{}, fmt.Errorf("gateway does not support listing analytics")
		}
		id, err := in.resolveID()
		if err != nil {
			return nil, domain.ListingAnalytics{}, err
		}
		return runWithAuth(ctx, gateway, req, func(c context.Context) (domain.ListingAnalytics, error) {
			return ag.ListingAnalytics(c, id)
		})
	})

	mcpsdk.AddTool(server, &mcpsdk.Tool{
		Name:        "list_credit_transactions",
		Title:       "List PIK credit transaction history",
		Description: "Fetch authenticated PIK credit ledger history (bonuses, sponsorships, top-ups, and fee charges) via GET /credit-logs with unformatted numeric amounts.",
		Annotations: readOnlyAnnotations("List PIK credit transaction history"),
	}, func(ctx context.Context, req *mcpsdk.CallToolRequest, in listCreditTransactionsArgs) (*mcpsdk.CallToolResult, domain.CreditTransactionsPage, error) {
		ag, ok := port.AsAnalyticsGateway(gateway)
		if !ok {
			return nil, domain.CreditTransactionsPage{}, fmt.Errorf("gateway does not support credit transaction history")
		}
		return runWithAuth(ctx, gateway, req, func(c context.Context) (domain.CreditTransactionsPage, error) {
			return ag.CreditTransactions(c, in.Page)
		})
	})
}
