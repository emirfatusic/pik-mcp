package mcp

import (
	"context"
	"fmt"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/mustafaGlobal/pik-mcp/internal/core/domain"
	"github.com/mustafaGlobal/pik-mcp/internal/core/port"
)

type listUserReviewsArgs struct {
	Username string `json:"username" jsonschema:"PIK username to fetch public reviews (dojmovi) for"`
	Rating   string `json:"rating,omitempty" jsonschema:"optional sentiment filter: 'all' (default), 'positive', 'neutral', or 'negative'"`
	Page     int    `json:"page,omitempty" jsonschema:"result page, 1-based (default 1)"`
}

func registerReviewsReadTools(server *mcpsdk.Server, gateway port.PikGateway) {
	mcpsdk.AddTool(server, &mcpsdk.Tool{
		Name:        "list_user_reviews",
		Title:       "List public OLX.ba seller/buyer reviews (dojmovi)",
		Description: "Fetch public seller and buyer reviews (dojmovi) and aggregate positive/neutral/negative/verified counts for an OLX.ba username. Works unauthenticated and respects response caching.",
		Annotations: readOnlyAnnotations("List public OLX.ba seller/buyer reviews"),
	}, func(ctx context.Context, _ *mcpsdk.CallToolRequest, in listUserReviewsArgs) (*mcpsdk.CallToolResult, domain.UserReviewsPage, error) {
		rg, ok := port.AsReviewsGateway(gateway)
		if !ok {
			return nil, domain.UserReviewsPage{}, fmt.Errorf("gateway does not support user reviews")
		}
		res, err := rg.UserReviews(ctx, in.Username, in.Rating, in.Page)
		if err != nil {
			return nil, domain.UserReviewsPage{}, formatToolError(err)
		}
		return nil, res, nil
	})
}
