package service

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/mustafaGlobal/pik-mcp/internal/core/domain"
	"github.com/mustafaGlobal/pik-mcp/internal/core/port"
)

type mockBulkGateway struct {
	listings       map[int]domain.ListingDetail
	myListings     map[domain.ListingState][]domain.Ad
	refreshLimits  domain.RefreshLimits
	categoryAttrs  map[int][]domain.CategoryAttribute
	failRefreshIDs map[int]error
	failHideIDs    map[int]error
	failUpdateIDs  map[int]error
	failCreateErr  error
	failPublishErr error
	failUploadErr  error

	refreshedIDs []int
	hiddenIDs    []int
	unhiddenIDs  []int
	finishedIDs  []int
	deletedIDs   []int
	publishedIDs []int
	discounts    map[int]domain.DiscountRequest
	updates      map[int]domain.ListingWriteInput
	created      []domain.ListingWriteInput
	uploaded     map[int][]string
	nextCreateID int
}

func newMockBulkGateway() *mockBulkGateway {
	return &mockBulkGateway{
		listings:       map[int]domain.ListingDetail{},
		myListings:     map[domain.ListingState][]domain.Ad{},
		categoryAttrs:  map[int][]domain.CategoryAttribute{},
		failRefreshIDs: map[int]error{},
		failHideIDs:    map[int]error{},
		failUpdateIDs:  map[int]error{},
		discounts:      map[int]domain.DiscountRequest{},
		updates:        map[int]domain.ListingWriteInput{},
		uploaded:       map[int][]string{},
		nextCreateID:   1000,
	}
}

func (m *mockBulkGateway) SearchAds(context.Context, domain.SearchQuery) (domain.SearchResult, error) {
	return domain.SearchResult{}, nil
}
func (m *mockBulkGateway) Listing(_ context.Context, id int) (domain.ListingDetail, error) {
	d, ok := m.listings[id]
	if !ok {
		return domain.ListingDetail{}, port.ErrNotFound
	}
	return d, nil
}
func (m *mockBulkGateway) Categories(context.Context) ([]domain.Category, error) { return nil, nil }
func (m *mockBulkGateway) CategoryAttributes(_ context.Context, catID int) ([]domain.CategoryAttribute, error) {
	return m.categoryAttrs[catID], nil
}
func (m *mockBulkGateway) Locations(context.Context) ([]domain.Country, error) { return nil, nil }
func (m *mockBulkGateway) Cities(context.Context, int) ([]domain.City, error)  { return nil, nil }
func (m *mockBulkGateway) Brands(context.Context, int) ([]domain.Brand, domain.BrandMeta, error) {
	return nil, domain.BrandMeta{}, nil
}
func (m *mockBulkGateway) Models(context.Context, int, int) ([]domain.Model, error) { return nil, nil }

func (m *mockBulkGateway) MyListings(_ context.Context, state domain.ListingState, page int) (domain.SearchResult, error) {
	if page > 1 {
		return domain.SearchResult{}, nil
	}
	ads := m.myListings[state]
	return domain.SearchResult{
		Ads:  ads,
		Meta: domain.SearchMeta{Total: len(ads), LastPage: 1, CurrentPage: 1, PerPage: len(ads)},
	}, nil
}
func (m *mockBulkGateway) ListingLimits(context.Context) (domain.ListingLimits, error) {
	return domain.ListingLimits{}, nil
}
func (m *mockBulkGateway) RefreshLimits(context.Context) (domain.RefreshLimits, error) {
	return m.refreshLimits, nil
}
func (m *mockBulkGateway) SponsorPrice(context.Context, int, domain.SponsorPriceRequest) (domain.SponsorPriceBreakdown, error) {
	return domain.SponsorPriceBreakdown{}, nil
}

