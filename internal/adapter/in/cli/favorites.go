package cli

import (
	"context"
	"fmt"
	"io"

	"github.com/mustafaGlobal/pik-mcp/internal/core/domain"
	"github.com/mustafaGlobal/pik-mcp/internal/core/port"
)

// FavoritesCmd groups native OLX.ba saved/favorite listing subcommands (`pik favorites list|add|rm`).
type FavoritesCmd struct {
	List FavoritesListCmd `cmd:"" aliases:"ls" default:"withargs" help:"List your saved/bookmarked OLX.ba listings."`
	Add  FavoritesAddCmd  `cmd:"" aliases:"save" help:"Save/bookmark a listing by ID or URL."`
	Rm   FavoritesRmCmd   `cmd:"" aliases:"remove,delete,unsave" help:"Remove a listing from your saved favorites."`
}

// FavoritesListCmd lists the authenticated user's saved/favorite listings.
type FavoritesListCmd struct {
	OutputFlags `embed:""`
	HTTPFlags   `embed:""`

	Page     int    `name:"page" default:"1" help:"Result page (1-based)."`
	AllPages bool   `name:"all-pages" help:"Fetch all result pages up to --max-pages."`
	MaxPages int    `name:"max-pages" default:"10" help:"Maximum pages to fetch with --all-pages (hard cap 50)."`
	Currency string `name:"currency" default:"KM" enum:"KM,EUR" help:"Display currency (KM or EUR)."`
	NoLink   bool   `name:"no-link" help:"Omit the link column in human tables."`
	URLOnly  bool   `name:"url" help:"Print only listing URLs in human output."`
}

func (c *FavoritesListCmd) Run(ctx context.Context, gateway port.PikGateway, out io.Writer) error {
	port.Configure(gateway, c.HTTPFlags.options())
	fg, ok := port.AsFavoritesGateway(gateway)
	if !ok {
		return fmt.Errorf("gateway does not support favorites")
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
		Title:       "pik favorites",
		Report:      domain.FilterReport{Name: "collection", Value: "saved_listings", Kind: "enum", Source: domain.FilterServer, Applied: true},
		Fetch: func(p int) (domain.SearchResult, error) {
			return fg.SavedListings(ctx, p)
		},
	})
}

// FavoritesAddCmd bookmarks a listing.
type FavoritesAddCmd struct {
	HTTPFlags `embed:""`
	Listing   string `arg:"" name:"listing" help:"Listing ID or OLX URL to save."`
	JSON      bool   `name:"json" help:"Emit JSON output."`
}

func (c *FavoritesAddCmd) Run(ctx context.Context, gateway port.PikGateway, out io.Writer) error {
	port.Configure(gateway, c.HTTPFlags.options())
	fg, ok := port.AsFavoritesGateway(gateway)
	if !ok {
		return fmt.Errorf("gateway does not support favorites")
	}
	id, err := domain.ParseListingID(c.Listing)
	if err != nil {
		return err
	}
	res, err := fg.SaveListing(ctx, id)
	if err != nil {
		return err
	}
	if c.JSON {
		return writeJSONLine(out, res)
	}
	fmt.Fprintf(out, "Saved listing #%d (%s)\n", res.ListingID, res.Message)
	return nil
}

// FavoritesRmCmd removes a listing bookmark.
type FavoritesRmCmd struct {
	HTTPFlags `embed:""`
	Listing   string `arg:"" name:"listing" help:"Listing ID or OLX URL to remove from favorites."`
	JSON      bool   `name:"json" help:"Emit JSON output."`
}

func (c *FavoritesRmCmd) Run(ctx context.Context, gateway port.PikGateway, out io.Writer) error {
	port.Configure(gateway, c.HTTPFlags.options())
	fg, ok := port.AsFavoritesGateway(gateway)
	if !ok {
		return fmt.Errorf("gateway does not support favorites")
	}
	id, err := domain.ParseListingID(c.Listing)
	if err != nil {
		return err
	}
	res, err := fg.RemoveSavedListing(ctx, id)
	if err != nil {
		return err
	}
	if c.JSON {
		return writeJSONLine(out, res)
	}
	fmt.Fprintf(out, "Removed listing #%d from favorites (%s)\n", res.ListingID, res.Message)
	return nil
}

