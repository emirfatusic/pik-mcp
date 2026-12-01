package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/mustafaGlobal/pik-mcp/internal/core/domain"
	"github.com/mustafaGlobal/pik-mcp/internal/core/port"
	"github.com/mustafaGlobal/pik-mcp/internal/core/service"
)

type resourceStubGateway struct {
	stubGateway

	mu           sync.Mutex
	categories   []domain.Category
	locations    []domain.Country
	listings     map[int]domain.ListingDetail
	meProfile    domain.UserProfile
	meErr        error
	lastReqAuth  port.RequestAuth
	hasReqAuth   bool
	lastNoCache  bool
	refreshLimit domain.RefreshLimits
	listingLimit domain.ListingLimits
}

func (g *resourceStubGateway) Categories(ctx context.Context) ([]domain.Category, error) {
	g.mu.Lock()
	g.lastNoCache = port.NoCacheFromContext(ctx)
	cats := g.categories
	g.mu.Unlock()
	return cats, nil
}

func (g *resourceStubGateway) Locations(ctx context.Context) ([]domain.Country, error) {
	g.mu.Lock()
	g.lastNoCache = port.NoCacheFromContext(ctx)
	locs := g.locations
	g.mu.Unlock()
	return locs, nil
}

func (g *resourceStubGateway) Listing(ctx context.Context, id int) (domain.ListingDetail, error) {
	g.mu.Lock()
	g.lastNoCache = port.NoCacheFromContext(ctx)
	d, ok := g.listings[id]
	g.mu.Unlock()
	if !ok {
		return domain.ListingDetail{}, fmt.Errorf("%w: listing %d", port.ErrNotFound, id)
	}
	return d, nil
}

func (g *resourceStubGateway) Login(_ context.Context, _, _, _ string) (domain.AuthStatus, error) {
	return domain.AuthStatus{}, nil
}

func (g *resourceStubGateway) Logout(_ context.Context) error { return nil }

func (g *resourceStubGateway) AuthStatus(_ context.Context, _ bool) (domain.AuthStatus, error) {
	return domain.AuthStatus{}, nil
}

func (g *resourceStubGateway) Me(ctx context.Context) (domain.UserProfile, error) {
	g.mu.Lock()
	g.lastReqAuth, g.hasReqAuth = port.RequestAuthFromContext(ctx)
	err := g.meErr
	prof := g.meProfile
	g.mu.Unlock()
	if err != nil {
		return domain.UserProfile{}, err
	}
	return prof, nil
}

func (g *resourceStubGateway) MyListings(_ context.Context, state domain.ListingState, _ int) (domain.SearchResult, error) {
	if state == domain.ListingStateActive {
		return domain.SearchResult{
			Ads:  []domain.Ad{{ID: 101, Title: "Active Ad", Price: 1200, Status: "active", Available: true}},
			Meta: domain.SearchMeta{Total: 1, LastPage: 1, CurrentPage: 1, PerPage: 20},
		}, nil
	}
	return domain.SearchResult{Meta: domain.SearchMeta{Total: 0, LastPage: 1, CurrentPage: 1, PerPage: 20}}, nil
}

func (g *resourceStubGateway) ListingLimits(_ context.Context) (domain.ListingLimits, error) {
	return g.listingLimit, nil
}

func (g *resourceStubGateway) RefreshLimits(_ context.Context) (domain.RefreshLimits, error) {
	return g.refreshLimit, nil
}

func (g *resourceStubGateway) SponsorPrice(_ context.Context, _ int, _ domain.SponsorPriceRequest) (domain.SponsorPriceBreakdown, error) {
	return domain.SponsorPriceBreakdown{}, nil
}

func connectResourceClient(t *testing.T, server *mcpsdk.Server) (*mcpsdk.ClientSession, func()) {
	t.Helper()
	ctx := context.Background()
	t1, t2 := mcpsdk.NewInMemoryTransports()
	ss, err := server.Connect(ctx, t1, nil)
	if err != nil {
		t.Fatalf("server connect: %v", err)
	}
	client := mcpsdk.NewClient(&mcpsdk.Implementation{Name: "resources-test", Version: "1.0.0"}, nil)
	cs, err := client.Connect(ctx, t2, nil)
	if err != nil {
		_ = ss.Close()
		t.Fatalf("client connect: %v", err)
	}
	return cs, func() {
		_ = cs.Close()
		_ = ss.Close()
	}
}

