package pik

// OLX.ba auctions ("Aukcije") HTTP adapter.
//
// What is known (public pages olx.ba/aukcije and an auction listing,
// 2026-12-16): the auctions page filters by reserve_met=1, has_bids=1|0,
// buy_now=1, upcoming=1, najnovije=1 (newest), category_id and page. An
// auction listing shows the current bid ("Trenutna ponuda"), bid, bidder and
// watcher counts, the end time, start and buy-now prices, whether the hidden
// reserve was met, the participation fee in credits, and a bid history with
// masked bidder names.
//
// What is NOT known: the API itself. api.olx.ba could not be reached while
// this was written, so every route, query parameter, request body and field
// name below is UNVERIFIED and modelled on the site's filters and the API's
// other Laravel routes:
//
//   - GET  /auctions?page=&category_id=&has_bids=&reserve_met=1&buy_now=1&upcoming=1&najnovije=1  (public)
//   - GET  /listings/:id            VERIFIED route (listing detail); the auction
//     fields inside it are UNVERIFIED (top level or an "auction" object)
//   - GET  /listings/:id/bids       (public bid history)
//   - GET  /user/bids?page=         (authenticated user's bids)
//   - POST /listings/:id/bids       body {"amount": <KM>}
//
// Decoding is tolerant: unknown or missing fields stay nil and never fail
// the call. A missing bid history becomes a warning, not an error.

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/mustafaGlobal/pik-mcp/internal/core/domain"
	"github.com/mustafaGlobal/pik-mcp/internal/core/port"
)

// SearchAuctions implements port.PikAuctionsGateway.
func (c *Client) SearchAuctions(ctx context.Context, q domain.AuctionSearchQuery) (domain.AuctionsPage, error) {
	q, err := domain.NormalizeAuctionSearch(q)
	if err != nil {
		return domain.AuctionsPage{}, err
	}
	// UNVERIFIED route and parameter names (copied from olx.ba/aukcije).
	v := url.Values{}
	v.Set("page", strconv.Itoa(q.Page))
	if q.CategoryID > 0 {
		v.Set("category_id", strconv.Itoa(q.CategoryID))
	}
	if q.HasBids != nil {
		if *q.HasBids {
			v.Set("has_bids", "1")
		} else {
			v.Set("has_bids", "0")
		}
	}
	if q.ReserveMet {
		v.Set("reserve_met", "1")
	}
	if q.BuyNow {
		v.Set("buy_now", "1")
	}
	if q.Upcoming {
		v.Set("upcoming", "1")
	}
	if q.Newest {
		v.Set("najnovije", "1")
	}
	body, err := c.get(port.WithNoCache(ctx), c.baseURL()+"/auctions?"+v.Encode())
	if err != nil {
		return domain.AuctionsPage{}, fmt.Errorf("searching auctions: %w", err)
	}
	items, meta, err := decodeDataList(body)
	if err != nil {
		return domain.AuctionsPage{}, fmt.Errorf("decoding auctions: %w (body: %s)", err, truncateForError(body))
	}
	page := domain.AuctionsPage{Query: q, Auctions: []domain.Auction{}, Page: q.Page}
	if meta != nil {
		if meta.CurrentPage > 0 {
			page.Page = meta.CurrentPage
		}
		if meta.LastPage > 0 {
			lp := meta.LastPage
			page.LastPage = &lp
		}
		total := meta.Total
		page.Total = &total
	}
	skipped := 0
	for _, raw := range items {
		a, ok := decodeAuction(raw, 0)
		if !ok {
			skipped++
			continue
		}
		page.Auctions = append(page.Auctions, a)
	}
	if skipped > 0 {
		page.Warnings = append(page.Warnings, fmt.Sprintf("%d result(s) had no listing ID and were skipped", skipped))
	}
	return page, nil
}

