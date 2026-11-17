package cli

import (
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/mustafaGlobal/pik-mcp/internal/core/domain"
	"github.com/mustafaGlobal/pik-mcp/internal/core/port"
)

// SellerCmd lists active listings of a seller/shop by username.
type SellerCmd struct {
	OutputFlags `embed:""`
	HTTPFlags   `embed:""`

	Username string `arg:"" help:"OLX.ba seller username."`
	Page     int    `name:"page" default:"1" help:"Result page (1-based)."`
	AllPages bool   `name:"all-pages" help:"Fetch all result pages up to --max-pages."`
	MaxPages int    `name:"max-pages" default:"10" help:"Maximum pages to fetch with --all-pages (hard cap 50)."`
	Currency string `name:"currency" default:"KM" enum:"KM,EUR" help:"Display currency (KM or EUR)."`
	NoLink   bool   `name:"no-link" help:"Omit the link column in human tables."`
	URLOnly  bool   `name:"url" help:"Print only listing URLs in human output."`
}

func (c *SellerCmd) Run(ctx context.Context, gateway port.OlxGateway, out io.Writer) error {
	port.Configure(gateway, c.HTTPFlags.options())
	dg, ok := gateway.(port.OlxDiscoveryGateway)
	if !ok {
		return fmt.Errorf("gateway does not support seller listing lookup")
	}
	uname := strings.TrimSpace(c.Username)
	if uname == "" {
		return fmt.Errorf("seller username is required")
	}

	page := max(1, c.Page)
	maxPages := c.MaxPages
	if maxPages <= 0 {
		maxPages = 10
	}
	if maxPages > 50 {
		maxPages = 50
	}

	var ads []domain.Ad
	stats := domain.PageStats{CurrentPage: page}
	pages := 0
	for {
		res, err := dg.UserListings(ctx, uname, page)
		if err != nil {
			return err
		}
		ads = append(ads, res.Ads...)
		pages++
		if pages == 1 {
			stats.Total = res.Meta.Total
			stats.Pages = res.Meta.LastPage
			stats.PerPage = res.Meta.PerPage
		}
		if !c.AllPages || pages >= maxPages {
			break
		}
		if res.Meta.LastPage <= 0 || page >= res.Meta.LastPage || len(res.Ads) == 0 {
			break
		}
		page++
	}
	stats.Fetched = len(ads)

	res := newResolver(ctx, gateway)
	res.Enrich(ads)

	items := make([]domain.SearchItem, 0, len(ads))
	for _, ad := range ads {
		items = append(items, domain.NewSearchItem(ad, nil))
	}

	target, err := openOutput(c.OutputFlags, out)
	if err != nil {
		return err
	}
	defer target.close()

	opts := renderOptions{
		Currency: c.Currency,
		Wide:     c.Wide || c.NoTrunc,
		NoLink:   c.NoLink,
		URLOnly:  c.URLOnly,
	}

	switch {
	case target.human:
		printAds(target.w, items, stats, "olx seller "+uname, opts, target.fields, c.NoLink)
		return nil
	case target.format == "csv" || target.format == "tsv":
		return writeSearchCSV(target, items, opts)
	default:
		reports := []domain.FilterReport{{Name: "seller", Value: uname, Kind: "username", Source: domain.FilterServer, Applied: true}}
		return writeSearchDocument(target, items, stats, reports, nil)
	}
}