func (m *mockBulkGateway) CreateListing(_ context.Context, input domain.ListingWriteInput) (domain.ListingMutationResult, error) {
	if m.failCreateErr != nil {
		return domain.ListingMutationResult{}, m.failCreateErr
	}
	m.created = append(m.created, input)
	id := m.nextCreateID
	m.nextCreateID++
	return domain.ListingMutationResult{ID: id, Status: "draft"}, nil
}
func (m *mockBulkGateway) UpdateListing(_ context.Context, id int, input domain.ListingWriteInput) (domain.ListingMutationResult, error) {
	if err := m.failUpdateIDs[id]; err != nil {
		return domain.ListingMutationResult{}, err
	}
	m.updates[id] = input
	return domain.ListingMutationResult{ID: id, Status: "active"}, nil
}
func (m *mockBulkGateway) PublishListing(_ context.Context, id int) (domain.ListingMutationResult, error) {
	if m.failPublishErr != nil {
		return domain.ListingMutationResult{}, m.failPublishErr
	}
	m.publishedIDs = append(m.publishedIDs, id)
	return domain.ListingMutationResult{ID: id, Status: "active"}, nil
}
func (m *mockBulkGateway) DeleteListing(_ context.Context, id int) (domain.ListingMutationResult, error) {
	m.deletedIDs = append(m.deletedIDs, id)
	return domain.ListingMutationResult{ID: id, Status: "deleted"}, nil
}
func (m *mockBulkGateway) FinishListing(_ context.Context, id int) (domain.ListingMutationResult, error) {
	m.finishedIDs = append(m.finishedIDs, id)
	return domain.ListingMutationResult{ID: id, Status: "finished"}, nil
}
func (m *mockBulkGateway) HideListing(_ context.Context, id int) (domain.ListingMutationResult, error) {
	if err := m.failHideIDs[id]; err != nil {
		return domain.ListingMutationResult{}, err
	}
	m.hiddenIDs = append(m.hiddenIDs, id)
	return domain.ListingMutationResult{ID: id, Status: "hidden"}, nil
}
func (m *mockBulkGateway) UnhideListing(_ context.Context, id int) (domain.ListingMutationResult, error) {
	m.unhiddenIDs = append(m.unhiddenIDs, id)
	return domain.ListingMutationResult{ID: id, Status: "active"}, nil
}
func (m *mockBulkGateway) RefreshListing(_ context.Context, id int) (domain.ListingMutationResult, error) {
	if err := m.failRefreshIDs[id]; err != nil {
		return domain.ListingMutationResult{}, err
	}
	m.refreshedIDs = append(m.refreshedIDs, id)
	return domain.ListingMutationResult{ID: id, Status: "active", Message: "refreshed"}, nil
}
func (m *mockBulkGateway) UploadListingImages(_ context.Context, id int, sources []string) (domain.ImageUploadResult, error) {
	if m.failUploadErr != nil {
		return domain.ImageUploadResult{}, m.failUploadErr
	}
	m.uploaded[id] = append(m.uploaded[id], sources...)
	return domain.ImageUploadResult{ListingID: id, Uploaded: len(sources), Images: sources}, nil
}
func (m *mockBulkGateway) DeleteListingImage(context.Context, int, string) (domain.ListingMutationResult, error) {
	return domain.ListingMutationResult{}, nil
}
func (m *mockBulkGateway) SetMainListingImage(context.Context, int, string) (domain.ListingMutationResult, error) {
	return domain.ListingMutationResult{}, nil
}
func (m *mockBulkGateway) SponsorListing(context.Context, int, domain.SponsorPriceRequest) (domain.ListingMutationResult, error) {
	return domain.ListingMutationResult{}, nil
}
func (m *mockBulkGateway) SetDiscount(_ context.Context, id int, req domain.DiscountRequest) (domain.ListingMutationResult, error) {
	m.discounts[id] = req
	return domain.ListingMutationResult{ID: id, Status: "active"}, nil
}
func (m *mockBulkGateway) FinishDiscount(context.Context, int) (domain.ListingMutationResult, error) {
	return domain.ListingMutationResult{}, nil
}

