package cli

import (
	"fmt"
	"io"
	"text/tabwriter"
	"time"

	"github.com/mustafaGlobal/pik-mcp/internal/core/domain"
)

// printAds renders one page of search results as aligned columns,
// with the article URL indented under each ad.
func printAds(w io.Writer, res domain.SearchResult) {
	if len(res.Ads) == 0 {
		fmt.Fprintln(w, "no results")
		return
	}

	tw := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
	for _, ad := range res.Ads {
		fmt.Fprintf(tw, "%d\t%s\t%s\t%s\n", ad.ID, ad.DisplayPrice, formatDate(ad.Date), ad.Title)
		fmt.Fprintf(tw, "\t\t\t%s\n", ad.URL())
	}
	tw.Flush()

	fmt.Fprintf(w, "\npage %d/%d — %d results\n",
		res.Meta.CurrentPage, res.Meta.LastPage, res.Meta.Total)
}

func formatDate(unix int64) string {
	if unix == 0 {
		return ""
	}
	return time.Unix(unix, 0).Format("2006-01-02")
}
