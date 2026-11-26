package service

import (
	"context"
	"fmt"
	"math"
	"sync"
	"time"

	"github.com/mustafaGlobal/pik-mcp/internal/core/domain"
	"github.com/mustafaGlobal/pik-mcp/internal/core/port"
)

// BuildAccountOverview aggregates GET /me, GET /listing/refresh/limits,
// GET /listing-limits, and inventory counts across all 5 listing states into a
// single compact seller report with actionable alerts.
func BuildAccountOverview(ctx context.Context, gateway port.PikGateway, nowFn func() time.Time) (domain.AccountOverview, error) {
	authGW, ok := port.AsAuthGateway(gateway)
	if !ok {
		return domain.AccountOverview{}, fmt.Errorf("gateway does not support authentication")
	}
	acctGW, ok := port.AsAccountGateway(gateway)
	if !ok {
		return domain.AccountOverview{}, fmt.Errorf("gateway does not support seller account queries")
	}
	if nowFn == nil {
		nowFn = time.Now
	}
	now := nowFn().UTC()

	// Fetch /me first so authentication/elicitation runs cleanly once.
	profile, err := authGW.Me(ctx)
	if err != nil {
		return domain.AccountOverview{}, err
	}

	overview := domain.AccountOverview{
		SchemaVersion: domain.SchemaVersion,
		Account:       profile,
	}

	var (
		mu             sync.Mutex
		wg             sync.WaitGroup
		refreshLimits  *domain.RefreshLimits
		listingLimits  *domain.ListingLimits
		stateCounts    = make(map[domain.ListingState]int, 5)
		partialErrors  []string
	)
	recordPartial := func(label string, err error) {
		if err == nil {
			return
		}
		mu.Lock()
		partialErrors = append(partialErrors, fmt.Sprintf("%s: %v", label, err))
		mu.Unlock()
	}

	wg.Add(2)
	go func() {
		defer wg.Done()
		rl, rErr := acctGW.RefreshLimits(ctx)
		if rErr != nil {
			recordPartial("refresh_limits", rErr)
			return
		}
		mu.Lock()
		refreshLimits = &rl
		mu.Unlock()
	}()
	go func() {
		defer wg.Done()
		ll, lErr := acctGW.ListingLimits(ctx)
		if lErr != nil {
			recordPartial("listing_limits", lErr)
			return
		}
		mu.Lock()
		listingLimits = &ll
		mu.Unlock()
	}()

	states := []domain.ListingState{
		domain.ListingStateActive,
		domain.ListingStateFinished,
		domain.ListingStateInactive,
		domain.ListingStateExpired,
		domain.ListingStateHidden,
	}
	for _, st := range states {
		st := st
		wg.Add(1)
		go func() {
			defer wg.Done()
			res, sErr := acctGW.MyListings(ctx, st, 1)
			if sErr != nil {
				recordPartial("listings_"+string(st), sErr)
				return
			}
			total := res.Meta.Total
			if total == 0 && len(res.Ads) > 0 {
				total = len(res.Ads)
			}
			mu.Lock()
			stateCounts[st] = total
			mu.Unlock()
		}()
	}

	wg.Wait()

	overview.Inventory = domain.InventoryCounts{
		Active:   stateCounts[domain.ListingStateActive],
		Finished: stateCounts[domain.ListingStateFinished],
		Inactive: stateCounts[domain.ListingStateInactive],
		Expired:  stateCounts[domain.ListingStateExpired],
		Hidden:   stateCounts[domain.ListingStateHidden],
	}
	overview.Inventory.Total = overview.Inventory.Active +
		overview.Inventory.Finished +
		overview.Inventory.Inactive +
		overview.Inventory.Expired +
		overview.Inventory.Hidden

	if refreshLimits != nil {
		rem := refreshLimits.FreeLimit - refreshLimits.FreeCount
		if rem < 0 {
			rem = 0
		}
		pct := 0.0
		if refreshLimits.FreeLimit > 0 {
			pct = math.Round(float64(refreshLimits.FreeCount)/float64(refreshLimits.FreeLimit)*1000) / 10
		}
		overview.Refresh = &domain.RefreshQuotaSummary{
			FreeLimit:     refreshLimits.FreeLimit,
			FreeCount:     refreshLimits.FreeCount,
			FreeRemaining: rem,
			PaidCount:     refreshLimits.PaidCount,
			ListingCount:  refreshLimits.ListingCount,
			UsedPercent:   pct,
		}
	}

	if listingLimits != nil {
		addSeg := func(name string, seg *domain.SegmentLimit) {
			if seg == nil {
				return
			}
			pct := 0.0
			if seg.Limit > 0 {
				pct = math.Round(float64(seg.Used)/float64(seg.Limit)*1000) / 10
			}
			status := "ok"
			if seg.Limit > 0 && (seg.Remaining <= 0 || seg.Used >= seg.Limit) {
				status = "full"
			} else if pct >= 80 {
				status = "warning"
			}
			overview.ListingLimits = append(overview.ListingLimits, domain.SegmentLimitSummary{
				Segment:     name,
				Limit:       seg.Limit,
				Used:        seg.Used,
				Remaining:   seg.Remaining,
				UsedPercent: pct,
				Status:      status,
			})
		}
		addSeg("cars", listingLimits.Cars)
		addSeg("real_estate", listingLimits.RealEstate)
		addSeg("other", listingLimits.Other)
	}

	overview.PartialErrors = partialErrors
	overview.Alerts = computeAccountAlerts(overview, now)
	return overview, nil
}