func TestBulkRefreshQuotaCapAndOldestFirst(t *testing.T) {
	now := time.Date(2026, 11, 21, 12, 0, 0, 0, time.UTC)
	gw := newMockBulkGateway()
	gw.refreshLimits = domain.RefreshLimits{FreeLimit: 5, FreeCount: 3} // 2 remaining free
	gw.myListings[domain.ListingStateActive] = []domain.Ad{
		{ID: 10, Title: "Newest Laptop", CategoryID: 39, Date: now.Add(-2 * time.Hour).Unix()},
		{ID: 20, Title: "Oldest Laptop", CategoryID: 39, Date: now.Add(-72 * time.Hour).Unix()},
		{ID: 30, Title: "Middle Laptop", CategoryID: 39, Date: now.Add(-48 * time.Hour).Unix()},
		{ID: 40, Title: "Other Category", CategoryID: 18, Date: now.Add(-96 * time.Hour).Unix()},
		{ID: 50, Title: "Third Laptop", CategoryID: 39, Date: now.Add(-30 * time.Hour).Unix()},
	}

	// Dry-run first: zero write calls.
	dry, err := BulkRefresh(context.Background(), gw, BulkRefreshOptions{
		FreeOnly:   true,
		CategoryID: 39,
		MinAge:     24 * time.Hour,
		DryRun:     true,
		Now:        func() time.Time { return now },
	})
	if err != nil {
		t.Fatalf("BulkRefresh dry-run: %v", err)
	}
	if len(gw.refreshedIDs) != 0 {
		t.Fatalf("expected 0 writes in dry-run, got %v", gw.refreshedIDs)
	}
	if dry.Total != 3 || dry.Succeeded != 2 || dry.Skipped != 1 || dry.Failed != 0 {
		t.Fatalf("unexpected dry-run summary: %+v", dry)
	}
	if dry.Items[0].ListingID != 20 || dry.Items[1].ListingID != 30 || dry.Items[2].ListingID != 50 {
		t.Fatalf("expected oldest-first ordering [20, 30, 50], got [%d, %d, %d]",
			dry.Items[0].ListingID, dry.Items[1].ListingID, dry.Items[2].ListingID)
	}
	if dry.Items[2].Status != "skipped" || !strings.Contains(dry.Items[2].Message, "free quota exhausted") {
		t.Fatalf("expected item 2 skipped due to quota, got %+v", dry.Items[2])
	}

	// Execute: only oldest 2 get refreshed.
	res, err := BulkRefresh(context.Background(), gw, BulkRefreshOptions{
		FreeOnly:   true,
		CategoryID: 39,
		MinAge:     24 * time.Hour,
		Now:        func() time.Time { return now },
	})
	if err != nil {
		t.Fatalf("BulkRefresh execute: %v", err)
	}
	if res.Succeeded != 2 || res.Skipped != 1 || res.Failed != 0 {
		t.Fatalf("unexpected execute summary: %+v", res)
	}
	if len(gw.refreshedIDs) != 2 || gw.refreshedIDs[0] != 20 || gw.refreshedIDs[1] != 30 {
		t.Fatalf("expected refreshed IDs [20, 30], got %v", gw.refreshedIDs)
	}
}