func TestDataResourcesListAndTemplates(t *testing.T) {
	gw := &resourceStubGateway{}
	s := NewServer(gw)
	cs, cleanup := connectResourceClient(t, s)
	defer cleanup()

	ctx := context.Background()

	resList, err := cs.ListResources(ctx, nil)
	if err != nil {
		t.Fatalf("ListResources: %v", err)
	}
	byURI := make(map[string]*mcpsdk.Resource, len(resList.Resources))
	for _, r := range resList.Resources {
		byURI[r.URI] = r
	}

	wantResources := map[string]string{
		categoriesResourceURI: jsonResourceMIMEType,
		locationsResourceURI:  jsonResourceMIMEType,
		watchesResourceURI:    jsonResourceMIMEType,
		meOverviewResourceURI: jsonResourceMIMEType,
		listingGalleryUIURI:   mcpAppMIMEType,
		searchGalleryUIURI:    mcpAppMIMEType,
	}
	for uri, wantMIME := range wantResources {
		r, ok := byURI[uri]
		if !ok {
			t.Errorf("ListResources missing %s", uri)
			continue
		}
		if r.MIMEType != wantMIME {
			t.Errorf("resource %s mimeType = %q, want %q", uri, r.MIMEType, wantMIME)
		}
	}

	tmplList, err := cs.ListResourceTemplates(ctx, nil)
	if err != nil {
		t.Fatalf("ListResourceTemplates: %v", err)
	}
	foundListing := false
	for _, tmpl := range tmplList.ResourceTemplates {
		if tmpl.URITemplate == listingResourceTemplate {
			foundListing = true
			if tmpl.MIMEType != jsonResourceMIMEType {
				t.Errorf("template %s mimeType = %q, want %q", tmpl.URITemplate, tmpl.MIMEType, jsonResourceMIMEType)
			}
		}
	}
	if !foundListing {
		t.Fatalf("ListResourceTemplates missing %s", listingResourceTemplate)
	}
}

func TestStaticDataResourcesCategoriesAndLocations(t *testing.T) {
	gw := &resourceStubGateway{
		categories: []domain.Category{
			{
				ID:   18,
				Name: "Automobili",
				SubCategories: []domain.Category{
					{ID: 1801, Name: "Putnicki"},
				},
			},
		},
		locations: []domain.Country{
			{
				ID:   1,
				Name: "Federacija BiH",
				Cantons: []domain.Canton{
					{ID: 3, Name: "Tuzlanski kanton"},
					{ID: 9, Name: "Kanton Sarajevo"},
				},
			},
		},
	}

	s := NewServer(gw)
	cs, cleanup := connectResourceClient(t, s)
	defer cleanup()
	ctx := context.Background()

	// 1. pik://categories
	catRes, err := cs.ReadResource(ctx, &mcpsdk.ReadResourceParams{URI: categoriesResourceURI})
	if err != nil {
		t.Fatalf("ReadResource(%s): %v", categoriesResourceURI, err)
	}
	if len(catRes.Contents) != 1 {
		t.Fatalf("expected 1 content, got %d", len(catRes.Contents))
	}
	if catRes.Contents[0].MIMEType != jsonResourceMIMEType {
		t.Errorf("mimeType = %q, want %q", catRes.Contents[0].MIMEType, jsonResourceMIMEType)
	}
	if gw.lastNoCache {
		t.Errorf("pik://categories should use cached gateway call, not NoCache")
	}
	var catDoc struct {
		Categories []domain.Category `json:"categories"`
		Count      int               `json:"count"`
	}
	if err := json.Unmarshal([]byte(catRes.Contents[0].Text), &catDoc); err != nil {
		t.Fatalf("unmarshal categories: %v", err)
	}
	if catDoc.Count != 1 || len(catDoc.Categories) != 1 || catDoc.Categories[0].ID != 18 || len(catDoc.Categories[0].SubCategories) != 1 {
		t.Fatalf("unexpected categories payload: %+v", catDoc)
	}

	// 2. pik://locations
	locRes, err := cs.ReadResource(ctx, &mcpsdk.ReadResourceParams{URI: locationsResourceURI})
	if err != nil {
		t.Fatalf("ReadResource(%s): %v", locationsResourceURI, err)
	}
	if len(locRes.Contents) != 1 {
		t.Fatalf("expected 1 content, got %d", len(locRes.Contents))
	}
	if locRes.Contents[0].MIMEType != jsonResourceMIMEType {
		t.Errorf("mimeType = %q, want %q", locRes.Contents[0].MIMEType, jsonResourceMIMEType)
	}
	if gw.lastNoCache {
		t.Errorf("pik://locations should use cached gateway call, not NoCache")
	}
	var locDoc locationsResourceOutput
	if err := json.Unmarshal([]byte(locRes.Contents[0].Text), &locDoc); err != nil {
		t.Fatalf("unmarshal locations: %v", err)
	}
	if locDoc.Count != 1 || len(locDoc.Countries) != 1 || len(locDoc.Countries[0].Cantons) != 2 {
		t.Fatalf("unexpected locations payload: %+v", locDoc)
	}
}