func computeAccountAlerts(ov domain.AccountOverview, now time.Time) []domain.AccountAlert {
	var alerts []domain.AccountAlert

	// 1. Shop package expiration alerts (3 / 14 / 30 days).
	if ov.Account.Shop != nil && ov.Account.Shop.EndsAt != "" {
		if endsAt, err := time.Parse(time.RFC3339, ov.Account.Shop.EndsAt); err == nil {
			daysLeft := int(math.Floor(endsAt.Sub(now).Hours() / 24))
			pkg := ov.Account.Shop.Package
			if pkg == "" {
				pkg = "Shop"
			}
			switch {
			case daysLeft < 0:
				alerts = append(alerts, domain.AccountAlert{
					Code:     "shop_package_expired",
					Severity: "urgent",
					Message:  fmt.Sprintf("%s package expired %d day(s) ago (%s)", pkg, -daysLeft, endsAt.Format("2006-01-02")),
				})
			case daysLeft <= 3:
				alerts = append(alerts, domain.AccountAlert{
					Code:     "shop_package_expiring",
					Severity: "urgent",
					Message:  fmt.Sprintf("%s package expires in %d day(s) (%s)", pkg, daysLeft, endsAt.Format("2006-01-02")),
				})
			case daysLeft <= 14:
				alerts = append(alerts, domain.AccountAlert{
					Code:     "shop_package_expiring",
					Severity: "warning",
					Message:  fmt.Sprintf("%s package expires in %d days (%s)", pkg, daysLeft, endsAt.Format("2006-01-02")),
				})
			case daysLeft <= 30:
				alerts = append(alerts, domain.AccountAlert{
					Code:     "shop_package_expiring",
					Severity: "info",
					Message:  fmt.Sprintf("%s package expires in %d days (%s)", pkg, daysLeft, endsAt.Format("2006-01-02")),
				})
			}
		}
	}

	// 2. Credit balance alerts.
	if ov.Account.Credit != nil {
		bal := *ov.Account.Credit
		if bal <= 0 {
			alerts = append(alerts, domain.AccountAlert{
				Code:     "credits_empty",
				Severity: "warning",
				Message:  "PIK credit balance is 0.00 KM (paid categories, discounts, and sponsorships unavailable)",
			})
		} else if bal < 10 {
			alerts = append(alerts, domain.AccountAlert{
				Code:     "credits_low",
				Severity: "info",
				Message:  fmt.Sprintf("PIK credit balance is low: %.2f KM", bal),
			})
		}
	}

	// 3. Refresh quota alerts.
	if ov.Refresh != nil && ov.Refresh.FreeLimit > 0 {
		if ov.Refresh.FreeRemaining == 0 {
			alerts = append(alerts, domain.AccountAlert{
				Code:     "refresh_quota_exhausted",
				Severity: "warning",
				Message:  fmt.Sprintf("Free refresh quota exhausted (%d/%d used); further refreshes will cost credits", ov.Refresh.FreeCount, ov.Refresh.FreeLimit),
			})
		} else if ov.Refresh.UsedPercent >= 85 {
			alerts = append(alerts, domain.AccountAlert{
				Code:     "refresh_quota_low",
				Severity: "info",
				Message:  fmt.Sprintf("Free refresh quota is %.1f%% used (%d remaining of %d)", ov.Refresh.UsedPercent, ov.Refresh.FreeRemaining, ov.Refresh.FreeLimit),
			})
		}
	}

	// 4. Per-segment posting limit alerts.
	for _, seg := range ov.ListingLimits {
		switch seg.Status {
		case "full":
			alerts = append(alerts, domain.AccountAlert{
				Code:     "posting_limit_full",
				Severity: "urgent",
				Message:  fmt.Sprintf("Posting limit reached for %s (%d/%d used)", seg.Segment, seg.Used, seg.Limit),
			})
		case "warning":
			alerts = append(alerts, domain.AccountAlert{
				Code:     "posting_limit_high",
				Severity: "warning",
				Message:  fmt.Sprintf("Posting limit for %s is %.1f%% used (%d remaining of %d)", seg.Segment, seg.UsedPercent, seg.Remaining, seg.Limit),
			})
		}
	}

	// 5. Expired listings alert.
	if ov.Inventory.Expired > 0 {
		alerts = append(alerts, domain.AccountAlert{
			Code:     "expired_listings",
			Severity: "info",
			Message:  fmt.Sprintf("%d expired listing(s) waiting for renewal or cleanup", ov.Inventory.Expired),
		})
	}

	return alerts
}
