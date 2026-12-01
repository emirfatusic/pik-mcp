package service

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/mustafaGlobal/pik-mcp/internal/core/domain"
	"github.com/mustafaGlobal/pik-mcp/internal/core/port"
)

type cloneFakeGateway struct {
	listings    map[int]domain.ListingDetail
	categories  map[int]domain.CategoryDetail
	catAttrs    map[int][]domain.CategoryAttribute
	createCalls []domain.ListingWriteInput
	uploadCalls []struct {
		id      int
		sources []string
	}
	publishCalls []int
	unhideCalls  []int

	nextCreateID int
	uploadErr    error
	publishErr   error
}

func (f *cloneFakeGateway) SearchAds(context.Context, domain.SearchQuery) (domain.SearchResult, error) {
	return domain.SearchResult{}, nil
}
func (f *cloneFakeGateway) Listing(_ context.Context, id int) (domain.ListingDetail, error) {
	d, ok := f.listings[id]
	if !ok {
		return domain.ListingDetail{}, port.ErrNotFound
	}
	return d, nil
}
func (f *cloneFakeGateway) Categories(context.Context) ([]domain.Category, error) { return nil, nil }
func (f *cloneFakeGateway) CategoryAttributes(_ context.Context, catID int) ([]domain.CategoryAttribute, error) {
	return f.catAttrs[catID], nil
}
func (f *cloneFakeGateway) Locations(context.Context) ([]domain.Country, error) { return nil, nil }
func (f *cloneFakeGateway) Cities(context.Context, int) ([]domain.City, error)  { return nil, nil }
func (f *cloneFakeGateway) Brands(context.Context, int) ([]domain.Brand, domain.BrandMeta, error) {
	return nil, domain.BrandMeta{}, nil
}
func (f *cloneFakeGateway) Models(context.Context, int, int) ([]domain.Model, error) {
	return nil, nil
}

// PikDiscoveryGateway
func (f *cloneFakeGateway) SuggestCategories(context.Context, string) ([]domain.CategorySuggestion, error) {
	return nil, nil
}
func (f *cloneFakeGateway) FindCategories(context.Context, string) ([]domain.CategoryMatch, error) {
	return nil, nil
}
func (f *cloneFakeGateway) CategoryChildren(context.Context, int) ([]domain.CategoryDetail, error) {
	return nil, nil
}
func (f *cloneFakeGateway) Category(_ context.Context, id int) (domain.CategoryDetail, error) {
	c, ok := f.categories[id]
	if !ok {
		return domain.CategoryDetail{}, port.ErrNotFound
	}
	return c, nil
}
func (f *cloneFakeGateway) AllCities(context.Context) ([]domain.Country, error) { return nil, nil }
func (f *cloneFakeGateway) City(context.Context, int) (domain.CityDetail, error) {
	return domain.CityDetail{}, nil
}
func (f *cloneFakeGateway) Countries(context.Context) ([]domain.Country, error) { return nil, nil }
func (f *cloneFakeGateway) UserListings(context.Context, string, int) (domain.SearchResult, error) {
	return domain.SearchResult{}, nil
}

