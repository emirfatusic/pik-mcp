package domain

import (
	"fmt"
	"math"
	"strings"
	"time"
)

// OLX.ba auctions ("Aukcije").
//
// An auction is an ordinary listing sold by bidding: it has a start price, an
// optional hidden reserve ("minimalna cijena"), an optional buy-now price
// ("Kupi odmah") and an end time. Bidding is manual: every bid is submitted
// by the bidder, the site shows the minimum next bid, and a bid in the last
// three minutes extends the end by three minutes ("fer završetak"). The first
// bid on an auction reserves a participation fee in PIK credits (20 credits
// in December 2026), refunded when the bidder does not win. OLX.ba states
// that every bid is binding ("Svaka dostavljena ponuda na aukciji je
// obavezujuća").
//
// Pointer fields are nil when OLX.ba did not report the value; the API shape
// of auctions has not been verified live, so callers must treat nil as
// "unknown", never as zero.

// MaxBidAmount bounds bids so a typo (or an LLM hallucination) cannot submit
// an absurd binding bid.
const MaxBidAmount = MaxOfferPrice

// Auction is the bidding state of one auction listing.
type Auction struct {
	ListingID int `json:"listing_id"`
	// IsAuction is true when the payload carried auction data, false when
	// OLX.ba says the listing is not an auction, nil when unclear.
	IsAuction *bool  `json:"is_auction"`
	Title     string `json:"title,omitempty"`
	URL       string `json:"url,omitempty"`
	// Status is "active", "upcoming", "ended", or "" when OLX.ba gave no
	// usable signal; RawStatus keeps the OLX.ba label.
	Status    string `json:"status,omitempty"`
	RawStatus string `json:"raw_status,omitempty"`
	// CurrentBid is the highest bid so far ("Trenutna ponuda"); nil before
	// the first bid or when unknown.
	CurrentBid  *float64 `json:"current_bid"`
	StartPrice  *float64 `json:"start_price"`
	BuyNowPrice *float64 `json:"buy_now_price"`
	// MinNextBid is the smallest bid OLX.ba accepts next, when it reports
	// one. The increment rules are not published, so it is never computed.
	MinNextBid   *float64 `json:"min_next_bid"`
	ReserveMet   *bool    `json:"reserve_met"`
	BidCount     *int     `json:"bid_count"`
	BidderCount  *int     `json:"bidder_count"`
	WatcherCount *int     `json:"watcher_count"`
	StartsAt     string   `json:"starts_at,omitempty"`
	EndsAt       string   `json:"ends_at,omitempty"`
	// ParticipationCredits is the PIK credit fee reserved by the first bid.
	ParticipationCredits *int `json:"participation_credits"`
	// Bids is the bid history ("Historija ponuda") in the order OLX.ba
	// returns it, with bidder names masked by OLX.ba. Only GetAuction fills
	// it.
	Bids     []Bid    `json:"bids,omitempty"`
	Warnings []string `json:"warnings,omitempty"`
}

// Bid is one entry of an auction's bid history.
type Bid struct {
	ID        int      `json:"id,omitempty"`
	Amount    *float64 `json:"amount"`
	Bidder    string   `json:"bidder,omitempty"`
	Mine      *bool    `json:"mine,omitempty"`
	CreatedAt string   `json:"created_at,omitempty"`
}

// Auction status values.
const (
	AuctionStatusActive   = "active"
	AuctionStatusUpcoming = "upcoming"
	AuctionStatusEnded    = "ended"
)

// NormalizeAuctionStatus maps an OLX.ba auction status label to one of the
// AuctionStatus* values, or "" when the label is unknown.
func NormalizeAuctionStatus(raw string) string {
	s := foldBosnian(strings.ToLower(strings.TrimSpace(raw)))
	switch {
	case s == "":
		return ""
	case strings.Contains(s, "upcoming") || strings.Contains(s, "scheduled") || strings.Contains(s, "uskoro") || strings.Contains(s, "zakazan") || strings.Contains(s, "pending"):
		return AuctionStatusUpcoming
	case strings.Contains(s, "end") || strings.Contains(s, "finish") || strings.Contains(s, "closed") || strings.Contains(s, "zavrs") || strings.Contains(s, "istek") || strings.Contains(s, "prodan") || strings.Contains(s, "sold"):
		return AuctionStatusEnded
	case strings.Contains(s, "active") || strings.Contains(s, "aktiv") || strings.Contains(s, "live") || strings.Contains(s, "u toku") || strings.Contains(s, "running"):
		return AuctionStatusActive
	}
	return ""
}

