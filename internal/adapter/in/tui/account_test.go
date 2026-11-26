package tui

import (
	"context"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/mustafaGlobal/pik-mcp/internal/core/domain"
)

type authStubGateway struct {
	stubGateway
	status      domain.AuthStatus
	profile     domain.UserProfile
	loginCalls  int
	logoutCalls int
	lastUser    string
	lastPass    string
}

func (g *authStubGateway) Login(_ context.Context, username, password, _ string) (domain.AuthStatus, error) {
	g.loginCalls++
	g.lastUser = username
	g.lastPass = password
	g.status = domain.AuthStatus{
		Authenticated: true,
		Source:        domain.AuthSourceMemory,
		Username:      username,
		Profile:       &g.profile,
	}
	return g.status, nil
}

func (g *authStubGateway) Logout(context.Context) error {
	g.logoutCalls++
	g.status = domain.AuthStatus{Authenticated: false, Source: domain.AuthSourceNone}
	return nil
}

func (g *authStubGateway) AuthStatus(_ context.Context, _ bool) (domain.AuthStatus, error) {
	return g.status, nil
}

func (g *authStubGateway) Me(context.Context) (domain.UserProfile, error) {
	return g.profile, nil
}

func typeRunes(m Model, s string) Model {
	for _, r := range s {
		next, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
		m = next.(Model)
	}
	return m
}

func runNonTickCmds(m Model, cmd tea.Cmd) Model {
	if cmd == nil {
		return m
	}
	msg := cmd()
	switch v := msg.(type) {
	case tea.BatchMsg:
		for _, sub := range v {
			m = runNonTickCmds(m, sub)
		}
		return m
	case accountStatusMsg, accountLoginMsg, accountLogoutMsg,
		accountInventoryMsg, accountQuotasMsg, accountDetailMsg, accountPriceHintMsg, accountMutationMsg,
		editorDetailLoadedMsg, editorCategoryDetailMsg, editorCategorySearchMsg,
		editorCreateOrUpdateMsg, editorImageUploadedMsg, editorPublishedMsg,
		pickerFetchedMsg, attributesFetchedMsg, switchTabMsg:
		next, nextCmd := m.Update(v)
		return runNonTickCmds(next.(Model), nextCmd)
	default:
		return m
	}
}

func TestTUIAccountTabLoginAndLogout(t *testing.T) {
	credit := 22.5
	gw := &authStubGateway{
		status: domain.AuthStatus{Authenticated: false, Source: domain.AuthSourceNone},
		profile: domain.UserProfile{
			ID:       9,
			Username: "qazjk",
			Type:     "private",
			Email:    "qaz@example.ba",
			Credit:   &credit,
		},
	}

	m := newModel(context.Background(), gw)
	updated, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	m = updated.(Model)

	// Guest badge in header.
	if v := m.View(); !strings.Contains(v, "guest") || !strings.Contains(v, "Account") {
		t.Fatalf("expected guest badge and Account tab in view:\n%s", v)
	}

	// Switch to Account tab via Tab.
	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyTab})
	m = updated.(Model)
	if m.tab != tabAccount {
		t.Fatalf("expected tabAccount, got %v", m.tab)
	}

	// Typing 'q', 'j', 'k', '?' into username/password must NOT quit or open help.
	m = typeRunes(m, "qazjk")
	if m.helpOpen {
		t.Fatal("typing into username should not open help")
	}
	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter}) // move to password
	m = updated.(Model)
	if gw.loginCalls != 0 || m.account.focus != accFieldPassword {
		t.Fatalf("expected Enter in username to focus password without submitting, calls=%d focus=%v", gw.loginCalls, m.account.focus)
	}

	m = typeRunes(m, "pass?qjk")
	if m.helpOpen {
		t.Fatal("typing '?' in password must not open help")
	}
	if v := m.View(); strings.Contains(v, "pass?qjk") {
		t.Fatalf("raw password must not appear in rendered view:\n%s", v)
	}

	// Submit login.
	updated, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = updated.(Model)
	if cmd == nil {
		t.Fatal("expected login command on Enter in password field")
	}
	m = runNonTickCmds(m, cmd)

	if gw.loginCalls != 1 || gw.lastUser != "qazjk" || gw.lastPass != "pass?qjk" {
		t.Fatalf("unexpected login call: calls=%d user=%q pass=%q", gw.loginCalls, gw.lastUser, gw.lastPass)
	}

	v := m.View()
	for _, want := range []string{"@qazjk", "22.50 KM", "qaz@example.ba", "Logout"} {
		if !strings.Contains(v, want) {
			t.Errorf("authenticated Account view missing %q:\n%s", want, v)
		}
	}

	// Move to Logout button and activate.
	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyRight})
	m = updated.(Model)
	updated, cmd = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = updated.(Model)
	if cmd == nil {
		t.Fatal("expected logout command")
	}
	m = runNonTickCmds(m, cmd)
	if gw.logoutCalls != 1 {
		t.Fatalf("expected 1 logout call, got %d", gw.logoutCalls)
	}
	if v := m.View(); !strings.Contains(v, "guest") || !strings.Contains(v, "Sign In") {
		t.Fatalf("expected guest state and Sign In form after logout:\n%s", v)
	}
}