// PikWriteGateway
func (f *cloneFakeGateway) CreateListing(_ context.Context, in domain.ListingWriteInput) (domain.ListingMutationResult, error) {
	f.createCalls = append(f.createCalls, in)
	id := f.nextCreateID
	if id == 0 {
		id = 9001
	}
	f.nextCreateID = id + 1
	return domain.ListingMutationResult{ID: id, Status: "draft", URL: "https://olx.ba/artikal/9001"}, nil
}
func (f *cloneFakeGateway) UpdateListing(context.Context, int, domain.ListingWriteInput) (domain.ListingMutationResult, error) {
	return domain.ListingMutationResult{}, nil
}
func (f *cloneFakeGateway) PublishListing(_ context.Context, id int) (domain.ListingMutationResult, error) {
	f.publishCalls = append(f.publishCalls, id)
	if f.publishErr != nil {
		return domain.ListingMutationResult{}, f.publishErr
	}
	return domain.ListingMutationResult{ID: id, Status: "active", URL: "https://olx.ba/artikal/9001"}, nil
}
func (f *cloneFakeGateway) DeleteListing(context.Context, int) (domain.ListingMutationResult, error) {
	return domain.ListingMutationResult{}, nil
}
func (f *cloneFakeGateway) FinishListing(context.Context, int) (domain.ListingMutationResult, error) {
	return domain.ListingMutationResult{}, nil
}
func (f *cloneFakeGateway) HideListing(context.Context, int) (domain.ListingMutationResult, error) {
	return domain.ListingMutationResult{}, nil
}
func (f *cloneFakeGateway) UnhideListing(_ context.Context, id int) (domain.ListingMutationResult, error) {
	f.unhideCalls = append(f.unhideCalls, id)
	return domain.ListingMutationResult{ID: id, Status: "active"}, nil
}
func (f *cloneFakeGateway) RefreshListing(context.Context, int) (domain.ListingMutationResult, error) {
	return domain.ListingMutationResult{}, nil
}
func (f *cloneFakeGateway) UploadListingImages(_ context.Context, id int, sources []string) (domain.ImageUploadResult, error) {
	f.uploadCalls = append(f.uploadCalls, struct {
		id      int
		sources []string
	}{id: id, sources: append([]string(nil), sources...)})
	if f.uploadErr != nil {
		return domain.ImageUploadResult{}, f.uploadErr
	}
	return domain.ImageUploadResult{ListingID: id, Uploaded: len(sources), Images: sources}, nil
}
func (f *cloneFakeGateway) DeleteListingImage(context.Context, int, string) (domain.ListingMutationResult, error) {
	return domain.ListingMutationResult{}, nil
}
func (f *cloneFakeGateway) SetMainListingImage(context.Context, int, string) (domain.ListingMutationResult, error) {
	return domain.ListingMutationResult{}, nil
}
func (f *cloneFakeGateway) SponsorListing(context.Context, int, domain.SponsorPriceRequest) (domain.ListingMutationResult, error) {
	return domain.ListingMutationResult{}, nil
}
func (f *cloneFakeGateway) SetDiscount(context.Context, int, domain.DiscountRequest) (domain.ListingMutationResult, error) {
	return domain.ListingMutationResult{}, nil
}
func (f *cloneFakeGateway) FinishDiscount(context.Context, int) (domain.ListingMutationResult, error) {
	return domain.ListingMutationResult{}, nil
}

func sampleCloneGateway() *cloneFakeGateway {
	regPrice := 25000.0
	return &cloneFakeGateway{
		listings: map[int]domain.ListingDetail{
			101: {
				ID:               101,
				Title:            "Golf 7 2.0 TDI",
				ShortDescription: "Odlicno stanje",
				Additional:       domain.Additional{Description: "Servisna knjiga, prvi vlasnik."},
				CategoryID:       18,
				Category:         domain.Ref{ID: 18, Name: "Automobili"},
				Brand:            domain.Ref{ID: 5, Name: "Volkswagen"},
				ModelID:          42,
				Model:            domain.Ref{ID: 42, Name: "Golf"},
				Price:            22000,
				RegularPrice:     &regPrice,
				HasDiscount:      true,
				ShowPrice:        true,
				ListingType:      "sell",
				State:            "used",
				Status:           "expired",
				Quantity:         1,
				SkuNumber:        "CAR-101",
				FreeDelivery:     false,
				Cities:           []domain.City{{ID: 139, Name: "Sarajevo", CantonID: 9}},
				Images:           []string{"https://cdn.olx.ba/img1.jpg", "https://cdn.olx.ba/img2.jpg"},
				Attributes: []domain.Attribute{
					{ID: 1, Code: "gorivo", Type: "string", Value: "Dizel"},
					{ID: 2, Code: "godiste", Type: "string", Value: "2018"},
					{ID: 3, Code: "klima", Type: "string", Value: "1"},
					{ID: 4, Code: "tempomat", Type: "string", Value: "0"},
					{ID: 5, Code: "navigacija", Type: "bool", Value: false},
				},
			},
			202: {
				ID:         202,
				Title:      "Hidden Phone",
				CategoryID: 20,
				Category:   domain.Ref{ID: 20, Name: "Mobiteli"},
				Price:      600,
				ShowPrice:  true,
				Status:     "hidden",
				State:      "used",
			},
			203: {
				ID:         203,
				Title:      "Draft Laptop",
				CategoryID: 20,
				Category:   domain.Ref{ID: 20, Name: "Laptopi"},
				Price:      1200,
				ShowPrice:  true,
				Status:     "draft",
				State:      "new",
			},
			204: {
				ID:         204,
				Title:      "Active Bike",
				CategoryID: 20,
				Price:      500,
				Status:     "active",
			},
		},
		categories: map[int]domain.CategoryDetail{
			18: {ID: 18, Name: "Automobili", ListingFee: 15.0, BaseListingPrice: 10.0},
			20: {ID: 20, Name: "Mobiteli", ListingFee: 0},
		},
		catAttrs: map[int][]domain.CategoryAttribute{
			18: {
				{ID: 1, Name: "gorivo", DisplayName: "Gorivo", Type: "enum", InputType: "select", Options: []string{"Dizel", "Benzin", "Hibrid"}},
				{ID: 2, Name: "godiste", DisplayName: "Godište", Type: "number", InputType: "number"},
				{ID: 3, Name: "klima", DisplayName: "Klima", Type: "bool", InputType: "checkbox"},
				{ID: 4, Name: "tempomat", DisplayName: "Tempomat", Type: "bool", InputType: "checkbox"},
				{ID: 5, Name: "navigacija", DisplayName: "Navigacija", Type: "bool", InputType: "checkbox"},
			},
		},
	}
}

