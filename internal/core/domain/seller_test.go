package domain

import (
	"testing"
)

func TestParseListingState(t *testing.T) {
	if st, err := ParseListingState(""); err != nil || st != ListingStateActive {
		t.Fatalf("empty state = (%q, %v), want active", st, err)
	}
	for _, valid := range []string{"active", "FINISHED", "Inactive", "expired", "hidden"} {
		if _, err := ParseListingState(valid); err != nil {
			t.Errorf("valid state %q failed: %v", valid, err)
		}
	}
	if _, err := ParseListingState("draft"); err == nil {
		t.Fatal("expected invalid state error")
	}
}

func TestListingWriteValidation(t *testing.T) {
	cat := 18
	neg := -5.0
	if err := (ListingWriteInput{}).ValidateCreate(); err == nil {
		t.Fatal("expected title error")
	}
	if err := (ListingWriteInput{Title: "Golf 7"}).ValidateCreate(); err == nil {
		t.Fatal("expected category_id error")
	}
	if err := (ListingWriteInput{Title: "Golf 7", CategoryID: &cat, ListingType: "trade"}).ValidateCreate(); err == nil {
		t.Fatal("expected invalid listing_type error")
	}
	if err := (ListingWriteInput{Title: "Golf 7", CategoryID: &cat, Price: &neg}).ValidateCreate(); err == nil {
		t.Fatal("expected negative price error")
	}
	if err := (ListingWriteInput{Title: "Golf 7", CategoryID: &cat, ListingType: "sell", State: "used"}).ValidateCreate(); err != nil {
		t.Fatalf("unexpected valid create error: %v", err)
	}

	if err := (ListingWriteInput{}).ValidateUpdate(); err == nil {
		t.Fatal("expected empty update error")
	}
	if err := (ListingWriteInput{Title: "Updated"}).ValidateUpdate(); err != nil {
		t.Fatalf("unexpected update error: %v", err)
	}
}

func TestSponsorAndDiscountValidation(t *testing.T) {
	if err := (SponsorPriceRequest{Type: 1, Days: 7, RefreshEvery: 6, Locations: []string{"homepage"}}).Validate(); err != nil {
		t.Fatalf("valid sponsor request failed: %v", err)
	}
	if err := (SponsorPriceRequest{Type: 9, Days: 7, RefreshEvery: 0}).Validate(); err == nil {
		t.Fatal("expected invalid type error")
	}
	if err := (SponsorPriceRequest{Type: 0, Days: 10, RefreshEvery: 0}).Validate(); err == nil {
		t.Fatal("expected invalid days error")
	}
	if err := (SponsorPriceRequest{Type: 0, Days: 7, RefreshEvery: 12}).Validate(); err == nil {
		t.Fatal("expected invalid refresh_every error")
	}

	if err := (DiscountRequest{Price: 150, Days: 7}).Validate(); err != nil {
		t.Fatalf("valid discount failed: %v", err)
	}
	if err := (DiscountRequest{Price: 0, Days: 7}).Validate(); err == nil {
		t.Fatal("expected zero price error")
	}
	if err := (DiscountRequest{Price: 100, Days: 14}).Validate(); err == nil {
		t.Fatal("expected invalid discount days error")
	}
}

func TestResolveWriteAttributes(t *testing.T) {
	minY := 1990.0
	maxY := 2026.0
	set := AttributeSet{
		CategoryID: 18,
		Descriptors: []AttributeDescriptor{
			{ID: 7, Code: "gorivo", Name: "Gorivo", Type: "enum", Values: []string{"Dizel", "Benzin"}},
			{ID: 8, Code: "godiste", Name: "Godište", Type: "number", Min: &minY, Max: &maxY},
			{ID: 9, Code: "klima", Name: "Klima", Type: "bool"},
		},
	}

	got, err := ResolveWriteAttributes(set, []string{"gorivo:dizel;godiste:2015", "klima:true"})
	if err != nil {
		t.Fatalf("ResolveWriteAttributes: %v", err)
	}
	if len(got) != 3 || got[0].ID != 7 || got[0].Value != "Dizel" || got[1].ID != 8 || got[1].Value != int64(2015) || got[2].ID != 9 || got[2].Value != true {
		t.Fatalf("unexpected attributes: %+v", got)
	}

	if _, err := ResolveWriteAttributes(set, []string{"gorivo:nuklearno"}); err == nil {
		t.Fatal("expected enum validation error")
	}
	if _, err := ResolveWriteAttributes(set, []string{"godiste:1950"}); err == nil {
		t.Fatal("expected min bound error")
	}
}
