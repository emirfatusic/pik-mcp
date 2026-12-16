package pik

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/mustafaGlobal/pik-mcp/internal/core/domain"
)

func TestSearchAuctionsSendsFiltersAndDecodes(t *testing.T) {
	var gotQuery string
	c := newOffersTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/auctions" || r.Method != http.MethodGet {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		gotQuery = r.URL.RawQuery
		_, _ = io.WriteString(w, `{"data":[
			{"id":81832290,"title":"Iphone 13\u001b[2J","auction":{"current_bid":"1.234,50 KM","start_price":50,"buy_now_price":null,"bids_count":13,"bidders_count":11,"watchers_count":16,"reserve_met":1,"ends_at":"2026-12-18 09:53:00","status":"Aktivna"}},
			{"id":2,"title":"Flat","current_price":10,"end_date":1797000000,"reserve_met":false},
			{"title":"no id"}
		],"meta":{"current_page":2,"last_page":5,"per_page":20,"total":93}}`)
	})
	yes := true
	page, err := c.SearchAuctions(context.Background(), domain.AuctionSearchQuery{Page: 2, CategoryID: 17, HasBids: &yes, ReserveMet: true, BuyNow: true, Upcoming: true, Newest: true})
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	for _, want := range []string{"page=2", "category_id=17", "has_bids=1", "reserve_met=1", "buy_now=1", "upcoming=1", "najnovije=1"} {
		if !strings.Contains(gotQuery, want) {
			t.Fatalf("query %q missing %q", gotQuery, want)
		}
	}
	if len(page.Auctions) != 2 || page.Page != 2 || page.LastPage == nil || *page.LastPage != 5 || page.Total == nil || *page.Total != 93 || len(page.Warnings) != 1 {
		t.Fatalf("unexpected page: %+v", page)
	}
	a := page.Auctions[0]
	if a.ListingID != 81832290 || a.Title != "Iphone 13[2J" || a.URL != "https://olx.ba/artikal/81832290" {
		t.Fatalf("identity not decoded/sanitized: %+v", a)
	}
	if a.CurrentBid == nil || *a.CurrentBid != 1234.5 || a.StartPrice == nil || *a.StartPrice != 50 || a.BuyNowPrice != nil {
		t.Fatalf("prices: %+v", a)
	}
	if a.BidCount == nil || *a.BidCount != 13 || a.BidderCount == nil || *a.BidderCount != 11 || a.WatcherCount == nil || *a.WatcherCount != 16 {
		t.Fatalf("counts: %+v", a)
	}
	if a.ReserveMet == nil || !*a.ReserveMet || a.EndsAt != "2026-12-18T08:53:00Z" || a.Status != domain.AuctionStatusActive || a.IsAuction == nil || !*a.IsAuction {
		t.Fatalf("state: %+v", a)
	}
	b := page.Auctions[1]
	if b.CurrentBid == nil || *b.CurrentBid != 10 || b.EndsAt == "" || b.ReserveMet == nil || *b.ReserveMet || b.IsAuction == nil || !*b.IsAuction {
		t.Fatalf("flat auction: %+v", b)
	}

	if _, err := c.SearchAuctions(context.Background(), domain.AuctionSearchQuery{Page: -1}); err == nil {
		t.Fatal("negative page must fail before any request")
	}
}