func TestCloneListingDryRunMappingOverridesAndFee(t *testing.T) {
	gw := sampleCloneGateway()
	newPrice := 23500.0

	res, err := CloneListing(context.Background(), gw, 101, CloneListingOptions{
		Title:      "Golf 7 2.0 TDI Facelift",
		Price:      &newPrice,
		AttrSpecs:  []string{"gorivo:Benzin", "tempomat:true"},
		CopyImages: true,
		DryRun:     true,
	})
	if err != nil {
		t.Fatalf("CloneListing dry-run: %v", err)
	}
	if !res.DryRun {
		t.Errorf("expected DryRun=true")
	}
	if len(gw.createCalls) != 0 || len(gw.uploadCalls) != 0 || len(gw.publishCalls) != 0 {
		t.Fatalf("dry-run must not mutate PIK")
	}
	if !res.Fee.IsPaid || res.Fee.EstimatedFee != 15.0 || res.Fee.Currency != "KM" {
		t.Errorf("unexpected fee: %+v", res.Fee)
	}
	if res.MappedInput.Title != "Golf 7 2.0 TDI Facelift" {
		t.Errorf("title = %q", res.MappedInput.Title)
	}
	if res.MappedInput.Price == nil || *res.MappedInput.Price != 23500.0 {
		t.Errorf("price = %v", res.MappedInput.Price)
	}
	if res.MappedInput.CategoryID == nil || *res.MappedInput.CategoryID != 18 {
		t.Errorf("category_id = %v", res.MappedInput.CategoryID)
	}
	if res.MappedInput.BrandID == nil || *res.MappedInput.BrandID != 5 {
		t.Errorf("brand_id = %v", res.MappedInput.BrandID)
	}
	if res.MappedInput.ModelID == nil || *res.MappedInput.ModelID != 42 {
		t.Errorf("model_id = %v", res.MappedInput.ModelID)
	}
	if res.MappedInput.CityID == nil || *res.MappedInput.CityID != 139 {
		t.Errorf("city_id = %v", res.MappedInput.CityID)
	}

	// Verify attribute mapping: gorivo overridden to Benzin, godiste parsed as int64(2018),
	// klima mapped to true, tempomat overridden to true, navigacija (false) omitted.
	attrMap := map[int]any{}
	for _, a := range res.MappedInput.Attributes {
		attrMap[a.ID] = a.Value
	}
	if attrMap[1] != "Benzin" {
		t.Errorf("attr 1 (gorivo) = %#v, want Benzin", attrMap[1])
	}
	if attrMap[2] != int64(2018) {
		t.Errorf("attr 2 (godiste) = %#v, want int64(2018)", attrMap[2])
	}
	if attrMap[3] != true {
		t.Errorf("attr 3 (klima) = %#v, want true", attrMap[3])
	}
	if attrMap[4] != true {
		t.Errorf("attr 4 (tempomat) = %#v, want true", attrMap[4])
	}
	if _, exists := attrMap[5]; exists {
		t.Errorf("undeclared false checkbox attr 5 should be omitted, got %#v", attrMap[5])
	}
}

func TestCloneListingUsesRegularPriceWhenDiscounted(t *testing.T) {
	gw := sampleCloneGateway()
	res, err := CloneListing(context.Background(), gw, 101, CloneListingOptions{DryRun: true})
	if err != nil {
		t.Fatalf("CloneListing: %v", err)
	}
	if res.MappedInput.Price == nil || *res.MappedInput.Price != 25000.0 {
		t.Errorf("expected regular_price 25000, got %v", res.MappedInput.Price)
	}
}

func TestCloneListingLiveWithImagesAndPublish(t *testing.T) {
	gw := sampleCloneGateway()
	res, err := CloneListing(context.Background(), gw, 101, CloneListingOptions{
		CopyImages: true,
		Publish:    true,
	})
	if err != nil {
		t.Fatalf("CloneListing live: %v", err)
	}
	if res.DryRun {
		t.Errorf("expected DryRun=false")
	}
	if res.NewID != 9001 || res.NewStatus != "active" {
		t.Errorf("unexpected new listing: id=%d status=%q", res.NewID, res.NewStatus)
	}
	if len(gw.createCalls) != 1 {
		t.Fatalf("createCalls = %d, want 1", len(gw.createCalls))
	}
	if len(gw.uploadCalls) != 1 || len(gw.uploadCalls[0].sources) != 2 {
		t.Fatalf("uploadCalls = %+v, want 2 images", gw.uploadCalls)
	}
	if len(gw.publishCalls) != 1 || gw.publishCalls[0] != 9001 {
		t.Fatalf("publishCalls = %+v, want [9001]", gw.publishCalls)
	}
}