func TestBulkRefreshStopsOnQuotaError(t *testing.T) {
	now := time.Date(2026, 11, 21, 12, 0, 0, 0, time.UTC)
	gw := newMockBulkGateway()
	gw.refreshLimits = domain.RefreshLimits{FreeLimit: 5, FreeCount: 0}
	gw.myListings[domain.ListingStateActive] = []domain.Ad{
		{ID: 1, Title: "A", Date: now.Add(-72 * time.Hour).Unix()},
		{ID: 2, Title: "B", Date: now.Add(-48 * time.Hour).Unix()},
		{ID: 3, Title: "C", Date: now.Add(-24 * time.Hour).Unix()},
	}
	gw.failRefreshIDs[2] = &port.APIError{Status: 402, Message: "insufficient credits"}

	res, err := BulkRefresh(context.Background(), gw, BulkRefreshOptions{
		FreeOnly: true,
		Now:      func() time.Time { return now },
	})
	if err != nil {
		t.Fatalf("BulkRefresh: %v", err)
	}
	if res.Succeeded != 1 || res.Failed != 1 || res.Skipped != 1 {
		t.Fatalf("expected 1 ok, 1 failed, 1 skipped, got %+v", res)
	}
	if len(gw.refreshedIDs) != 1 || gw.refreshedIDs[0] != 1 {
		t.Fatalf("expected only listing 1 refreshed, got %v", gw.refreshedIDs)
	}
}

func TestBulkLifecyclePartialFailure(t *testing.T) {
	gw := newMockBulkGateway()
	gw.failHideIDs[202] = &port.APIError{Status: 422, Err: port.ErrValidation, Message: "listing already hidden"}

	res, err := BulkLifecycle(context.Background(), gw, BulkLifecycleOptions{
		Action:     "hide",
		ListingIDs: []int{101, 202, 303},
	})
	if err != nil {
		t.Fatalf("BulkLifecycle: %v", err)
	}
	if res.Total != 3 || res.Succeeded != 2 || res.Failed != 1 || res.Skipped != 0 {
		t.Fatalf("expected total=3 succeeded=2 failed=1, got %+v", res)
	}
	if len(gw.hiddenIDs) != 2 || gw.hiddenIDs[0] != 101 || gw.hiddenIDs[1] != 303 {
		t.Fatalf("expected hidden [101, 303], got %v", gw.hiddenIDs)
	}
}

func TestBulkDiscountPercentRoundingAndValidation(t *testing.T) {
	gw := newMockBulkGateway()
	gw.listings[1] = domain.ListingDetail{ID: 1, Title: "Phone", Price: 199.99}
	gw.listings[2] = domain.ListingDetail{ID: 2, Title: "No Price", Price: 0}
	gw.listings[3] = domain.ListingDetail{ID: 3, Title: "Laptop", Price: 1000.0}

	pct := 10.0
	res, err := BulkDiscount(context.Background(), gw, BulkDiscountOptions{
		ListingIDs: []int{1, 2, 3},
		Percent:    &pct,
		Days:       7,
	})
	if err != nil {
		t.Fatalf("BulkDiscount: %v", err)
	}
	if res.Succeeded != 2 || res.Failed != 1 {
		t.Fatalf("expected 2 succeeded and 1 failed, got %+v", res)
	}
	if got := gw.discounts[1].Price; got != 179.99 {
		t.Fatalf("expected rounded discount price 179.99, got %.2f", got)
	}
	if got := gw.discounts[3].Price; got != 900.0 {
		t.Fatalf("expected discount price 900.00, got %.2f", got)
	}

	// Invalid fixed price <= 0 rejected upfront.
	zero := 0.0
	if _, err := BulkDiscount(context.Background(), gw, BulkDiscountOptions{
		ListingIDs: []int{1},
		FixedPrice: &zero,
		Days:       7,
	}); err == nil {
		t.Fatalf("expected error for fixed price <= 0")
	}
}