type accountOnlyStubGateway struct {
	authStubGateway
	listings      map[domain.ListingState][]domain.Ad
	detailByID    map[int]domain.ListingDetail
	listingLimits domain.ListingLimits
	refreshLimits domain.RefreshLimits
	myCalls       []struct {
		state domain.ListingState
		page  int
	}
}

func (g *accountOnlyStubGateway) MyListings(_ context.Context, state domain.ListingState, page int) (domain.SearchResult, error) {
	g.myCalls = append(g.myCalls, struct {
		state domain.ListingState
		page  int
	}{state: state, page: page})
	ads := g.listings[state]
	const perPage = 1
	if len(ads) > 1 {
		total := len(ads)
		start := (page - 1) * perPage
		if start < 0 {
			start = 0
		}
		if start > len(ads) {
			start = len(ads)
		}
		end := min(start+perPage, len(ads))
		return domain.SearchResult{
			Ads: ads[start:end],
			Meta: domain.SearchMeta{
				Total:       total,
				CurrentPage: page,
				LastPage:    total,
				PerPage:     perPage,
			},
		}, nil
	}
	return domain.SearchResult{
		Ads: ads,
		Meta: domain.SearchMeta{
			Total:       len(ads),
			CurrentPage: 1,
			LastPage:    1,
			PerPage:     40,
		},
	}, nil
}

func (g *accountOnlyStubGateway) ListingLimits(context.Context) (domain.ListingLimits, error) {
	return g.listingLimits, nil
}

func (g *accountOnlyStubGateway) RefreshLimits(context.Context) (domain.RefreshLimits, error) {
	return g.refreshLimits, nil
}

func (g *accountOnlyStubGateway) SponsorPrice(context.Context, int, domain.SponsorPriceRequest) (domain.SponsorPriceBreakdown, error) {
	return domain.SponsorPriceBreakdown{}, nil
}

func (g *accountOnlyStubGateway) Listing(_ context.Context, id int) (domain.ListingDetail, error) {
	if d, ok := g.detailByID[id]; ok {
		return d, nil
	}
	return domain.ListingDetail{ID: id, Title: "Detail", Additional: domain.Additional{Description: "Seller test description"}}, nil
}

type sellerWriteStubGateway struct {
	accountOnlyStubGateway
	actions []string
}

func (g *sellerWriteStubGateway) record(action string, id int) domain.ListingMutationResult {
	g.actions = append(g.actions, action)
	return domain.ListingMutationResult{ID: id, Message: action + " ok"}
}

