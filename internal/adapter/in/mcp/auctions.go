package mcp

import (
	"context"
	"fmt"
	"strings"
	"time"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/mustafaGlobal/pik-mcp/internal/core/domain"
	"github.com/mustafaGlobal/pik-mcp/internal/core/port"
)

// auctionNow is the clock place_bid checks an auction's end time against.
var auctionNow = time.Now

type listAuctionsArgs struct {
	CategoryID int   `json:"category_id,omitempty" jsonschema:"optional category ID (from find_category or suggest_category)"`
	HasBids    *bool `json:"has_bids,omitempty" jsonschema:"true: only auctions with at least one bid; false: only auctions without bids; omit for both"`
	ReserveMet bool  `json:"reserve_met,omitempty" jsonschema:"only auctions whose hidden minimum price (reserve) is already reached"`
	BuyNow     bool  `json:"buy_now,omitempty" jsonschema:"only auctions that still offer a buy-now price (Kupi odmah)"`
	Upcoming   bool  `json:"upcoming,omitempty" jsonschema:"only auctions that have not started yet"`
	Newest     bool  `json:"newest,omitempty" jsonschema:"newest auctions first"`
	Page       int   `json:"page,omitempty" jsonschema:"result page, 1-based (default 1)"`
}

type getAuctionArgs struct {
	ListingID int    `json:"listing_id,omitempty" jsonschema:"auction listing ID"`
	IDOrURL   string `json:"id_or_url,omitempty" jsonschema:"alternative auction listing ID or OLX.ba listing URL"`
}

func (a getAuctionArgs) resolveID() (int, error) {
	if a.ListingID > 0 {
		return a.ListingID, nil
	}
	if a.ListingID < 0 {
		return 0, fmt.Errorf("invalid listing_id %d: must be positive", a.ListingID)
	}
	if strings.TrimSpace(a.IDOrURL) != "" {
		return domain.ParseListingID(a.IDOrURL)
	}
	return 0, fmt.Errorf("listing_id or id_or_url is required")
}

type listMyBidsArgs struct {
	Page int `json:"page,omitempty" jsonschema:"result page, 1-based (default 1)"`
}

type placeBidArgs struct {
	ListingID int     `json:"listing_id" jsonschema:"auction listing ID (run get_auction first)"`
	Amount    float64 `json:"amount" jsonschema:"bid in KM; must be at least the auction's minimum next bid"`
	Confirm   bool    `json:"confirm,omitempty" jsonschema:"must be true: a bid is binding toward the seller, and the first bid on an auction reserves the participation fee in PIK credits"`
}

func auctionsGatewayFor(gateway port.PikGateway) (port.PikAuctionsGateway, error) {
	ag, ok := port.AsAuctionsGateway(gateway)
	if !ok {
		return nil, fmt.Errorf("gateway does not support auctions")
	}
	return ag, nil
}

func listingTarget(id int) string { return fmt.Sprintf("listing:%d", id) }