// FollowingCmd groups followed/saved seller subcommands (`pik following list|add|rm`).
type FollowingCmd struct {
	List FollowingListCmd `cmd:"" aliases:"ls" default:"withargs" help:"List sellers/shops you follow."`
	Add  FollowingAddCmd  `cmd:"" aliases:"follow,save" help:"Follow/save a seller by username or user ID."`
	Rm   FollowingRmCmd   `cmd:"" aliases:"remove,unfollow,delete" help:"Unfollow/remove a saved seller."`
}

// FollowingListCmd lists followed sellers.
type FollowingListCmd struct {
	HTTPFlags `embed:""`
	Page      int  `name:"page" default:"1" help:"Result page (1-based)."`
	JSON      bool `name:"json" help:"Emit JSON output."`
	JSONL     bool `name:"jsonl" aliases:"ndjson" help:"Emit JSON Lines (one seller per line)."`
}

func (c *FollowingListCmd) Run(ctx context.Context, gateway port.PikGateway, out io.Writer) error {
	port.Configure(gateway, c.HTTPFlags.options())
	fg, ok := port.AsFavoritesGateway(gateway)
	if !ok {
		return fmt.Errorf("gateway does not support followed sellers")
	}
	res, err := fg.FollowedSellers(ctx, c.Page)
	if err != nil {
		return err
	}
	if c.JSONL {
		for _, s := range res.Sellers {
			if err := writeJSONLine(out, s); err != nil {
				return err
			}
		}
		return nil
	}
	if c.JSON {
		return writeJSONLine(out, res)
	}
	if len(res.Sellers) == 0 {
		fmt.Fprintln(out, "You are not following any sellers.")
		return nil
	}
	fmt.Fprintf(out, "Followed sellers (page %d/%d, total %d):\n", res.Page, res.LastPage, res.Total)
	for _, s := range res.Sellers {
		respText := ""
		if s.AvgResponseTimeText != "" {
			respText = " · responds " + s.AvgResponseTimeText
		}
		fmt.Fprintf(out, "@%s (#%d)  +%d/%d/-%d%s  %s\n",
			s.Username, s.ID, s.Feedbacks.Positive, s.Feedbacks.Neutral, s.Feedbacks.Negative, respText, s.ProfileURL)
	}
	return nil
}

// FollowingAddCmd follows/saves a seller.
type FollowingAddCmd struct {
	HTTPFlags `embed:""`
	Seller    string `arg:"" name:"seller" help:"Seller username or user ID to follow."`
	JSON      bool   `name:"json" help:"Emit JSON output."`
}

func (c *FollowingAddCmd) Run(ctx context.Context, gateway port.PikGateway, out io.Writer) error {
	port.Configure(gateway, c.HTTPFlags.options())
	fg, ok := port.AsFavoritesGateway(gateway)
	if !ok {
		return fmt.Errorf("gateway does not support followed sellers")
	}
	res, err := fg.FollowSeller(ctx, c.Seller)
	if err != nil {
		return err
	}
	if c.JSON {
		return writeJSONLine(out, res)
	}
	fmt.Fprintf(out, "Following %s (%s)\n", res.Username, res.Message)
	return nil
}

// FollowingRmCmd unfollows a seller.
type FollowingRmCmd struct {
	HTTPFlags `embed:""`
	Seller    string `arg:"" name:"seller" help:"Seller username or user ID to unfollow."`
	JSON      bool   `name:"json" help:"Emit JSON output."`
}

func (c *FollowingRmCmd) Run(ctx context.Context, gateway port.PikGateway, out io.Writer) error {
	port.Configure(gateway, c.HTTPFlags.options())
	fg, ok := port.AsFavoritesGateway(gateway)
	if !ok {
		return fmt.Errorf("gateway does not support followed sellers")
	}
	res, err := fg.UnfollowSeller(ctx, c.Seller)
	if err != nil {
		return err
	}
	if c.JSON {
		return writeJSONLine(out, res)
	}
	fmt.Fprintf(out, "Unfollowed %s (%s)\n", res.Username, res.Message)
	return nil
}