func TestWatchesResourcePerUserOAuthIsolation(t *testing.T) {
	t.Setenv("PIK_CONFIG_DIR", t.TempDir())

	// Seed watches for Alice (with unseen events) and Bob (empty) and default owner.
	alicePath, err := userWatchPath("pik-101")
	if err != nil {
		t.Fatalf("userWatchPath alice: %v", err)
	}
	aliceStore := service.NewWatchStore(alicePath)
	if _, err := aliceStore.Add(service.WatchAddOptions{
		Name:  "alice-golf",
		Query: &domain.WatchQuery{Keyword: "golf"},
	}); err != nil {
		t.Fatalf("alice add watch: %v", err)
	}
	// Run watch once to populate snapshot & unseen events? Or run twice with new listing.
	aliceGW := &stubGateway{
		result: domain.SearchResult{
			Ads:  []domain.Ad{{ID: 1001, Title: "Golf 7", Price: 18000, Available: true, Status: "active"}},
			Meta: domain.SearchMeta{Total: 1, LastPage: 1, CurrentPage: 1, PerPage: 20},
		},
	}
	if _, err := service.RunWatch(context.Background(), aliceGW, aliceStore, "alice-golf", service.WatchRunOptions{}); err != nil {
		t.Fatalf("alice baseline run: %v", err)
	}
	aliceGW.result.Ads = append(aliceGW.result.Ads, domain.Ad{ID: 1002, Title: "Golf 7 R", Price: 24000, Available: true, Status: "active"})
	if _, err := service.RunWatch(context.Background(), aliceGW, aliceStore, "alice-golf", service.WatchRunOptions{}); err != nil {
		t.Fatalf("alice second run: %v", err)
	}

	bobPath, err := userWatchPath("pik-202")
	if err != nil {
		t.Fatalf("userWatchPath bob: %v", err)
	}
	bobStore := service.NewWatchStore(bobPath)
	if _, err := bobStore.Add(service.WatchAddOptions{
		Name:  "bob-laptop",
		Query: &domain.WatchQuery{Keyword: "thinkpad"},
	}); err != nil {
		t.Fatalf("bob add watch: %v", err)
	}

	readForUser := func(reqAuth port.RequestAuth) watchesResourceOutput {
		t.Helper()
		s := NewServer(&resourceStubGateway{})
		s.AddReceivingMiddleware(func(next mcpsdk.MethodHandler) mcpsdk.MethodHandler {
			return func(ctx context.Context, method string, req mcpsdk.Request) (mcpsdk.Result, error) {
				return next(port.WithRequestAuth(ctx, reqAuth), method, req)
			}
		})
		cs, cleanup := connectResourceClient(t, s)
		defer cleanup()

		res, err := cs.ReadResource(context.Background(), &mcpsdk.ReadResourceParams{URI: watchesResourceURI})
		if err != nil {
			t.Fatalf("ReadResource(%s) for %s: %v", watchesResourceURI, reqAuth.UserID, err)
		}
		if len(res.Contents) != 1 || res.Contents[0].MIMEType != jsonResourceMIMEType {
			t.Fatalf("unexpected resource contents: %+v", res.Contents)
		}
		var out watchesResourceOutput
		if err := json.Unmarshal([]byte(res.Contents[0].Text), &out); err != nil {
			t.Fatalf("unmarshal watches: %v", err)
		}
		return out
	}

	aliceOut := readForUser(port.RequestAuth{UserID: "pik-101", Strict: true})
	if aliceOut.Count != 1 || len(aliceOut.Watches) != 1 || aliceOut.Watches[0].Name != "alice-golf" {
		t.Fatalf("alice watches = %+v, want only alice-golf", aliceOut)
	}
	if aliceOut.Watches[0].UnseenCount != 2 || aliceOut.TotalUnseen != 2 {
		t.Fatalf("alice unseen counts = watch:%d total:%d, want 2", aliceOut.Watches[0].UnseenCount, aliceOut.TotalUnseen)
	}

	bobOut := readForUser(port.RequestAuth{UserID: "pik-202", Strict: true})
	if bobOut.Count != 1 || len(bobOut.Watches) != 1 || bobOut.Watches[0].Name != "bob-laptop" {
		t.Fatalf("bob watches = %+v, want only bob-laptop", bobOut)
	}
	if bobOut.TotalUnseen != 0 {
		t.Fatalf("bob total_unseen = %d, want 0", bobOut.TotalUnseen)
	}
}