// GetAuction implements port.PikAuctionsGateway.
func (c *Client) GetAuction(ctx context.Context, listingID int) (domain.Auction, error) {
	if listingID <= 0 {
		return domain.Auction{}, fmt.Errorf("listing_id must be positive")
	}
	// Bids move by the minute: never serve auction state from the cache.
	ctx = port.WithNoCache(ctx)
	body, err := c.get(ctx, fmt.Sprintf("%s/listings/%d", c.baseURL(), listingID))
	if err != nil {
		return domain.Auction{}, fmt.Errorf("reading auction %d: %w", listingID, err)
	}
	a, _ := decodeAuction(body, listingID)
	if a.IsAuction == nil {
		a.Warnings = append(a.Warnings, "the listing carries no auction fields pik-mcp recognises; it may not be an auction, or OLX.ba names them differently")
	} else if !*a.IsAuction {
		a.Warnings = append(a.Warnings, "OLX.ba reports this listing is not an auction")
		return a, nil
	}
	// UNVERIFIED route.
	hist, err := c.get(ctx, fmt.Sprintf("%s/listings/%d/bids", c.baseURL(), listingID))
	if err != nil {
		if ctx.Err() != nil {
			return domain.Auction{}, ctx.Err()
		}
		a.Warnings = append(a.Warnings, "bid history unavailable: "+err.Error())
		return a, nil
	}
	bids, err := decodeBids(hist)
	if err != nil {
		a.Warnings = append(a.Warnings, "bid history could not be decoded: "+err.Error())
		return a, nil
	}
	a.Bids = bids
	return a, nil
}

// ListMyBids implements port.PikAuctionsGateway.
func (c *Client) ListMyBids(ctx context.Context, page int) (domain.MyBidsPage, error) {
	if page < 0 {
		return domain.MyBidsPage{}, fmt.Errorf("page must not be negative")
	}
	if page == 0 {
		page = 1
	}
	// UNVERIFIED route.
	endpoint := fmt.Sprintf("%s/user/bids?page=%d", c.baseURL(), page)
	body, err := c.doAuthed(ctx, http.MethodGet, endpoint, nil, true, true)
	if err != nil {
		return domain.MyBidsPage{}, fmt.Errorf("listing my bids: %w", err)
	}
	items, meta, err := decodeDataList(body)
	if err != nil {
		return domain.MyBidsPage{}, fmt.Errorf("decoding my bids: %w (body: %s)", err, truncateForError(body))
	}
	out := domain.MyBidsPage{Bids: []domain.MyBid{}, Page: page}
	if meta != nil {
		if meta.CurrentPage > 0 {
			out.Page = meta.CurrentPage
		}
		if meta.LastPage > 0 {
			lp := meta.LastPage
			out.LastPage = &lp
		}
		total := meta.Total
		out.Total = &total
	}
	skipped := 0
	for _, raw := range items {
		b, ok := decodeMyBid(raw)
		if !ok {
			skipped++
			continue
		}
		out.Bids = append(out.Bids, b)
	}
	if skipped > 0 {
		out.Warnings = append(out.Warnings, fmt.Sprintf("%d entr(y/ies) had no listing ID and were skipped", skipped))
	}
	return out, nil
}

// PlaceBid implements port.PikAuctionsGateway.
func (c *Client) PlaceBid(ctx context.Context, input domain.PlaceBidInput) (domain.BidResult, error) {
	if err := input.Validate(); err != nil {
		return domain.BidResult{}, err
	}
	// UNVERIFIED route and body key "amount".
	payload, err := json.Marshal(map[string]any{"amount": input.Amount})
	if err != nil {
		return domain.BidResult{}, fmt.Errorf("encode bid payload: %w", err)
	}
	endpoint := fmt.Sprintf("%s/listings/%d/bids", c.baseURL(), input.ListingID)
	body, err := c.doAuthed(ctx, http.MethodPost, endpoint, payload, true, true)
	if err != nil {
		return domain.BidResult{}, fmt.Errorf("place bid on listing %d: %w", input.ListingID, err)
	}
	res := domain.BidResult{ListingID: input.ListingID, Amount: input.Amount}
	if obj := jsonObject(body); obj != nil {
		res.Message = cleanText(jsonString(obj["message"]))
		data := obj
		if d := jsonObject(obj["data"]); d != nil {
			data = d
		}
		if a, ok := decodeAuction(mustJSON(data), input.ListingID); ok && a.IsAuction != nil && *a.IsAuction {
			res.Auction = &a
		}
	}
	return res, nil
}

func mustJSON(obj map[string]json.RawMessage) json.RawMessage {
	b, err := json.Marshal(obj)
	if err != nil {
		return nil
	}
	return b
}

