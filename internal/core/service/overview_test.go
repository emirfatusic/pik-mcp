package service

import (
	"context"
	"testing"
	"time"

	"github.com/mustafaGlobal/pik-mcp/internal/core/domain"
	"github.com/mustafaGlobal/pik-mcp/internal/core/port"
)

type overviewStubGateway struct {
	draftStubGateway
	me            domain.UserProfile
	refreshLimits domain.RefreshLimits
	listingLimits domain.ListingLimits
	counts        map[domain.ListingState]int
}

func (g *overviewStubGateway) Login(context.Context, string, string, string) (domain.AuthStatus, error) {
	return domain.AuthStatus{}, nil
}
func (g *overviewStubGateway) Logout(context.Context) error { return nil }
func (g *overviewStubGateway) AuthStatus(context.Context, bool) (domain.AuthStatus, error) {
	return domain.AuthStatus{}, nil
}
func (g *overviewStubGateway) Me(context.Context) (domain.UserProfile, error) {
	return g.me, nil
}
func (g *overviewStubGateway) MyListings(_ context.Context, state domain.ListingState, _ int) (domain.SearchResult, error) {
	return domain.SearchResult{
		Meta: domain.SearchMeta{Total: g.counts[state], LastPage: 1, CurrentPage: 1, PerPage: 20},
	}, nil
}
func (g *overviewStubGateway) ListingLimits(context.Context) (domain.ListingLimits, error) {
	return g.listingLimits, nil
}
func (g *overviewStubGateway) RefreshLimits(context.Context) (domain.RefreshLimits, error) {
	return g.refreshLimits, nil
}
func (g *overviewStubGateway) SponsorPrice(context.Context, int, domain.SponsorPriceRequest) (domain.SponsorPriceBreakdown, error) {
	return domain.SponsorPriceBreakdown{}, nil
}

var (
	_ port.PikAuthGateway    = (*overviewStubGateway)(nil)
	_ port.PikAccountGateway = (*overviewStubGateway)(nil)
)

func TestBuildAccountOverviewAndAlerts(t *testing.T) {
	now := time.Date(2026, 8, 15, 10, 0, 0, 0, time.UTC)
	bal := 5.0
	gw := &overviewStubGateway{
		me: domain.UserProfile{
			ID:       42,
			Username: "testshop",
			Credit:   &bal,
			Shop: &domain.ShopInfo{
				Package: "Gold",
				EndsAt:  now.Add(48 * time.Hour).Format(time.RFC3339),
			},
		},
		refreshLimits: domain.RefreshLimits{
			FreeLimit:    100,
			FreeCount:    100,
			PaidCount:    2,
			ListingCount: 40,
		},
		listingLimits: domain.ListingLimits{
			Cars:  &domain.SegmentLimit{Limit: 10, Used: 10, Remaining: 0},
			Other: &domain.SegmentLimit{Limit: 100, Used: 85, Remaining: 15},
		},
		counts: map[domain.ListingState]int{
			domain.ListingStateActive:   40,
			domain.ListingStateFinished: 12,
			domain.ListingStateInactive: 2,
			domain.ListingStateExpired:  5,
			domain.ListingStateHidden:   3,
		},
	}

	ov, err := BuildAccountOverview(context.Background(), gw, func() time.Time { return now })
	if err != nil {
		t.Fatalf("BuildAccountOverview error: %v", err)
	}
	if ov.Inventory.Active != 40 || ov.Inventory.Total != 62 {
		t.Fatalf("unexpected inventory counts: %+v", ov.Inventory)
	}
	if ov.Refresh == nil || ov.Refresh.FreeRemaining != 0 || ov.Refresh.UsedPercent != 100 {
		t.Fatalf("unexpected refresh summary: %+v", ov.Refresh)
	}
	if len(ov.ListingLimits) != 2 || ov.ListingLimits[0].Status != "full" || ov.ListingLimits[1].Status != "warning" {
		t.Fatalf("unexpected listing limits: %+v", ov.ListingLimits)
	}

	gotAlerts := make(map[string]string)
	for _, a := range ov.Alerts {
		gotAlerts[a.Code] = a.Severity
	}
	for code, sev := range map[string]string{
		"shop_package_expiring":   "urgent",
		"credits_low":             "info",
		"refresh_quota_exhausted": "warning",
		"posting_limit_full":      "urgent",
		"posting_limit_high":      "warning",
		"expired_listings":        "info",
	} {
		if gotAlerts[code] != sev {
			t.Errorf("expected alert %s=%s, got %q (all=%+v)", code, sev, gotAlerts[code], ov.Alerts)
		}
	}
}