// AuctionSearchQuery mirrors the filters of the olx.ba/aukcije page.
type AuctionSearchQuery struct {
	Page       int   `json:"page"`
	CategoryID int   `json:"category_id,omitempty"`
	HasBids    *bool `json:"has_bids,omitempty"`
	ReserveMet bool  `json:"reserve_met,omitempty"`
	BuyNow     bool  `json:"buy_now,omitempty"`
	Upcoming   bool  `json:"upcoming,omitempty"`
	Newest     bool  `json:"newest,omitempty"`
}

// NormalizeAuctionSearch validates q and applies defaults.
func NormalizeAuctionSearch(q AuctionSearchQuery) (AuctionSearchQuery, error) {
	if q.Page < 0 {
		return q, fmt.Errorf("page must not be negative")
	}
	if q.Page == 0 {
		q.Page = 1
	}
	if q.CategoryID < 0 {
		return q, fmt.Errorf("category_id must not be negative")
	}
	return q, nil
}

// AuctionsPage is one page of auction search results.
type AuctionsPage struct {
	Query    AuctionSearchQuery `json:"query"`
	Auctions []Auction          `json:"auctions"`
	Page     int                `json:"page"`
	LastPage *int               `json:"last_page"`
	Total    *int               `json:"total"`
	Warnings []string           `json:"warnings,omitempty"`
}

// MyBid is one auction the authenticated user has bid on.
type MyBid struct {
	ListingID  int      `json:"listing_id"`
	Title      string   `json:"title,omitempty"`
	MyBid      *float64 `json:"my_bid"`
	CurrentBid *float64 `json:"current_bid"`
	// Leading is true when the user's bid is the highest, when known.
	Leading   *bool  `json:"leading"`
	Status    string `json:"status,omitempty"`
	RawStatus string `json:"raw_status,omitempty"`
	EndsAt    string `json:"ends_at,omitempty"`
	BidAt     string `json:"bid_at,omitempty"`
}

// MyBidsPage is one page of the user's bids.
type MyBidsPage struct {
	Bids     []MyBid  `json:"bids"`
	Page     int      `json:"page"`
	LastPage *int     `json:"last_page"`
	Total    *int     `json:"total"`
	Warnings []string `json:"warnings,omitempty"`
}

// PlaceBidInput is one binding auction bid.
type PlaceBidInput struct {
	ListingID int     `json:"listing_id"`
	Amount    float64 `json:"amount"`
}

// Validate checks the input without any knowledge of the auction.
func (in PlaceBidInput) Validate() error {
	if in.ListingID <= 0 {
		return fmt.Errorf("listing_id must be positive")
	}
	if math.IsNaN(in.Amount) || math.IsInf(in.Amount, 0) || in.Amount <= 0 {
		return fmt.Errorf("amount must be a positive number of KM (got %v)", in.Amount)
	}
	if in.Amount > MaxBidAmount {
		return fmt.Errorf("amount must not exceed %d KM (got %v)", MaxBidAmount, in.Amount)
	}
	return nil
}

// CheckAgainst refuses a bid that the auction's known state already rules
// out: a listing not confirmed as an auction, an auction that has ended or not started, an end time in the past,
// or an amount below the reported minimum next bid (or, when no minimum is
// reported, not above the current bid or below the start price). Unknown
// values never block.
func (in PlaceBidInput) CheckAgainst(a Auction, now time.Time) error {
	if a.IsAuction == nil || !*a.IsAuction {
		return fmt.Errorf("could not confirm that listing #%d is an auction, so no bid was sent", in.ListingID)
	}
	switch a.Status {
	case AuctionStatusEnded:
		return fmt.Errorf("auction #%d has ended", in.ListingID)
	case AuctionStatusUpcoming:
		return fmt.Errorf("auction #%d has not started yet", in.ListingID)
	}
	if a.EndsAt != "" {
		if end, err := time.Parse(time.RFC3339, a.EndsAt); err == nil && !end.After(now) {
			return fmt.Errorf("auction #%d ended at %s", in.ListingID, a.EndsAt)
		}
	}
	switch {
	case a.MinNextBid != nil:
		if in.Amount < *a.MinNextBid {
			return fmt.Errorf("bid %.2f KM is below the minimum next bid of %.2f KM", in.Amount, *a.MinNextBid)
		}
	case a.CurrentBid != nil:
		if in.Amount <= *a.CurrentBid {
			return fmt.Errorf("bid %.2f KM must be above the current bid of %.2f KM", in.Amount, *a.CurrentBid)
		}
	case a.StartPrice != nil:
		if in.Amount < *a.StartPrice {
			return fmt.Errorf("bid %.2f KM is below the start price of %.2f KM", in.Amount, *a.StartPrice)
		}
	}
	return nil
}

// BidResult is the outcome of a placed bid.
type BidResult struct {
	ListingID int     `json:"listing_id"`
	Amount    float64 `json:"amount"`
	Message   string  `json:"message,omitempty"`
	// Auction is the state OLX.ba returned with the bid, when it did.
	Auction *Auction `json:"auction,omitempty"`
}
