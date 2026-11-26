package cli

import (
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/mustafaGlobal/pik-mcp/internal/core/domain"
	"github.com/mustafaGlobal/pik-mcp/internal/core/port"
)

// SellerCmd lists active listings or shows the public profile of a seller/shop by username.
type SellerCmd struct {
	OutputFlags `embed:""`
	HTTPFlags   `embed:""`

	Username string `arg:"" help:"PIK seller username."`
	Info     bool   `name:"info" help:"Show the public seller/shop profile (GET /users/:username) instead of listings."`
	Page     int    `name:"page" default:"1" help:"Result page (1-based)."`
	AllPages bool   `name:"all-pages" help:"Fetch all result pages up to --max-pages."`
	MaxPages int    `name:"max-pages" default:"10" help:"Maximum pages to fetch with --all-pages (hard cap 50)."`
	Currency string `name:"currency" default:"KM" enum:"KM,EUR" help:"Display currency (KM or EUR)."`
	NoLink   bool   `name:"no-link" help:"Omit the link column in human tables."`
	URLOnly  bool   `name:"url" help:"Print only listing URLs in human output."`
}

func (c *SellerCmd) Run(ctx context.Context, gateway port.PikGateway, out io.Writer) error {
	port.Configure(gateway, c.HTTPFlags.options())
	uname := strings.TrimSpace(c.Username)
	if uname == "" {
		return fmt.Errorf("seller username is required")
	}
	if c.Info {
		pg, ok := port.AsPublicProfileGateway(gateway)
		if !ok {
			return fmt.Errorf("gateway does not support public user profile lookup")
		}
		prof, err := pg.UserProfile(ctx, uname)
		if err != nil {
			return err
		}
		if c.OutputFlags.JSON || c.OutputFlags.JSONL {
			return writeJSONLine(out, prof)
		}
		return renderPublicProfile(out, prof)
	}
	dg, ok := gateway.(port.PikDiscoveryGateway)
	if !ok {
		return fmt.Errorf("gateway does not support seller listing lookup")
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
		Title:       "pik seller " + uname,
		Report:      domain.FilterReport{Name: "seller", Value: uname, Kind: "username", Source: domain.FilterServer, Applied: true},
		Fetch: func(p int) (domain.SearchResult, error) {
			return dg.UserListings(ctx, uname, p)
		},
	})
}

func renderPublicProfile(out io.Writer, prof domain.UserProfile) error {
	if _, err := fmt.Fprintf(out, "Seller: %s", prof.Username); err != nil {
		return err
	}
	if prof.Type != "" {
		_, _ = fmt.Fprintf(out, " (%s)", prof.Type)
	}
	_, _ = fmt.Fprintln(out)
	if prof.PublicURL != "" {
		_, _ = fmt.Fprintf(out, "URL: %s\n", prof.PublicURL)
	}
	if prof.Shop != nil {
		if prof.Shop.Package != "" {
			_, _ = fmt.Fprintf(out, "Package: %s\n", prof.Shop.Package)
		}
		if prof.Shop.BusinessName != "" {
			_, _ = fmt.Fprintf(out, "Business: %s\n", prof.Shop.BusinessName)
		}
		if prof.Shop.Web != "" {
			_, _ = fmt.Fprintf(out, "Web: %s\n", prof.Shop.Web)
		}
		if prof.Shop.EndsAt != "" {
			_, _ = fmt.Fprintf(out, "Shop ends at: %s\n", prof.Shop.EndsAt)
		}
	}
	if prof.Feedbacks != nil {
		_, _ = fmt.Fprintf(out, "Feedbacks: +%d / -%d (total %d)\n", prof.Feedbacks.Positive, prof.Feedbacks.Negative, prof.Feedbacks.Total)
	}
	if prof.AvgResponseTime != nil {
		_, _ = fmt.Fprintf(out, "Avg response time: %.0f\n", *prof.AvgResponseTime)
	}
	if len(prof.Medals) > 0 {
		_, _ = fmt.Fprintf(out, "Medals: %s\n", strings.Join(prof.Medals, ", "))
	}
	if prof.Location != nil && (prof.Location.CityName != "" || prof.Location.Address != "") {
		loc := strings.TrimSpace(strings.Join([]string{prof.Location.CityName, prof.Location.Address}, ", "))
		loc = strings.Trim(loc, ", ")
		_, _ = fmt.Fprintf(out, "Location: %s\n", loc)
	}
	if prof.CreatedAt != "" {
		_, _ = fmt.Fprintf(out, "Member since: %s\n", prof.CreatedAt)
	}
	return nil
}