func TestBulkUpdateDraftGuard(t *testing.T) {
	gw := newMockBulkGateway()
	gw.listings[10] = domain.ListingDetail{ID: 10, Title: "Draft Ad", Price: 500, Status: "draft"}
	gw.listings[20] = domain.ListingDetail{ID: 20, Title: "Active Ad", Price: 800, Status: "active"}

	p1, p2 := 450.0, 750.0
	rows := []BulkUpdateRow{
		{ListingID: 10, Input: domain.ListingWriteInput{Price: &p1}},
		{ListingID: 20, Input: domain.ListingWriteInput{Price: &p2}},
	}

	// Without --allow-publish: draft fails, active succeeds.
	res, err := BulkUpdate(context.Background(), gw, BulkUpdateOptions{
		Rows:         rows,
		AllowPublish: false,
	})
	if err != nil {
		t.Fatalf("BulkUpdate: %v", err)
	}
	if res.Failed != 1 || res.Succeeded != 1 {
		t.Fatalf("expected 1 failed (draft guard) and 1 succeeded, got %+v", res)
	}
	if _, updatedDraft := gw.updates[10]; updatedDraft {
		t.Fatalf("draft listing 10 should not have been updated without AllowPublish")
	}

	// With --allow-publish: both succeed.
	res2, err := BulkUpdate(context.Background(), gw, BulkUpdateOptions{
		Rows:         rows,
		AllowPublish: true,
	})
	if err != nil {
		t.Fatalf("BulkUpdate allow-publish: %v", err)
	}
	if res2.Succeeded != 2 || res2.Failed != 0 {
		t.Fatalf("expected 2 succeeded with AllowPublish, got %+v", res2)
	}
}

func TestSyncCatalogDiffAmbiguousSKUAndDryRun(t *testing.T) {
	gw := newMockBulkGateway()
	gw.myListings[domain.ListingStateActive] = []domain.Ad{
		{ID: 101, Title: "Same Item"},
		{ID: 102, Title: "Changed Item"},
		{ID: 103, Title: "Dup A"},
		{ID: 104, Title: "Dup B"},
	}
	gw.myListings[domain.ListingStateInactive] = []domain.Ad{
		{ID: 105, Title: "Draft Item"},
	}
	gw.listings[101] = domain.ListingDetail{ID: 101, Title: "Same Item", Price: 100, Quantity: 5, SkuNumber: "SKU-SAME", Status: "active"}
	gw.listings[102] = domain.ListingDetail{ID: 102, Title: "Changed Item", Price: 200, Quantity: 2, SkuNumber: "SKU-UPD", Status: "active"}
	gw.listings[103] = domain.ListingDetail{ID: 103, Title: "Dup A", Price: 50, SkuNumber: "SKU-DUP", Status: "active"}
	gw.listings[104] = domain.ListingDetail{ID: 104, Title: "Dup B", Price: 60, SkuNumber: "sku-dup", Status: "active"}
	gw.listings[105] = domain.ListingDetail{ID: 105, Title: "Draft Item", Price: 300, SkuNumber: "SKU-DRAFT", Status: "draft"}

	catID := 39
	pSame, qSame := 100.0, 5
	pUpd, qUpd := 180.0, 4
	pNew, qNew := 499.0, 1
	pDup := 55.0
	pDraft := 280.0

	rows := []CatalogRow{
		{SKU: "sku-same", Title: "Same Item", Price: &pSame, Quantity: &qSame},
		{SKU: "SKU-UPD", Title: "Changed Item", Price: &pUpd, Quantity: &qUpd},
		{SKU: "SKU-NEW", Title: "Brand New Item", CategoryID: &catID, Price: &pNew, Quantity: &qNew, Images: []string{"img1.jpg"}},
		{SKU: "SKU-DUP", Title: "Dup Item", Price: &pDup},
		{SKU: "SKU-DRAFT", Title: "Draft Item", Price: &pDraft},
	}

	// Dry-run: zero write calls.
	dry, err := SyncCatalog(context.Background(), gw, SyncCatalogOptions{
		Rows:    rows,
		Publish: true,
		DryRun:  true,
	})
	if err != nil {
		t.Fatalf("SyncCatalog dry-run: %v", err)
	}
	if len(gw.created) != 0 || len(gw.updates) != 0 || len(gw.publishedIDs) != 0 {
		t.Fatalf("dry-run must perform zero write calls")
	}
	if dry.Total != 5 || dry.Skipped != 1 || dry.Failed != 1 || dry.Succeeded != 3 {
		t.Fatalf("unexpected dry-run counts: %+v", dry)
	}
	if dry.Items[0].Action != "skip" || dry.Items[1].Action != "update" || dry.Items[2].Action != "create" {
		t.Fatalf("unexpected actions: %+v", dry.Items)
	}
	if dry.Items[3].Status != "failed" || !strings.Contains(dry.Items[3].Error, "ambiguous SKU") {
		t.Fatalf("expected ambiguous SKU failure on item 3, got %+v", dry.Items[3])
	}
	if dry.Items[4].Warning == "" {
		t.Fatalf("expected DRAFT warning on item 4, got %+v", dry.Items[4])
	}

	// Execute without --allow-publish (and without --publish): draft update blocked, create stays draft, active updates, dup fails.
	execRes, err := SyncCatalog(context.Background(), gw, SyncCatalogOptions{
		Rows:         rows,
		Publish:      false,
		AllowPublish: false,
	})
	if err != nil {
		t.Fatalf("SyncCatalog execute: %v", err)
	}
	if execRes.Succeeded != 2 || execRes.Skipped != 1 || execRes.Failed != 2 {
		t.Fatalf("expected 2 succeeded (1 update, 1 create), 1 skipped, 2 failed (dup + draft), got %+v", execRes)
	}
	if len(gw.created) != 1 || gw.created[0].SkuNumber != "SKU-NEW" {
		t.Fatalf("expected SKU-NEW created, got %+v", gw.created)
	}
	if len(gw.uploaded[1000]) != 1 {
		t.Fatalf("expected 1 image uploaded to created listing 1000, got %+v", gw.uploaded)
	}
	if len(gw.publishedIDs) != 0 {
		t.Fatalf("expected 0 published when Publish=false, got %v", gw.publishedIDs)
	}
	if u, ok := gw.updates[102]; !ok || u.Price == nil || *u.Price != 180 || u.Quantity == nil || *u.Quantity != 4 {
		t.Fatalf("expected listing 102 updated with price=180 qty=4, got %+v", gw.updates[102])
	}
	if _, ok := gw.updates[103]; ok {
		t.Fatalf("ambiguous listing 103 must never be updated")
	}
	if _, ok := gw.updates[104]; ok {
		t.Fatalf("ambiguous listing 104 must never be updated")
	}
}