func (g *sellerWriteStubGateway) CreateListing(context.Context, domain.ListingWriteInput) (domain.ListingMutationResult, error) {
	return g.record("create", 0), nil
}
func (g *sellerWriteStubGateway) UpdateListing(_ context.Context, id int, _ domain.ListingWriteInput) (domain.ListingMutationResult, error) {
	return g.record("update", id), nil
}
func (g *sellerWriteStubGateway) PublishListing(_ context.Context, id int) (domain.ListingMutationResult, error) {
	return g.record("publish", id), nil
}
func (g *sellerWriteStubGateway) DeleteListing(_ context.Context, id int) (domain.ListingMutationResult, error) {
	return g.record("delete", id), nil
}
func (g *sellerWriteStubGateway) FinishListing(_ context.Context, id int) (domain.ListingMutationResult, error) {
	return g.record("finish", id), nil
}
func (g *sellerWriteStubGateway) HideListing(_ context.Context, id int) (domain.ListingMutationResult, error) {
	return g.record("hide", id), nil
}
func (g *sellerWriteStubGateway) UnhideListing(_ context.Context, id int) (domain.ListingMutationResult, error) {
	return g.record("unhide", id), nil
}
func (g *sellerWriteStubGateway) RefreshListing(_ context.Context, id int) (domain.ListingMutationResult, error) {
	return g.record("refresh", id), nil
}
func (g *sellerWriteStubGateway) UploadListingImages(context.Context, int, []string) (domain.ImageUploadResult, error) {
	return domain.ImageUploadResult{}, nil
}
func (g *sellerWriteStubGateway) DeleteListingImage(context.Context, int, string) (domain.ListingMutationResult, error) {
	return domain.ListingMutationResult{}, nil
}
func (g *sellerWriteStubGateway) SetMainListingImage(context.Context, int, string) (domain.ListingMutationResult, error) {
	return domain.ListingMutationResult{}, nil
}
func (g *sellerWriteStubGateway) SponsorListing(_ context.Context, id int, _ domain.SponsorPriceRequest) (domain.ListingMutationResult, error) {
	return g.record("sponsor", id), nil
}
func (g *sellerWriteStubGateway) SetDiscount(_ context.Context, id int, _ domain.DiscountRequest) (domain.ListingMutationResult, error) {
	return g.record("discount", id), nil
}
func (g *sellerWriteStubGateway) FinishDiscount(_ context.Context, id int) (domain.ListingMutationResult, error) {
	return g.record("discount_finish", id), nil
}

func newAuthedSellerTestModel(gw *sellerWriteStubGateway) Model {
	m := newModel(context.Background(), gw)
	updated, _ := m.Update(tea.WindowSizeMsg{Width: 110, Height: 34})
	m = updated.(Model)
	m = runNonTickCmds(m, m.Init())
	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyTab})
	return updated.(Model)
}