func TestCloneListingImageUploadFailureSkipsPublish(t *testing.T) {
	gw := sampleCloneGateway()
	gw.uploadErr = errors.New("cdn timeout")

	res, err := CloneListing(context.Background(), gw, 101, CloneListingOptions{
		CopyImages: true,
		Publish:    true,
	})
	if err == nil || !strings.Contains(err.Error(), "copying 2 image(s) failed") {
		t.Fatalf("expected image upload error, got %v", err)
	}
	if res.NewID != 9001 {
		t.Errorf("expected partial result with NewID=9001, got %d", res.NewID)
	}
	if len(gw.publishCalls) != 0 {
		t.Errorf("publish must not be called when image copy fails")
	}
}

func TestRelistListingStrategies(t *testing.T) {
	t.Run("hidden uses unhide", func(t *testing.T) {
		gw := sampleCloneGateway()
		res, err := RelistListing(context.Background(), gw, 202, RelistListingOptions{})
		if err != nil {
			t.Fatalf("RelistListing hidden: %v", err)
		}
		if res.Strategy != RelistStrategyUnhide {
			t.Errorf("strategy = %q, want unhide", res.Strategy)
		}
		if len(gw.unhideCalls) != 1 || gw.unhideCalls[0] != 202 {
			t.Errorf("unhideCalls = %+v", gw.unhideCalls)
		}
		if len(gw.createCalls) != 0 {
			t.Errorf("unexpected createCalls")
		}
	})

	t.Run("draft uses publish", func(t *testing.T) {
		gw := sampleCloneGateway()
		res, err := RelistListing(context.Background(), gw, 203, RelistListingOptions{})
		if err != nil {
			t.Fatalf("RelistListing draft: %v", err)
		}
		if res.Strategy != RelistStrategyPublish {
			t.Errorf("strategy = %q, want publish", res.Strategy)
		}
		if len(gw.publishCalls) != 1 || gw.publishCalls[0] != 203 {
			t.Errorf("publishCalls = %+v", gw.publishCalls)
		}
	})

	t.Run("expired uses clone_and_publish with images by default", func(t *testing.T) {
		gw := sampleCloneGateway()
		res, err := RelistListing(context.Background(), gw, 101, RelistListingOptions{})
		if err != nil {
			t.Fatalf("RelistListing expired: %v", err)
		}
		if res.Strategy != RelistStrategyCloneAndPublish {
			t.Errorf("strategy = %q, want clone_and_publish", res.Strategy)
		}
		if !res.Fee.IsPaid || res.Fee.EstimatedFee != 15.0 {
			t.Errorf("expected paid fee 15.0, got %+v", res.Fee)
		}
		if res.ListingID != 9001 || res.Status != "active" {
			t.Errorf("unexpected result: id=%d status=%q", res.ListingID, res.Status)
		}
		if len(gw.createCalls) != 1 || len(gw.uploadCalls) != 1 || len(gw.publishCalls) != 1 {
			t.Errorf("expected create+upload+publish, got create=%d upload=%d publish=%d", len(gw.createCalls), len(gw.uploadCalls), len(gw.publishCalls))
		}
	})

	t.Run("expired dry-run does not mutate", func(t *testing.T) {
		gw := sampleCloneGateway()
		copyImg := false
		res, err := RelistListing(context.Background(), gw, 101, RelistListingOptions{
			CopyImages: &copyImg,
			DryRun:     true,
		})
		if err != nil {
			t.Fatalf("RelistListing dry-run: %v", err)
		}
		if !res.DryRun || res.MappedInput == nil || res.CopyImages {
			t.Errorf("unexpected dry-run result: %+v", res)
		}
		if len(gw.createCalls) != 0 || len(gw.uploadCalls) != 0 || len(gw.publishCalls) != 0 {
			t.Errorf("dry-run must not mutate")
		}
	})

	t.Run("active listing returns error", func(t *testing.T) {
		gw := sampleCloneGateway()
		if _, err := RelistListing(context.Background(), gw, 204, RelistListingOptions{}); err == nil {
			t.Fatalf("expected error for already active listing")
		}
	})
}