func TestSyncCatalogFinishMissingAndProgress(t *testing.T) {
	gw := newMockBulkGateway()
	gw.myListings[domain.ListingStateActive] = []domain.Ad{
		{ID: 201, Title: "Keep Same"},
		{ID: 202, Title: "Missing Active"},
		{ID: 203, Title: "No SKU Active"},
	}
	gw.myListings[domain.ListingStateInactive] = []domain.Ad{
		{ID: 204, Title: "Missing Draft"},
	}
	gw.listings[201] = domain.ListingDetail{ID: 201, Title: "Keep Same", Price: 100, SkuNumber: "SKU-KEEP", Status: "active"}
	gw.listings[202] = domain.ListingDetail{ID: 202, Title: "Missing Active", Price: 150, SkuNumber: "SKU-GONE", Status: "active"}
	gw.listings[203] = domain.ListingDetail{ID: 203, Title: "No SKU Active", Price: 80, SkuNumber: "", Status: "active"}
	gw.listings[204] = domain.ListingDetail{ID: 204, Title: "Missing Draft", Price: 90, SkuNumber: "SKU-DRAFT-GONE", Status: "draft"}

	pKeep := 100.0
	rows := []CatalogRow{
		{SKU: "SKU-KEEP", Title: "Keep Same", Price: &pKeep},
	}

	var progressCalls int
	dry, err := SyncCatalog(context.Background(), gw, SyncCatalogOptions{
		Rows:          rows,
		FinishMissing: true,
		DryRun:        true,
		OnProgress: func(done, total int, _ BulkItemResult) {
			progressCalls++
			if total != 2 {
				t.Errorf("expected progress total=2, got %d (done=%d)", total, done)
			}
		},
	})
	if err != nil {
		t.Fatalf("SyncCatalog dry-run: %v", err)
	}
	if len(gw.finishedIDs) != 0 {
		t.Fatalf("dry-run must not finish listings, got %v", gw.finishedIDs)
	}
	if progressCalls != 2 {
		t.Fatalf("expected 2 progress callbacks, got %d", progressCalls)
	}
	if dry.Total != 2 || dry.Skipped != 1 || dry.Succeeded != 1 || dry.Failed != 0 {
		t.Fatalf("unexpected dry-run summary: %+v", dry)
	}
	if dry.Items[1].Action != "finish" || dry.Items[1].Status != "dry_run" || dry.Items[1].ListingID != 202 || dry.Items[1].SKU != "SKU-GONE" {
		t.Fatalf("expected dry-run finish for listing 202 (SKU-GONE), got %+v", dry.Items[1])
	}

	execRes, err := SyncCatalog(context.Background(), gw, SyncCatalogOptions{
		Rows:          rows,
		FinishMissing: true,
		DryRun:        false,
	})
	if err != nil {
		t.Fatalf("SyncCatalog execute: %v", err)
	}
	if execRes.Total != 2 || execRes.Skipped != 1 || execRes.Succeeded != 1 || execRes.Failed != 0 {
		t.Fatalf("unexpected exec summary: %+v", execRes)
	}
	if len(gw.finishedIDs) != 1 || gw.finishedIDs[0] != 202 {
		t.Fatalf("expected only active missing SKU listing 202 to be finished, got %v", gw.finishedIDs)
	}
}

