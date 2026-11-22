package cli

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/mustafaGlobal/pik-mcp/internal/core/domain"
	"github.com/mustafaGlobal/pik-mcp/internal/core/port"
)

// MeCmd fetches and prints the currently authenticated OLX.ba user profile.
type MeCmd struct {
	HTTPFlags `embed:""`
	JSON      bool `name:"json" help:"Emit JSON output."`
}

func (c *MeCmd) Run(ctx context.Context, gateway port.OlxGateway, out io.Writer) error {
	port.Configure(gateway, c.HTTPFlags.options())
	ag, ok := port.AsAuthGateway(gateway)
	if !ok {
		return fmt.Errorf("gateway does not support authentication")
	}
	profile, err := ag.Me(ctx)
	if err != nil {
		return err
	}
	if c.JSON {
		return writeJSONLine(out, profile)
	}
	fmt.Fprintf(out, "ID:          %d\n", profile.ID)
	fmt.Fprintf(out, "Username:    %s\n", profile.Username)
	if profile.Type != "" {
		fmt.Fprintf(out, "Account:     %s\n", profile.Type)
	}
	if name := strings.TrimSpace(profile.FirstName + " " + profile.LastName); name != "" {
		fmt.Fprintf(out, "Name:        %s\n", name)
	}
	if profile.Email != "" {
		fmt.Fprintf(out, "Email:       %s\n", profile.Email)
	}
	if profile.Phone != "" {
		fmt.Fprintf(out, "Phone:       %s\n", profile.Phone)
	}
	if profile.Address != "" {
		fmt.Fprintf(out, "Address:     %s\n", profile.Address)
	}
	if profile.Credit != nil {
		fmt.Fprintf(out, "OLX Credit:  %.2f KM\n", *profile.Credit)
	}
	if flags := verifiedFlags(profile); len(flags) > 0 {
		fmt.Fprintf(out, "Verified:    %s\n", strings.Join(flags, ", "))
	}
	return nil
}

func verifiedFlags(p domain.UserProfile) []string {
	var flags []string
	if p.Verified != nil && *p.Verified {
		flags = append(flags, "verified")
	}
	if p.PhoneVerified != nil && *p.PhoneVerified {
		flags = append(flags, "phone")
	}
	if p.EmailVerified != nil && *p.EmailVerified {
		flags = append(flags, "email")
	}
	return flags
}

// MyListingsCmd lists the authenticated user's inventory across states.
type MyListingsCmd struct {
	OutputFlags `embed:""`
	HTTPFlags   `embed:""`

	State    string `name:"state" default:"active" enum:"active,finished,inactive,expired,hidden" help:"Listing state: active, finished, inactive, expired, or hidden."`
	Page     int    `name:"page" default:"1" help:"Result page (1-based)."`
	AllPages bool   `name:"all-pages" help:"Fetch all result pages up to --max-pages."`
	MaxPages int    `name:"max-pages" default:"10" help:"Maximum pages to fetch with --all-pages (hard cap 50)."`
	Currency string `name:"currency" default:"KM" enum:"KM,EUR" help:"Display currency (KM or EUR)."`
	NoLink   bool   `name:"no-link" help:"Omit the link column in human tables."`
	URLOnly  bool   `name:"url" help:"Print only listing URLs in human output."`
}

func (c *MyListingsCmd) Run(ctx context.Context, gateway port.OlxGateway, out io.Writer) error {
	port.Configure(gateway, c.HTTPFlags.options())
	ag, ok := port.AsAccountGateway(gateway)
	if !ok {
		return fmt.Errorf("gateway does not support authenticated account listings")
	}
	state, err := domain.ParseListingState(c.State)
	if err != nil {
		return err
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
		Title:       "olx my-listings --state " + string(state),
		Report:      domain.FilterReport{Name: "state", Value: string(state), Kind: "enum", Source: domain.FilterServer, Applied: true},
		Fetch: func(p int) (domain.SearchResult, error) {
			return ag.MyListings(ctx, state, p)
		},
	})
}

