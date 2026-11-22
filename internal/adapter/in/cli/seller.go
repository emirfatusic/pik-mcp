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
	return renderPagedUserListings(ctx, gateway, out, pagedListingsParams{
		OutputFlags: c.OutputFlags,
		Page:        c.Page,
		AllPages:    c.AllPages,
		MaxPages:    c.MaxPages,
		Currency:    c.Currency,
		NoLink:      c.NoLink,
		URLOnly:     c.URLOnly,
		Verbose:     c.HTTPFlags.Verbose,
		Title:       "olx seller " + uname,
		Report:      domain.FilterReport{Name: "seller", Value: uname, Kind: "username", Source: domain.FilterServer, Applied: true},
		Fetch: func(p int) (domain.SearchResult, error) {
			return dg.UserListings(ctx, uname, p)
		},
	})
}