func TestMeOverviewResourceAuthAndUnauthenticated(t *testing.T) {
	t.Run("authenticated with RequestAuth", func(t *testing.T) {
		credit := 19.5
		gw := &resourceStubGateway{
			meProfile: domain.UserProfile{
				ID:       42,
				Username: "alice_seller",
				Credit:   &credit,
			},
		}
		s := NewServer(gw)
		s.AddReceivingMiddleware(func(next mcpsdk.MethodHandler) mcpsdk.MethodHandler {
			return func(ctx context.Context, method string, req mcpsdk.Request) (mcpsdk.Result, error) {
				ctx = port.WithRequestAuth(ctx, port.RequestAuth{
					UserID:      "pik-42",
					BearerToken: "tok-alice",
					Strict:      true,
				})
				return next(ctx, method, req)
			}
		})
		cs, cleanup := connectResourceClient(t, s)
		defer cleanup()

		res, err := cs.ReadResource(context.Background(), &mcpsdk.ReadResourceParams{URI: meOverviewResourceURI})
		if err != nil {
			t.Fatalf("ReadResource(%s): %v", meOverviewResourceURI, err)
		}
		if len(res.Contents) != 1 || res.Contents[0].MIMEType != jsonResourceMIMEType {
			t.Fatalf("unexpected contents: %+v", res.Contents)
		}
		var ov domain.AccountOverview
		if err := json.Unmarshal([]byte(res.Contents[0].Text), &ov); err != nil {
			t.Fatalf("unmarshal overview: %v", err)
		}
		if ov.Account.Username != "alice_seller" || ov.Account.Credit == nil || *ov.Account.Credit != 19.5 {
			t.Fatalf("unexpected overview account: %+v", ov.Account)
		}
		if !gw.hasReqAuth || gw.lastReqAuth.UserID != "pik-42" || gw.lastReqAuth.BearerToken != "tok-alice" {
			t.Fatalf("expected RequestAuth to propagate to gateway, got has=%v auth=%+v", gw.hasReqAuth, gw.lastReqAuth)
		}
	})

	t.Run("unauthenticated returns clean auth error", func(t *testing.T) {
		gw := &resourceStubGateway{
			meErr: fmt.Errorf("%w: missing token", port.ErrUnauthorized),
		}
		s := NewServer(gw)
		cs, cleanup := connectResourceClient(t, s)
		defer cleanup()

		_, err := cs.ReadResource(context.Background(), &mcpsdk.ReadResourceParams{URI: meOverviewResourceURI})
		if err == nil {
			t.Fatalf("expected error for unauthenticated %s, got nil", meOverviewResourceURI)
		}
		if !strings.Contains(err.Error(), "[UNAUTHORIZED]") {
			t.Fatalf("expected [UNAUTHORIZED] error, got: %v", err)
		}
	})

	t.Run("gateway without auth support returns error", func(t *testing.T) {
		s := NewServer(&stubGateway{})
		cs, cleanup := connectResourceClient(t, s)
		defer cleanup()

		_, err := cs.ReadResource(context.Background(), &mcpsdk.ReadResourceParams{URI: meOverviewResourceURI})
		if err == nil {
			t.Fatalf("expected error when gateway does not support auth, got nil")
		}
		if !strings.Contains(err.Error(), "authentication") {
			t.Fatalf("unexpected error: %v", err)
		}
	})
}