type pagedListingsParams struct {
	OutputFlags OutputFlags
	Page        int
	AllPages    bool
	MaxPages    int
	Currency    string
	NoLink      bool
	URLOnly     bool
	Verbose     bool
	Title       string
	Report      domain.FilterReport
	Fetch       func(page int) (domain.SearchResult, error)
}

func renderPagedUserListings(ctx context.Context, gateway port.OlxGateway, out io.Writer, p pagedListingsParams) error {
	page := max(1, p.Page)
	maxPages := p.MaxPages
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
		res, err := p.Fetch(page)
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
		if !p.AllPages || pages >= maxPages {
			break
		}
		if res.Meta.LastPage <= 0 || page >= res.Meta.LastPage || len(res.Ads) == 0 {
			break
		}
		page++
	}
	stats.Fetched = len(ads)

	res := newResolver(ctx, gateway)
	res.setVerbose(p.Verbose, os.Stderr)
	res.Enrich(ads)

	items := make([]domain.SearchItem, 0, len(ads))
	for _, ad := range ads {
		items = append(items, domain.NewSearchItem(ad, nil))
	}

	target, err := openOutput(p.OutputFlags, out)
	if err != nil {
		return err
	}
	defer target.close()

	opts := renderOptions{
		Currency: p.Currency,
		Wide:     p.OutputFlags.Wide || p.OutputFlags.NoTrunc,
		NoLink:   p.NoLink,
		URLOnly:  p.URLOnly,
	}

	switch {
	case target.human:
		printAds(target.w, items, stats, p.Title, opts, target.fields, p.NoLink)
		return nil
	case target.format == "csv" || target.format == "tsv":
		return writeSearchCSV(target, items, opts)
	default:
		return writeSearchDocument(target, items, stats, []domain.FilterReport{p.Report}, nil)
	}
}

// LimitsCmd prints posting segment quotas and ad-refresh limits.
type LimitsCmd struct {
	HTTPFlags `embed:""`
	JSON      bool `name:"json" help:"Emit JSON output."`
}

type limitsOutput struct {
	ListingLimits domain.ListingLimits `json:"listing_limits"`
	RefreshLimits domain.RefreshLimits `json:"refresh_limits"`
}

func (c *LimitsCmd) Run(ctx context.Context, gateway port.OlxGateway, out io.Writer) error {
	port.Configure(gateway, c.HTTPFlags.options())
	ag, ok := port.AsAccountGateway(gateway)
	if !ok {
		return fmt.Errorf("gateway does not support account limits")
	}
	listingLimits, err := ag.ListingLimits(ctx)
	if err != nil {
		return err
	}
	refreshLimits, err := ag.RefreshLimits(ctx)
	if err != nil {
		return err
	}
	if c.JSON {
		return writeJSONLine(out, limitsOutput{
			ListingLimits: listingLimits,
			RefreshLimits: refreshLimits,
		})
	}

	fmt.Fprintln(out, "Posting limits:")
	printSegment := func(name string, seg *domain.SegmentLimit) {
		if seg != nil {
			fmt.Fprintf(out, "  %-12s limit=%d used=%d remaining=%d\n", name+":", seg.Limit, seg.Used, seg.Remaining)
		}
	}
	printSegment("Cars", listingLimits.Cars)
	printSegment("Real estate", listingLimits.RealEstate)
	printSegment("Other", listingLimits.Other)
	if listingLimits.Cars == nil && listingLimits.RealEstate == nil && listingLimits.Other == nil && len(listingLimits.Raw) > 0 {
		for k, v := range listingLimits.Raw {
			fmt.Fprintf(out, "  %s: %v\n", k, v)
		}
	}

	fmt.Fprintln(out, "\nRefresh limits:")
	fmt.Fprintf(out, "  Free limit:    %d\n", refreshLimits.FreeLimit)
	fmt.Fprintf(out, "  Free used:     %d\n", refreshLimits.FreeCount)
	fmt.Fprintf(out, "  Paid used:     %d\n", refreshLimits.PaidCount)
	fmt.Fprintf(out, "  Listing count: %d\n", refreshLimits.ListingCount)
	return nil
}