func TestTUISellerInventoryStatesPaginationAndDetail(t *testing.T) {
	credit := 15.0
	gw := &sellerWriteStubGateway{
		accountOnlyStubGateway: accountOnlyStubGateway{
			authStubGateway: authStubGateway{
				status: domain.AuthStatus{
					Authenticated: true,
					Source:        domain.AuthSourceFile,
					Username:      "seller1",
					Profile:       &domain.UserProfile{ID: 7, Username: "seller1", Credit: &credit},
				},
			},
			listingLimits: domain.ListingLimits{
				Cars: &domain.SegmentLimit{Limit: 3, Used: 1, Remaining: 2},
			},
			refreshLimits: domain.RefreshLimits{FreeLimit: 5, FreeCount: 2},
			listings: map[domain.ListingState][]domain.Ad{
				domain.ListingStateActive: {
					{ID: 101, Title: "Golf 7 TDI", DisplayPrice: "21.000 KM", State: "used"},
					{ID: 102, Title: "Passat B8", DisplayPrice: "28.500 KM", State: "used"},
				},
				domain.ListingStateHidden: {
					{ID: 201, Title: "Hidden Bike", DisplayPrice: "900 KM", State: "used"},
				},
			},
			detailByID: map[int]domain.ListingDetail{
				101: {ID: 101, Title: "Golf 7 TDI", Additional: domain.Additional{Description: "Clean service history"}, Views: 42},
			},
		},
	}

	m := newAuthedSellerTestModel(gw)
	v := m.View()
	for _, want := range []string{"@seller1", "refresh 3/5 free", "cars 2/3", "1:active", "5:hidden", "Golf 7 TDI"} {
		if !strings.Contains(v, want) {
			t.Fatalf("expected %q in authenticated seller view:\n%s", want, v)
		}
	}

	// Move down into inventory panel, paginate to page 2 and back.
	updated, _ := m.Update(tea.KeyMsg{Type: tea.KeyDown})
	m = updated.(Model)
	if m.account.focus != accFieldInventory {
		t.Fatalf("expected accFieldInventory focus, got %v", m.account.focus)
	}

	updated, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{']'}})
	m = runNonTickCmds(updated.(Model), cmd)
	if !strings.Contains(m.View(), "Passat B8") {
		t.Fatalf("expected page 2 listing Passat B8:\n%s", m.View())
	}

	updated, cmd = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'['}})
	m = runNonTickCmds(updated.(Model), cmd)
	if !strings.Contains(m.View(), "Golf 7 TDI") {
		t.Fatalf("expected page 1 listing Golf 7 TDI:\n%s", m.View())
	}

	// Open detail view and return with Esc.
	updated, cmd = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = runNonTickCmds(updated.(Model), cmd)
	if m.account.inv.viewMode != invViewDetail {
		t.Fatalf("expected detail view mode")
	}
	if dv := m.View(); !strings.Contains(dv, "Clean service history") || !strings.Contains(dv, "My Listing #101") {
		t.Fatalf("expected hydrated listing detail:\n%s", dv)
	}
	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	m = updated.(Model)
	if m.account.inv.viewMode != invViewList {
		t.Fatalf("expected return to inventory list")
	}

	// Switch to hidden state with key '5'.
	updated, cmd = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'5'}})
	m = runNonTickCmds(updated.(Model), cmd)
	if m.account.inv.state != domain.ListingStateHidden || !strings.Contains(m.View(), "Hidden Bike") {
		t.Fatalf("expected hidden state and Hidden Bike:\n%s", m.View())
	}
}

