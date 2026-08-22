package cli

import (
	"fmt"
	"io"
	"text/tabwriter"

	"github.com/mustafaGlobal/pik-mcp/internal/core/domain"
)

const maxNameWidth = 60

// printAds renders one page of search results as a table, followed by
// pagination hints. cmdLine is the current invocation without -p, used
// to build copy-pasteable next/prev commands.
func printAds(w io.Writer, res domain.SearchResult, cmdLine string) {
	if len(res.Ads) == 0 {
		fmt.Fprintln(w, "no results")
		return
	}

	tw := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
	fmt.Fprintln(tw, "NAME\tSTATE\tPRICE\tLINK")
	for _, ad := range res.Ads {
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", truncate(ad.Title, maxNameWidth), ad.State, ad.DisplayPrice, ad.URL())
	}
	tw.Flush()

	meta := res.Meta
	fmt.Fprintf(w, "\npage %d/%d — %d results\n", meta.CurrentPage, meta.LastPage, meta.Total)
	if meta.CurrentPage < meta.LastPage {
		fmt.Fprintf(w, "next page: %s -p %d\n", cmdLine, meta.CurrentPage+1)
	}
	if meta.CurrentPage > 1 {
		fmt.Fprintf(w, "prev page: %s -p %d\n", cmdLine, meta.CurrentPage-1)
	}
}

func truncate(s string, max int) string {
	if len(s) <= max {
		return s
	}
	// Cut on rune boundary, not byte boundary.
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max-1]) + "…"
}