// auctionKeys are the guessed field names, tried in order. All UNVERIFIED.
var auctionKeys = struct {
	current, start, buyNow, minNext, reserveMet, bidCount, bidderCount, watcherCount, startsAt, endsAt, fee []string
}{
	current:      []string{"current_bid", "current_price", "highest_bid", "current_offer", "trenutna_ponuda"},
	start:        []string{"start_price", "starting_price", "initial_price", "start_bid"},
	buyNow:       []string{"buy_now_price", "buy_now", "buy_it_now_price", "kupi_odmah"},
	minNext:      []string{"min_next_bid", "minimum_bid", "next_min_bid", "min_bid", "next_bid"},
	reserveMet:   []string{"reserve_met", "reserve_price_met", "is_reserve_met"},
	bidCount:     []string{"bids_count", "bid_count", "offers_count", "total_bids"},
	bidderCount:  []string{"bidders_count", "bidder_count", "unique_bidders"},
	watcherCount: []string{"watchers_count", "watcher_count", "followers_count", "watching_count"},
	startsAt:     []string{"starts_at", "start_at", "start_date", "auction_start"},
	endsAt:       []string{"ends_at", "end_at", "end_date", "auction_end", "auction_ends_at"},
	fee:          []string{"participation_fee", "participation_credits", "fee_credits", "deposit_credits"},
}

// decodeAuction reads one listing (or auction) payload. fallbackID is used
// when the payload carries no ID. ok is false when no listing ID is known.
func decodeAuction(raw json.RawMessage, fallbackID int) (domain.Auction, bool) {
	root := jsonObject(raw)
	if root == nil {
		return domain.Auction{ListingID: fallbackID}, fallbackID > 0
	}
	if d := jsonObject(root["data"]); d != nil {
		root = d
	}
	listing := root
	wrapped := false
	if l := jsonObject(root["listing"]); l != nil {
		listing, wrapped = l, true
	}
	a := domain.Auction{ListingID: fallbackID}
	// A wrapper (a bid, a my-bids row) has its own "id"; the listing's ID is
	// listing.id or listing_id.
	idKeys := []string{"listing_id", "id"}
	if wrapped {
		idKeys = []string{"id", "listing_id"}
	}
	if id := jsonInt(jsonFirst(listing, idKeys...)); id != nil {
		a.ListingID = *id
	} else if id := jsonInt(root["listing_id"]); id != nil {
		a.ListingID = *id
	}
	a.Title = cleanText(jsonString(listing["title"]))
	if a.ListingID > 0 {
		a.URL = fmt.Sprintf("https://olx.ba/artikal/%d", a.ListingID)
	}

	// Auction data is either a nested object or flat on the listing.
	auc := jsonObject(jsonFirst(root, "auction", "auction_data"))
	if auc == nil {
		auc = jsonObject(jsonFirst(listing, "auction", "auction_data"))
	}
	nested := auc != nil
	scopes := []map[string]json.RawMessage{auc}
	if !nested {
		scopes = []map[string]json.RawMessage{listing}
		if wrapped {
			scopes = append(scopes, root)
		}
	}
	field := func(keys ...string) json.RawMessage {
		for _, obj := range scopes {
			if v := jsonFirst(obj, keys...); v != nil {
				return v
			}
		}
		return nil
	}
	a.CurrentBid = jsonFloat(field(auctionKeys.current...))
	a.StartPrice = jsonFloat(field(auctionKeys.start...))
	a.BuyNowPrice = jsonFloat(field(auctionKeys.buyNow...))
	a.MinNextBid = jsonFloat(field(auctionKeys.minNext...))
	a.ReserveMet = jsonBool(field(auctionKeys.reserveMet...))
	a.BidCount = jsonCount(field(auctionKeys.bidCount...))
	if a.BidCount == nil {
		// "bids" may be a count or the history itself.
		a.BidCount = jsonCount(field("bids"))
	}
	a.BidderCount = jsonCount(field(auctionKeys.bidderCount...))
	a.WatcherCount = jsonCount(field(auctionKeys.watcherCount...))
	a.StartsAt = jsonTimestamp(field(auctionKeys.startsAt...))
	a.EndsAt = jsonTimestamp(field(auctionKeys.endsAt...))
	a.ParticipationCredits = jsonCount(field(auctionKeys.fee...))
	// A listing's own "status" is the listing's (active, finished...), so
	// it only counts inside a nested auction object.
	statusKeys := []string{"auction_status"}
	if nested {
		statusKeys = []string{"status", "state", "auction_status"}
	}
	a.RawStatus = jsonLabel(field(statusKeys...))
	a.Status = domain.NormalizeAuctionStatus(a.RawStatus)
	if a.Status == "" {
		if b := jsonBool(field("auction_ended", "is_ended", "ended")); b != nil && *b {
			a.Status = domain.AuctionStatusEnded
		}
	}

	a.IsAuction = auctionFlag(root, listing, nested, a)
	return a, a.ListingID > 0
}