func TestListingResourceTemplate(t *testing.T) {
	gw := &resourceStubGateway{
		listings: map[int]domain.ListingDetail{
			79571154: {
				ID:        79571154,
				Title:     "ThinkPad X1 Carbon Gen 11",
				Price:     2150,
				Available: true,
				Status:    "active",
				Images:    []string{"https://cdn.olx.ba/x1.jpg"},
			},
		},
	}

	s := NewServer(gw)
	cs, cleanup := connectResourceClient(t, s)
	defer cleanup()
	ctx := context.Background()

	// 1. Valid listing ID
	res, err := cs.ReadResource(ctx, &mcpsdk.ReadResourceParams{URI: "pik://listing/79571154"})
	if err != nil {
		t.Fatalf("ReadResource(pik://listing/79571154): %v", err)
	}
	if len(res.Contents) != 1 || res.Contents[0].MIMEType != jsonResourceMIMEType {
		t.Fatalf("unexpected contents: %+v", res.Contents)
	}
	var doc domain.DetailDoc
	if err := json.Unmarshal([]byte(res.Contents[0].Text), &doc); err != nil {
		t.Fatalf("unmarshal listing detail: %v", err)
	}
	if doc.ID != 79571154 || doc.Title != "ThinkPad X1 Carbon Gen 11" || !doc.VerifiedActive {
		t.Fatalf("unexpected detail doc: %+v", doc)
	}
	if doc.Price.Amount != 2150 {
		t.Fatalf("unexpected price: %+v", doc.Price)
	}

	// 2. Invalid IDs
	for _, badURI := range []string{
		"pik://listing/abc",
		"pik://listing/0",
		"pik://listing/-15",
		"pik://listing/123abc",
	} {
		_, err := cs.ReadResource(ctx, &mcpsdk.ReadResourceParams{URI: badURI})
		if err == nil {
			t.Errorf("ReadResource(%s) expected error, got nil", badURI)
			continue
		}
		if !strings.Contains(err.Error(), "[INVALID_LISTING_ID]") {
			t.Errorf("ReadResource(%s) error = %v, want [INVALID_LISTING_ID]", badURI, err)
		}
	}

	// 3. Non-existent numeric ID
	_, err = cs.ReadResource(ctx, &mcpsdk.ReadResourceParams{URI: "pik://listing/99999999"})
	if err == nil {
		t.Fatalf("expected error for missing listing ID, got nil")
	}
	if !strings.Contains(err.Error(), "[LISTING_NOT_FOUND]") {
		t.Fatalf("expected [LISTING_NOT_FOUND] error, got: %v", err)
	}
}

func TestParseListingResourceURI(t *testing.T) {
	id, err := parseListingResourceURI("pik://listing/42")
	if err != nil || id != 42 {
		t.Fatalf("parseListingResourceURI(valid) = (%d, %v), want (42, nil)", id, err)
	}

	for _, bad := range []string{
		"",
		"pik://listings/42",
		"pik://listing/",
		"pik://listing/0",
		"pik://listing/-1",
		"pik://listing/notanumber",
		"pik://listing/42/extra",
		"pik://listing/42?fresh=1",
		"pik://listing/ 42 ",
	} {
		if got, err := parseListingResourceURI(bad); err == nil {
			t.Errorf("parseListingResourceURI(%q) = %d, expected error", bad, got)
		}
	}
}