func TestGetAuctionReadsStateAndHistoryUncached(t *testing.T) {
	var detailHits atomic.Int32
	c := newOffersTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/listings/55":
			detailHits.Add(1)
			_, _ = io.WriteString(w, `{"id":55,"title":"Sat","status":"active","auction":{"current_bid":120,"min_next_bid":125,"participation_fee":20,"ends_at":"2026-12-18T09:00:00Z"}}`)
		case "/listings/55/bids":
			_, _ = io.WriteString(w, `{"data":[{"id":3,"amount":120,"user":{"username":"v***1"},"created_at":"2026-12-16 10:00:00","is_mine":true},{"id":2,"price":"100","username":"k***a"},{"foo":"bar"}]}`)
		case "/listings/56":
			_, _ = io.WriteString(w, `{"id":56,"title":"Bicikl","price":300,"status":"active"}`)
		case "/listings/57":
			_, _ = io.WriteString(w, `{"id":57,"title":"Auto","is_auction":false}`)
		case "/listings/58":
			_, _ = io.WriteString(w, `{"id":58,"listing_type":"auction","current_bid":5}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})
	ctx := context.Background()
	a, err := c.GetAuction(ctx, 55)
	if err != nil {
		t.Fatalf("get 55: %v", err)
	}
	if a.CurrentBid == nil || *a.CurrentBid != 120 || a.MinNextBid == nil || *a.MinNextBid != 125 || a.ParticipationCredits == nil || *a.ParticipationCredits != 20 {
		t.Fatalf("state: %+v", a)
	}
	if a.Status != "" || a.RawStatus != "" {
		t.Fatalf("listing status must not be read as auction status: %+v", a)
	}
	if len(a.Bids) != 2 || a.Bids[0].Bidder != "v***1" || a.Bids[0].Mine == nil || !*a.Bids[0].Mine || a.Bids[0].CreatedAt != "2026-12-16T09:00:00Z" || a.Bids[1].Amount == nil || *a.Bids[1].Amount != 100 || a.Bids[1].Bidder != "k***a" {
		t.Fatalf("bids: %+v", a.Bids)
	}
	if len(a.Warnings) != 0 {
		t.Fatalf("unexpected warnings: %v", a.Warnings)
	}
	if _, err := c.GetAuction(ctx, 55); err != nil || detailHits.Load() != 2 {
		t.Fatalf("auction state must not be cached: hits=%d err=%v", detailHits.Load(), err)
	}

	plain, err := c.GetAuction(ctx, 56)
	if err != nil || plain.IsAuction != nil || len(plain.Warnings) != 2 {
		t.Fatalf("plain listing must be unclear with warnings (no fields, no history): %+v %v", plain, err)
	}
	not, err := c.GetAuction(ctx, 57)
	if err != nil || not.IsAuction == nil || *not.IsAuction || len(not.Warnings) != 1 {
		t.Fatalf("explicit non-auction: %+v %v", not, err)
	}
	typed, err := c.GetAuction(ctx, 58)
	if err != nil || typed.IsAuction == nil || !*typed.IsAuction || typed.CurrentBid == nil {
		t.Fatalf("typed auction: %+v %v", typed, err)
	}
	if _, err := c.GetAuction(ctx, 0); err == nil {
		t.Fatal("listing 0 must fail")
	}
	if _, err := c.GetAuction(ctx, 99); err == nil {
		t.Fatal("missing listing must fail")
	}
}

func TestListMyBidsAndPlaceBid(t *testing.T) {
	var bidBody map[string]any
	var bidCalls atomic.Int32
	c := newOffersTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tok-offers" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch {
		case r.URL.Path == "/user/bids" && r.Method == http.MethodGet:
			if r.URL.Query().Get("page") != "1" {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			_, _ = io.WriteString(w, `{"data":[{"id":900,"amount":"150","is_winning":true,"created_at":1796148964,"listing":{"id":55,"title":"Sat","auction":{"current_bid":150,"ends_at":"2026-12-18 09:00:00","status":"active"}}},{"id":901,"listing_id":56,"my_bid":10,"leading":false,"status":"Završena"}],"meta":{"current_page":1,"last_page":1,"total":2}}`)
		case r.URL.Path == "/listings/55/bids" && r.Method == http.MethodPost:
			bidCalls.Add(1)
			b, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(b, &bidBody)
			_, _ = io.WriteString(w, `{"message":"Ponuda uspješno dodana.","data":{"id":55,"auction":{"current_bid":160,"bids_count":14}}}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})
	ctx := context.Background()
	mine, err := c.ListMyBids(ctx, 0)
	if err != nil {
		t.Fatalf("my bids: %v", err)
	}
	if len(mine.Bids) != 2 || mine.Total == nil || *mine.Total != 2 {
		t.Fatalf("my bids page: %+v", mine)
	}
	a, b := mine.Bids[0], mine.Bids[1]
	if a.ListingID != 55 || a.Title != "Sat" || a.MyBid == nil || *a.MyBid != 150 || a.CurrentBid == nil || *a.CurrentBid != 150 || a.Leading == nil || !*a.Leading || a.Status != domain.AuctionStatusActive || a.EndsAt != "2026-12-18T08:00:00Z" || a.BidAt == "" {
		t.Fatalf("nested my-bid row: %+v", a)
	}
	if b.ListingID != 56 || b.MyBid == nil || *b.MyBid != 10 || b.Leading == nil || *b.Leading || b.Status != domain.AuctionStatusEnded {
		t.Fatalf("flat my-bid row (must use listing_id, not the row id): %+v", b)
	}

	if _, err := c.PlaceBid(ctx, domain.PlaceBidInput{ListingID: 55, Amount: -1}); err == nil || bidCalls.Load() != 0 {
		t.Fatal("invalid bid must fail before any request")
	}
	res, err := c.PlaceBid(ctx, domain.PlaceBidInput{ListingID: 55, Amount: 160})
	if err != nil {
		t.Fatalf("place bid: %v", err)
	}
	if bidBody["amount"] != 160.0 || len(bidBody) != 1 {
		t.Fatalf("bid body: %v", bidBody)
	}
	if res.ListingID != 55 || res.Amount != 160 || res.Message != "Ponuda uspješno dodana." || res.Auction == nil || res.Auction.BidCount == nil || *res.Auction.BidCount != 14 {
		t.Fatalf("bid result: %+v", res)
	}
}
