package domain

import (
	"math"
	"strings"
	"testing"
	"time"
)

func fp(v float64) *float64 { return &v }

func TestPlaceBidInputValidate(t *testing.T) {
	for _, tc := range []struct {
		in   PlaceBidInput
		want string
	}{
		{PlaceBidInput{ListingID: 0, Amount: 10}, "listing_id"},
		{PlaceBidInput{ListingID: 1, Amount: 0}, "positive"},
		{PlaceBidInput{ListingID: 1, Amount: -5}, "positive"},
		{PlaceBidInput{ListingID: 1, Amount: math.NaN()}, "positive"},
		{PlaceBidInput{ListingID: 1, Amount: math.Inf(1)}, "positive"},
		{PlaceBidInput{ListingID: 1, Amount: MaxBidAmount + 1}, "exceed"},
	} {
		err := tc.in.Validate()
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("%+v: want error containing %q, got %v", tc.in, tc.want, err)
		}
	}
	if err := (PlaceBidInput{ListingID: 1, Amount: 12.5}).Validate(); err != nil {
		t.Fatalf("valid input rejected: %v", err)
	}
}

func TestPlaceBidCheckAgainst(t *testing.T) {
	yes, no := true, false
	now := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	future := now.Add(time.Hour).Format(time.RFC3339)
	past := now.Add(-time.Minute).Format(time.RFC3339)
	in := PlaceBidInput{ListingID: 7, Amount: 100}
	for _, tc := range []struct {
		name string
		a    Auction
		want string // "" = allowed
	}{
		{"unknown listing", Auction{}, "could not confirm"},
		{"not an auction", Auction{IsAuction: &no}, "could not confirm"},
		{"ended status", Auction{IsAuction: &yes, Status: AuctionStatusEnded}, "has ended"},
		{"upcoming", Auction{IsAuction: &yes, Status: AuctionStatusUpcoming}, "not started"},
		{"end in past", Auction{IsAuction: &yes, EndsAt: past}, "ended at"},
		{"below min next", Auction{IsAuction: &yes, EndsAt: future, MinNextBid: fp(105), CurrentBid: fp(90)}, "minimum next bid"},
		{"at min next", Auction{IsAuction: &yes, MinNextBid: fp(100)}, ""},
		{"not above current", Auction{IsAuction: &yes, CurrentBid: fp(100)}, "above the current bid"},
		{"above current", Auction{IsAuction: &yes, CurrentBid: fp(99)}, ""},
		{"below start", Auction{IsAuction: &yes, StartPrice: fp(150)}, "start price"},
		{"no numbers known", Auction{IsAuction: &yes, EndsAt: future}, ""},
		{"garbage end time ignored", Auction{IsAuction: &yes, EndsAt: "soon"}, ""},
	} {
		err := in.CheckAgainst(tc.a, now)
		if tc.want == "" {
			if err != nil {
				t.Fatalf("%s: unexpected error %v", tc.name, err)
			}
			continue
		}
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("%s: want error containing %q, got %v", tc.name, tc.want, err)
		}
	}
}

func TestNormalizeAuctionStatus(t *testing.T) {
	for raw, want := range map[string]string{
		"":           "",
		"active":     AuctionStatusActive,
		"Aktivna":    AuctionStatusActive,
		"U toku":     AuctionStatusActive,
		"Završena":   AuctionStatusEnded,
		"ended":      AuctionStatusEnded,
		"Prodano":    AuctionStatusEnded,
		"Uskoro":     AuctionStatusUpcoming,
		"scheduled":  AuctionStatusUpcoming,
		"nešto novo": "",
	} {
		if got := NormalizeAuctionStatus(raw); got != want {
			t.Fatalf("NormalizeAuctionStatus(%q) = %q, want %q", raw, got, want)
		}
	}
}

func TestNormalizeAuctionSearch(t *testing.T) {
	q, err := NormalizeAuctionSearch(AuctionSearchQuery{})
	if err != nil || q.Page != 1 {
		t.Fatalf("default page: %+v %v", q, err)
	}
	if _, err := NormalizeAuctionSearch(AuctionSearchQuery{Page: -1}); err == nil {
		t.Fatal("negative page must fail")
	}
	if _, err := NormalizeAuctionSearch(AuctionSearchQuery{CategoryID: -3}); err == nil {
		t.Fatal("negative category must fail")
	}
}