func TestTUISellerInventoryQuickActionsAndConfirm(t *testing.T) {
	gw := &sellerWriteStubGateway{
		accountOnlyStubGateway: accountOnlyStubGateway{
			authStubGateway: authStubGateway{
				status: domain.AuthStatus{Authenticated: true, Source: domain.AuthSourceFile, Username: "seller2"},
			},
			refreshLimits: domain.RefreshLimits{FreeLimit: 5, FreeCount: 2},
			listings: map[domain.ListingState][]domain.Ad{
				domain.ListingStateActive:   {{ID: 301, Title: "Active Item", DisplayPrice: "500 KM"}},
				domain.ListingStateInactive: {{ID: 302, Title: "Draft Item", DisplayPrice: "200 KM"}},
				domain.ListingStateHidden:   {{ID: 303, Title: "Hidden Item", DisplayPrice: "300 KM"}},
			},
		},
	}

	m := newAuthedSellerTestModel(gw)
	updated, _ := m.Update(tea.KeyMsg{Type: tea.KeyDown})
	m = updated.(Model)

	// 'v' hides active listing immediately.
	updated, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'v'}})
	m = runNonTickCmds(updated.(Model), cmd)

	// 'b' prompts for bump confirmation with quota info; 'n' cancels; 'b' + 'y' executes.
	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'b'}})
	m = updated.(Model)
	if m.account.inv.confirm == nil || !strings.Contains(m.View(), "3/5 free refreshes left") {
		t.Fatalf("expected bump confirmation prompt with quota info:\n%s", m.View())
	}
	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'n'}})
	m = updated.(Model)
	if m.account.inv.confirm != nil {
		t.Fatal("expected confirmation cancelled on 'n'")
	}
	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'b'}})
	m = updated.(Model)
	updated, cmd = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'y'}})
	m = runNonTickCmds(updated.(Model), cmd)

	// 'x' finishes active listing after confirmation.
	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'x'}})
	m = updated.(Model)
	updated, cmd = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'y'}})
	m = runNonTickCmds(updated.(Model), cmd)

	// 'd' confirms irreversible delete; 'n' cancels, 'd' + 'y' deletes.
	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'d'}})
	m = updated.(Model)
	if m.account.inv.confirm == nil || !strings.Contains(m.View(), "Permanently delete #301") {
		t.Fatalf("expected delete confirmation prompt:\n%s", m.View())
	}
	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'n'}})
	m = updated.(Model)
	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'d'}})
	m = updated.(Model)
	updated, cmd = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'y'}})
	m = runNonTickCmds(updated.(Model), cmd)

	// Switch to inactive ('3') and publish ('a' + 'y').
	updated, cmd = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'3'}})
	m = runNonTickCmds(updated.(Model), cmd)
	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'a'}})
	m = updated.(Model)
	updated, cmd = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'y'}})
	m = runNonTickCmds(updated.(Model), cmd)

	// Switch to hidden ('5') and unhide ('v').
	updated, cmd = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'5'}})
	m = runNonTickCmds(updated.(Model), cmd)
	updated, cmd = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'v'}})
	m = runNonTickCmds(updated.(Model), cmd)

	want := []string{"hide", "refresh", "finish", "delete", "publish", "unhide"}
	if len(gw.actions) != len(want) {
		t.Fatalf("expected actions %v, got %v", want, gw.actions)
	}
	for i := range want {
		if gw.actions[i] != want[i] {
			t.Fatalf("action[%d]: want %q, got %q (all=%v)", i, want[i], gw.actions[i], gw.actions)
		}
	}
}

func TestTUISellerInventoryReadOnlyAccountFallback(t *testing.T) {
	gw := &accountOnlyStubGateway{
		authStubGateway: authStubGateway{
			status: domain.AuthStatus{Authenticated: true, Source: domain.AuthSourceFile, Username: "readonly"},
		},
		listings: map[domain.ListingState][]domain.Ad{
			domain.ListingStateActive: {{ID: 401, Title: "ReadOnly Item", DisplayPrice: "100 KM"}},
		},
	}

	m := newModel(context.Background(), gw)
	updated, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	m = runNonTickCmds(updated.(Model), updated.(Model).Init())
	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyTab})
	m = updated.(Model)
	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyDown})
	m = updated.(Model)

	// Pressing write keys on a read-only account gateway must be a safe no-op.
	acc, accCmd := m.account.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'d'}})
	m.account = acc
	if accCmd != nil || m.account.inv.confirm != nil || m.account.inv.mutating {
		t.Fatal("expected write shortcut to be ignored when PikWriteGateway is not implemented")
	}
	if !strings.Contains(m.View(), "ReadOnly Item") {
		t.Fatalf("expected listing visible in read-only mode:\n%s", m.View())
	}
}

type phase7SellerStubGateway struct {
	sellerWriteStubGateway
	peers        []domain.Ad
	lastPrice    *float64
	lastDiscount *domain.DiscountRequest
	lastMainImg  string
}

func (g *phase7SellerStubGateway) SearchAds(context.Context, domain.SearchQuery) (domain.SearchResult, error) {
	return domain.SearchResult{
		Ads:  g.peers,
		Meta: domain.SearchMeta{Total: len(g.peers), CurrentPage: 1, LastPage: 1},
	}, nil
}