func TestParsersCSVJSONAndIDs(t *testing.T) {
	ids, err := ParseListingIDsReader(strings.NewReader(`
# comment line
12345
https://olx.ba/artikal/67890 # inline comment
12345
`))
	if err != nil {
		t.Fatalf("ParseListingIDsReader: %v", err)
	}
	if len(ids) != 2 || ids[0] != 12345 || ids[1] != 67890 {
		t.Fatalf("unexpected IDs: %v", ids)
	}

	csvCatalog := "sku,title,category_id,price,quantity,state,images\nSKU-1,Laptop,39,1200.50,3,new,a.jpg;b.jpg\n"
	catRows, err := ParseCatalogReader(strings.NewReader(csvCatalog), "csv")
	if err != nil {
		t.Fatalf("ParseCatalogReader csv: %v", err)
	}
	if len(catRows) != 1 || catRows[0].SKU != "SKU-1" || *catRows[0].Price != 1200.50 || len(catRows[0].Images) != 2 {
		t.Fatalf("unexpected catalog rows: %+v", catRows)
	}

	jsonlBatch := "{\"id\": 101, \"price\": 99.5}\n{\"listing_id\": \"https://olx.ba/artikal/202\", \"title\": \"New Title\"}\n"
	updRows, err := ParseBulkUpdateReader(strings.NewReader(jsonlBatch), "jsonl")
	if err != nil {
		t.Fatalf("ParseBulkUpdateReader jsonl: %v", err)
	}
	if len(updRows) != 2 || updRows[0].ListingID != 101 || *updRows[0].Input.Price != 99.5 || updRows[1].ListingID != 202 || updRows[1].Input.Title != "New Title" {
		t.Fatalf("unexpected update rows: %+v", updRows)
	}

	// Ensure context cancellation is honored cleanly.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	gw := newMockBulkGateway()
	sum, err := BulkLifecycle(ctx, gw, BulkLifecycleOptions{Action: "hide", ListingIDs: []int{1, 2, 3}})
	if err != nil && !errors.Is(err, context.Canceled) {
		t.Fatalf("unexpected err: %v", err)
	}
	if !sum.Cancelled || len(gw.hiddenIDs) != 0 {
		t.Fatalf("expected cancelled summary with 0 writes, got %+v", sum)
	}
}
