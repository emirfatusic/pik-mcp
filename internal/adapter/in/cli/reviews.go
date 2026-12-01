package cli

import (
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/mustafaGlobal/pik-mcp/internal/core/port"
)

// ReviewsCmd fetches public seller/buyer reviews (dojmovi) for a PIK username.
type ReviewsCmd struct {
	HTTPFlags `embed:""`
	Username  string `arg:"" name:"username" help:"PIK username to inspect reviews for."`
	Rating    string `name:"rating" default:"all" enum:"all,positive,neutral,negative" help:"Filter reviews by sentiment: all, positive, neutral, or negative."`
	Page      int    `name:"page" default:"1" help:"Result page (1-based)."`
	JSON      bool   `name:"json" help:"Emit JSON output."`
	JSONL     bool   `name:"jsonl" aliases:"ndjson" help:"Emit JSON Lines (one review per line)."`
}

func (c *ReviewsCmd) Run(ctx context.Context, gateway port.PikGateway, out io.Writer) error {
	port.Configure(gateway, c.HTTPFlags.options())
	rg, ok := port.AsReviewsGateway(gateway)
	if !ok {
		return fmt.Errorf("gateway does not support user reviews")
	}
	res, err := rg.UserReviews(ctx, c.Username, c.Rating, c.Page)
	if err != nil {
		return err
	}
	if c.JSONL {
		for _, r := range res.Reviews {
			if err := writeJSONLine(out, r); err != nil {
				return err
			}
		}
		return nil
	}
	if c.JSON {
		return writeJSONLine(out, res)
	}
	fmt.Fprintf(out, "Reviews for @%s: +%d / %d neutral / -%d (%d verified) — page %d/%d\n",
		res.Username, res.Summary.Positive, res.Summary.Neutral, res.Summary.Negative, res.Summary.Verified, res.Page, res.LastPage)
	if len(res.Reviews) == 0 {
		fmt.Fprintln(out, "No reviews found.")
		return nil
	}
	for _, r := range res.Reviews {
		badge := ""
		if r.Verified {
			badge = " [verified]"
		}
		fmt.Fprintf(out, "[%s] %s (%d/5%s): %s\n",
			formatUnixShort(r.CreatedAt), r.From.Username, r.Rating, badge, strings.TrimSpace(r.Text))
		if strings.TrimSpace(r.Reply) != "" {
			fmt.Fprintf(out, "  ↳ Reply: %s\n", strings.TrimSpace(r.Reply))
		}
	}
	return nil
}