func (g *phase7SellerStubGateway) UpdateListing(_ context.Context, id int, in domain.ListingWriteInput) (domain.ListingMutationResult, error) {
	g.lastPrice = in.Price
	return g.record("update", id), nil
}

func (g *phase7SellerStubGateway) SetDiscount(_ context.Context, id int, req domain.DiscountRequest) (domain.ListingMutationResult, error) {
	cp := req
	g.lastDiscount = &cp
	return g.record("discount", id), nil
}

func (g *phase7SellerStubGateway) SetMainListingImage(_ context.Context, id int, imageID string) (domain.ListingMutationResult, error) {
	g.lastMainImg = imageID
	return g.record("image_main", id), nil
}

func TestTUISellerPriceDiscountImagesAndMarketHint(t *testing.T) {
	gw := &phase7SellerStubGateway{
		sellerWriteStubGateway: sellerWriteStubGateway{
			accountOnlyStubGateway: accountOnlyStubGateway{
				authStubGateway: authStubGateway{
					status: domain.AuthStatus{Authenticated: true, Source: domain.AuthSourceFile, Username: "seller"},
				},
				listings: map[domain.ListingState][]domain.Ad{
					domain.ListingStateActive: {
						{ID: 701, Title: "Golf 7 2.0 TDI", CategoryID: 18, Price: 21000, DisplayPrice: "21.000 KM", Status: "active", Available: true},
					},
					domain.ListingStateInactive: {
						{ID: 702, Title: "Draft Laptop", CategoryID: 39, Price: 900, DisplayPrice: "900 KM", Status: "inactive"},
					},
				},
				detailByID: map[int]domain.ListingDetail{
					701: {
						ID:         701,
						Title:      "Golf 7 2.0 TDI",
						CategoryID: 18,
						Price:      21000,
						Status:     "active",
						Available:  true,
						Images: []string{
							"https://cdn.olx.ba/artikli/701/img-1.jpg",
							"https://cdn.olx.ba/artikli/701/img-2.jpg",
						},
					},
					702: {
						ID:         702,
						Title:      "Draft Laptop",
						CategoryID: 39,
						Price:      900,
						Status:     "inactive",
					},
				},
			},
		},
		peers: []domain.Ad{
			{ID: 801, Title: "Golf 7 2.0 TDI", CategoryID: 18, Price: 18000, Status: "active", Available: true},
			{ID: 802, Title: "Golf 7 2.0 TDI", CategoryID: 18, Price: 19000, Status: "active", Available: true},
			{ID: 803, Title: "Golf 7 2.0 TDI", CategoryID: 18, Price: 20000, Status: "active", Available: true},
			{ID: 804, Title: "Golf 7 2.0 TDI", CategoryID: 18, Price: 21000, Status: "active", Available: true},
		},
	}

	m := newModel(context.Background(), gw)
	updated, _ := m.Update(tea.WindowSizeMsg{Width: 110, Height: 34})
	m = runNonTickCmds(updated.(Model), updated.(Model).Init())
	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyTab}) // Account tab
	m = updated.(Model)
	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyDown}) // focus inventory
	m = updated.(Model)

	// 1. Open detail on #701 -> auto-loads detail + inline market price hint.
	updated, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = runNonTickCmds(updated.(Model), cmd)
	detView := m.View()
	if !strings.Contains(detView, "Market:") || !strings.Contains(detView, "fast-sale") || !strings.Contains(detView, "competitive") {
		t.Fatalf("expected inline market price hint in detail view:\n%s", detView)
	}

	// 2. Open Discount modal ('c'), enter 18500, pick 30 days, and Apply Discount.
	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'c'}})
	m = updated.(Model)
	if m.account.inv.modal != invModalDiscount {
		t.Fatalf("expected discount modal open, got %v", m.account.inv.modal)
	}
	if m.quittable() {
		t.Fatal("quittable() must be false while discount modal is open")
	}
	m = typeRunes(m, "18500")
	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyDown}) // focus duration
	m = updated.(Model)
	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyRight}) // 7 -> 30 days
	m = updated.(Model)
	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyDown}) // focus Apply Discount
	m = updated.(Model)
	updated, cmd = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = runNonTickCmds(updated.(Model), cmd)
	if gw.lastDiscount == nil || gw.lastDiscount.Price != 18500 || gw.lastDiscount.Days != 30 {
		t.Fatalf("expected SetDiscount(18500, 30d), got %+v", gw.lastDiscount)
	}

	// Also test End Discount via Discount modal.
	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'%'}})
	m = updated.(Model)
	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyDown})  // duration
	updated, _ = updated.(Model).Update(tea.KeyMsg{Type: tea.KeyDown})  // apply
	updated, _ = updated.(Model).Update(tea.KeyMsg{Type: tea.KeyRight}) // end discount
	m = updated.(Model)
	updated, cmd = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = runNonTickCmds(updated.(Model), cmd)
	if len(gw.actions) < 2 || gw.actions[len(gw.actions)-1] != "discount_finish" {
		t.Fatalf("expected discount_finish action, got %v", gw.actions)
	}

	// 3. Open Images modal ('i'), select second image, promote to main cover.
	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'i'}})
	m = updated.(Model)
	if m.account.inv.modal != invModalImages {
		t.Fatalf("expected images modal open, got %v", m.account.inv.modal)
	}
	if !strings.Contains(m.View(), "img-2.jpg") {
		t.Fatalf("expected listing images in images modal:\n%s", m.View())
	}
	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyDown})
	m = updated.(Model)
	updated, cmd = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = runNonTickCmds(updated.(Model), cmd)
	if gw.lastMainImg != "img-2" {
		t.Fatalf("expected SetMainListingImage('img-2'), got %q", gw.lastMainImg)
	}

	// 4. Back to list, switch to inactive ('3'), open Quick Price Edit ('e') -> verify DRAFT auto-publish warning & update.
	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	m = updated.(Model)
	updated, cmd = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'3'}})
	m = runNonTickCmds(updated.(Model), cmd)
	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'e'}})
	m = updated.(Model)
	if m.account.inv.modal != invModalPrice {
		t.Fatalf("expected price modal open, got %v", m.account.inv.modal)
	}
	priceView := m.View()
	if !strings.Contains(priceView, "DRAFT") || !strings.Contains(priceView, "automatically publishes") {
		t.Fatalf("expected explicit DRAFT auto-publish warning on inactive listing price modal:\n%s", priceView)
	}
	// Clear pre-filled "900" and enter "850"
	for range 4 {
		updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyBackspace})
		m = updated.(Model)
	}
	m = typeRunes(m, "850")
	updated, cmd = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = runNonTickCmds(updated.(Model), cmd)
	if gw.lastPrice == nil || *gw.lastPrice != 850 {
		t.Fatalf("expected UpdateListing price 850, got %v", gw.lastPrice)
	}
}

func TestTUIAccountDisplaysActiveProfileBadge(t *testing.T) {
	gw := &accountOnlyStubGateway{
		authStubGateway: authStubGateway{
			status: domain.AuthStatus{
				Authenticated: true,
				Source:        domain.AuthSourceFile,
				ActiveProfile: "shop",
				Username:      "myshop",
			},
		},
	}

	m := newModel(context.Background(), gw)
	updated, _ := m.Update(tea.WindowSizeMsg{Width: 110, Height: 30})
	m = runNonTickCmds(updated.(Model), updated.(Model).Init())

	v := m.View()
	if !strings.Contains(v, "@myshop [shop]") {
		t.Fatalf("expected header badge to include active profile [shop], got:\n%s", v)
	}

	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyTab})
	m = updated.(Model)
	accView := m.View()
	if !strings.Contains(accView, "Profile") || !strings.Contains(accView, "shop") {
		t.Fatalf("expected Account tab status to display Profile shop, got:\n%s", accView)
	}
}
