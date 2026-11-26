package service

import (
	"context"
	"strings"
	"testing"

	"github.com/mustafaGlobal/pik-mcp/internal/core/domain"
	"github.com/mustafaGlobal/pik-mcp/internal/core/port"
)

type draftStubGateway struct {
	cat   domain.CategoryDetail
	attrs []domain.CategoryAttribute
}

func (g *draftStubGateway) SearchAds(context.Context, domain.SearchQuery) (domain.SearchResult, error) {
	return domain.SearchResult{}, nil
}
func (g *draftStubGateway) Listing(context.Context, int) (domain.ListingDetail, error) {
	return domain.ListingDetail{}, nil
}
func (g *draftStubGateway) Categories(context.Context) ([]domain.Category, error) { return nil, nil }
func (g *draftStubGateway) CategoryAttributes(context.Context, int) ([]domain.CategoryAttribute, error) {
	return g.attrs, nil
}
func (g *draftStubGateway) Locations(context.Context) ([]domain.Country, error) { return nil, nil }
func (g *draftStubGateway) Cities(context.Context, int) ([]domain.City, error)  { return nil, nil }
func (g *draftStubGateway) Brands(context.Context, int) ([]domain.Brand, domain.BrandMeta, error) {
	return nil, domain.BrandMeta{}, nil
}
func (g *draftStubGateway) Models(context.Context, int, int) ([]domain.Model, error) { return nil, nil }

// PikDiscoveryGateway methods
func (g *draftStubGateway) SuggestCategories(context.Context, string) ([]domain.CategorySuggestion, error) {
	return nil, nil
}
func (g *draftStubGateway) FindCategories(context.Context, string) ([]domain.CategoryMatch, error) {
	return nil, nil
}
func (g *draftStubGateway) CategoryChildren(context.Context, int) ([]domain.CategoryDetail, error) {
	return nil, nil
}
func (g *draftStubGateway) Category(context.Context, int) (domain.CategoryDetail, error) {
	return g.cat, nil
}
func (g *draftStubGateway) AllCities(context.Context) ([]domain.Country, error) { return nil, nil }
func (g *draftStubGateway) City(context.Context, int) (domain.CityDetail, error) {
	return domain.CityDetail{}, nil
}
func (g *draftStubGateway) Countries(context.Context) ([]domain.Country, error) { return nil, nil }
func (g *draftStubGateway) UserListings(context.Context, string, int) (domain.SearchResult, error) {
	return domain.SearchResult{}, nil
}

var _ port.PikDiscoveryGateway = (*draftStubGateway)(nil)

func TestValidateListingDraftErrorsAndPaidFee(t *testing.T) {
	gw := &draftStubGateway{
		cat: domain.CategoryDetail{
			ID:               18,
			Name:             "Automobili",
			BrandRequired:    true,
			ModelRequired:    true,
			ShowCondition:    true,
			ShowPrice:        true,
			ListingFee:       70,
			BaseListingPrice: 18,
		},
		attrs: []domain.CategoryAttribute{
			{ID: 7, Name: "gorivo", DisplayName: "Gorivo", InputType: "select", Options: []string{"Dizel", "Benzin"}, Required: true},
			{ID: 8, Name: "godiste", DisplayName: "Godište", Type: "number", Required: true},
		},
	}

	catID := 18
	longTitle := strings.Repeat("A", 70)
	res, err := ValidateListingDraft(context.Background(), gw, domain.ListingWriteInput{
		Title:      longTitle,
		CategoryID: &catID,
	}, []string{"gorivo:raketa"})
	if err != nil {
		t.Fatalf("ValidateListingDraft error: %v", err)
	}
	if res.Valid {
		t.Fatalf("expected invalid draft, got valid")
	}
	if res.TitleLength != 70 || res.TitleMaxLength != 65 {
		t.Fatalf("unexpected title lengths: %d / %d", res.TitleLength, res.TitleMaxLength)
	}
	if !res.Fee.IsPaid || res.Fee.EstimatedFee != 70 || !res.RequiresConfirm {
		t.Fatalf("expected paid category fee=70 and requires_confirm=true, got %+v", res.Fee)
	}
	if len(res.MissingRequiredAttributes) != 2 {
		t.Fatalf("expected 2 missing required attributes, got %d: %+v", len(res.MissingRequiredAttributes), res.MissingRequiredAttributes)
	}
	codes := make(map[string]bool)
	for _, e := range res.Errors {
		codes[e.Field+":"+e.Code] = true
	}
	for _, want := range []string{"title:max_length", "brand_id:required", "model_id:required", "attrs:invalid_attribute"} {
		if !codes[want] {
			t.Errorf("expected error %q in %+v", want, res.Errors)
		}
	}
}

func TestValidateListingDraftValid(t *testing.T) {
	gw := &draftStubGateway{
		cat: domain.CategoryDetail{
			ID:            39,
			Name:          "Laptopi",
			BrandRequired: true,
			ShowCondition: true,
			ShowPrice:     true,
		},
		attrs: []domain.CategoryAttribute{
			{ID: 10, Name: "ram", DisplayName: "RAM", InputType: "select", Options: []string{"8 GB", "16 GB"}, Required: true},
		},
	}

	catID := 39
	brandID := 12
	cityID := 120
	price := 1250.0
	res, err := ValidateListingDraft(context.Background(), gw, domain.ListingWriteInput{
		Title:       "ThinkPad T14 Gen 2",
		Description: "Odlican laptop sa 16GB RAM",
		CategoryID:  &catID,
		BrandID:     &brandID,
		CityID:      &cityID,
		Price:       &price,
		State:       "used",
	}, []string{"ram:16 GB"})
	if err != nil {
		t.Fatalf("ValidateListingDraft error: %v", err)
	}
	if !res.Valid {
		t.Fatalf("expected valid draft, got errors: %+v", res.Errors)
	}
	if res.Fee.IsPaid || res.RequiresConfirm {
		t.Fatalf("expected free category, got fee=%+v", res.Fee)
	}
	if len(res.ResolvedAttributes) != 1 || res.ResolvedAttributes[0].ID != 10 {
		t.Fatalf("expected resolved attribute id=10, got %+v", res.ResolvedAttributes)
	}
}