func registerAuctionsReadTools(server *mcpsdk.Server, gateway port.PikGateway) {
	mcpsdk.AddTool(server, &mcpsdk.Tool{
		Name:  "list_auctions",
		Title: "List OLX.ba auctions (Aukcije)",
		Description: "List OLX.ba auctions (Aukcije), with the same filters as olx.ba/aukcije: category, with or without bids, reserve met, buy-now still offered, upcoming, newest first. " +
			"Each auction has current_bid, start_price, buy_now_price, bid/bidder/watcher counts, reserve_met and ends_at; null means OLX.ba did not report it. " +
			"Public, no login needed. The API route and field names are not verified yet; check warnings.",
		Annotations: readOnlyAnnotations("List OLX.ba auctions"),
	}, func(ctx context.Context, _ *mcpsdk.CallToolRequest, in listAuctionsArgs) (*mcpsdk.CallToolResult, domain.AuctionsPage, error) {
		ag, err := auctionsGatewayFor(gateway)
		if err != nil {
			return nil, domain.AuctionsPage{}, err
		}
		res, err := ag.SearchAuctions(ctx, domain.AuctionSearchQuery{
			Page: in.Page, CategoryID: in.CategoryID, HasBids: in.HasBids,
			ReserveMet: in.ReserveMet, BuyNow: in.BuyNow, Upcoming: in.Upcoming, Newest: in.Newest,
		})
		if err != nil {
			return nil, domain.AuctionsPage{}, formatToolError(err)
		}
		return nil, res, nil
	})

	mcpsdk.AddTool(server, &mcpsdk.Tool{
		Name:  "get_auction",
		Title: "Get an auction's bidding state and bid history",
		Description: "Read the live bidding state of one OLX.ba auction listing: current bid (Trenutna ponuda), minimum next bid when OLX.ba reports it, start and buy-now prices, " +
			"whether the hidden reserve was met, bid/bidder/watcher counts, end time (a bid in the last 3 minutes extends it by 3 minutes), the participation fee in PIK credits, " +
			"and the bid history (Historija ponuda) with OLX.ba's masked bidder names. Never cached. Public, no login needed. " +
			"is_auction=false or a warning means the listing may not be an auction. Run this before place_bid.",
		Annotations: readOnlyAnnotations("Get an auction's bidding state"),
	}, func(ctx context.Context, _ *mcpsdk.CallToolRequest, in getAuctionArgs) (*mcpsdk.CallToolResult, domain.Auction, error) {
		ag, err := auctionsGatewayFor(gateway)
		if err != nil {
			return nil, domain.Auction{}, err
		}
		id, err := in.resolveID()
		if err != nil {
			return nil, domain.Auction{}, err
		}
		res, err := ag.GetAuction(ctx, id)
		if err != nil {
			return nil, domain.Auction{}, formatToolError(err)
		}
		return nil, res, nil
	})

	mcpsdk.AddTool(server, &mcpsdk.Tool{
		Name:        "list_my_bids",
		Title:       "List the auctions you have bid on",
		Description: "List the OLX.ba auctions the logged-in user has bid on: your bid, the current bid, whether you are leading (when OLX.ba says), status and end time. Requires login. One authenticated GET; bids is [] when there are none. The API route is not verified yet.",
		Annotations: readOnlyAnnotations("List the auctions you have bid on"),
	}, func(ctx context.Context, req *mcpsdk.CallToolRequest, in listMyBidsArgs) (*mcpsdk.CallToolResult, domain.MyBidsPage, error) {
		ag, err := auctionsGatewayFor(gateway)
		if err != nil {
			return nil, domain.MyBidsPage{}, err
		}
		if in.Page < 0 {
			return nil, domain.MyBidsPage{}, fmt.Errorf("page must not be negative")
		}
		return runWithAuth(ctx, gateway, req, func(c context.Context) (domain.MyBidsPage, error) {
			return ag.ListMyBids(c, in.Page)
		})
	})
}

func registerAuctionsWriteTools(server *mcpsdk.Server, gateway port.PikGateway) {
	mcpsdk.AddTool(server, &mcpsdk.Tool{
		Name:  "place_bid",
		Title: "Place a binding bid on an auction",
		Description: "Place a binding bid in KM on an OLX.ba auction. OLX.ba states every auction bid is binding toward the seller, and the first bid on an auction reserves the participation fee in PIK credits (20 credits in December 2026), refunded only if you do not win. " +
			"Before sending, it re-reads the auction and refuses when the listing is not confirmed as an auction, the auction has ended or not started, or the amount is below the minimum next bid. " +
			"The route is not verified yet. Run get_auction first and show the user the amount. Requires --enable-writes, OAuth write scope, and confirm=true; audited to audit.jsonl.",
		Annotations: writeOnceAnnotations("Place a binding bid on an auction"),
	}, func(ctx context.Context, req *mcpsdk.CallToolRequest, in placeBidArgs) (*mcpsdk.CallToolResult, domain.BidResult, error) {
		ag, err := auctionsGatewayFor(gateway)
		if err != nil {
			return nil, domain.BidResult{}, err
		}
		input := domain.PlaceBidInput{ListingID: in.ListingID, Amount: in.Amount}
		return runWriteTool(ctx, gateway, req, "place_bid", in.ListingID, func(meta *writeAuditMeta) error {
			meta.target = listingTarget(in.ListingID)
			if err := input.Validate(); err != nil {
				return err
			}
			if !in.Confirm {
				meta.outcome = "denied_confirm"
				return fmt.Errorf("place_bid requires confirm=true to place a binding %.2f KM bid on auction #%d (the first bid also reserves the participation fee in PIK credits)", in.Amount, in.ListingID)
			}
			return nil
		}, func(c context.Context, meta *writeAuditMeta) (domain.BidResult, error) {
			state, err := ag.GetAuction(c, in.ListingID)
			if err != nil {
				return domain.BidResult{}, fmt.Errorf("checking auction #%d before bidding: %w", in.ListingID, err)
			}
			if err := input.CheckAgainst(state, auctionNow()); err != nil {
				meta.outcome = "denied_state"
				return domain.BidResult{}, err
			}
			return ag.PlaceBid(c, input)
		})
	})
}