// auctionFlag decides whether the payload describes an auction: an explicit
// flag or listing type wins; otherwise a nested auction object or any
// auction-only field (current bid, start price, end time, bid count, reserve)
// counts as yes. nil means unclear.
func auctionFlag(root, listing map[string]json.RawMessage, nested bool, a domain.Auction) *bool {
	yes, no := true, false
	for _, obj := range []map[string]json.RawMessage{root, listing} {
		if b := jsonBool(jsonFirst(obj, "is_auction", "auction_enabled")); b != nil {
			return b
		}
		t := strings.ToLower(jsonLabel(jsonFirst(obj, "listing_type", "sale_type", "type")))
		if strings.Contains(t, "auction") || strings.Contains(t, "aukcij") {
			return &yes
		}
	}
	if b := jsonBool(root["auction"]); b != nil {
		if !*b {
			return &no
		}
		return &yes
	}
	if nested || a.CurrentBid != nil || a.StartPrice != nil || a.MinNextBid != nil || a.ReserveMet != nil || a.EndsAt != "" {
		return &yes
	}
	return nil
}

func decodeBids(body []byte) ([]domain.Bid, error) {
	items, _, err := decodeDataList(body)
	if err != nil {
		return nil, err
	}
	bids := []domain.Bid{}
	for _, raw := range items {
		obj := jsonObject(raw)
		if obj == nil {
			continue
		}
		b := domain.Bid{
			Amount:    jsonFloat(jsonFirst(obj, "amount", "price", "bid", "value")),
			CreatedAt: jsonTimestamp(jsonFirst(obj, "created_at", "time", "date", "placed_at")),
			Mine:      jsonBool(jsonFirst(obj, "is_mine", "mine", "own", "is_own")),
		}
		if id := jsonInt(obj["id"]); id != nil {
			b.ID = *id
		}
		if u := jsonObject(obj["user"]); u != nil {
			b.Bidder = cleanText(jsonString(jsonFirst(u, "username", "name")))
		}
		if b.Bidder == "" {
			b.Bidder = cleanText(jsonString(jsonFirst(obj, "username", "bidder", "user_name", "name", "user")))
		}
		if b.Amount == nil && b.CreatedAt == "" && b.ID == 0 {
			continue
		}
		bids = append(bids, b)
	}
	return bids, nil
}

func decodeMyBid(raw json.RawMessage) (domain.MyBid, bool) {
	obj := jsonObject(raw)
	if obj == nil {
		return domain.MyBid{}, false
	}
	a, ok := decodeAuction(raw, 0)
	b := domain.MyBid{
		ListingID:  a.ListingID,
		Title:      a.Title,
		CurrentBid: a.CurrentBid,
		Status:     a.Status,
		RawStatus:  a.RawStatus,
		EndsAt:     a.EndsAt,
		MyBid:      jsonFloat(jsonFirst(obj, "my_bid", "amount", "bid", "price", "my_amount")),
		Leading:    jsonBool(jsonFirst(obj, "leading", "is_leading", "is_winning", "winning", "is_highest")),
		BidAt:      jsonTimestamp(jsonFirst(obj, "bid_at", "created_at", "placed_at")),
	}
	if b.RawStatus == "" {
		b.RawStatus = jsonLabel(obj["status"])
		b.Status = domain.NormalizeAuctionStatus(b.RawStatus)
	}
	return b, ok
}
