package service

import (
	"bufio"
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/mustafaGlobal/pik-mcp/internal/core/domain"
	"github.com/mustafaGlobal/pik-mcp/internal/core/port"
)

// BulkItemResult records the planned or executed outcome of a single item in a
// bulk listing operation.
type BulkItemResult struct {
	Index     int      `json:"index"`
	ListingID int      `json:"listing_id,omitempty"`
	SKU       string   `json:"sku,omitempty"`
	Title     string   `json:"title,omitempty"`
	Action    string   `json:"action"` // "create" | "update" | "refresh" | "hide" | "unhide" | "finish" | "publish" | "delete" | "discount_set" | "skip" | "error"
	Status    string   `json:"status"` // "ok" | "skipped" | "failed" | "dry_run"
	OldPrice  *float64 `json:"old_price,omitempty"`
	NewPrice  *float64 `json:"new_price,omitempty"`
	Warning   string   `json:"warning,omitempty"`
	Message   string   `json:"message,omitempty"`
	Error     string   `json:"error,omitempty"`
}

// BulkSummary aggregates per-item outcomes for any bulk listing command.
type BulkSummary struct {
	SchemaVersion int              `json:"schema_version"`
	Operation     string           `json:"operation,omitempty"`
	DryRun        bool             `json:"dry_run"`
	Total         int              `json:"total"`
	Succeeded     int              `json:"succeeded"`
	Skipped       int              `json:"skipped"`
	Failed        int              `json:"failed"`
	Cancelled     bool             `json:"cancelled,omitempty"`
	Warnings      []string         `json:"warnings,omitempty"`
	Items         []BulkItemResult `json:"items"`
}

func newBulkSummary(operation string, dryRun bool) BulkSummary {
	return BulkSummary{
		SchemaVersion: domain.SchemaVersion,
		Operation:     operation,
		DryRun:        dryRun,
		Items:         []BulkItemResult{},
	}
}

func (s *BulkSummary) addItem(item BulkItemResult, hook func(BulkItemResult)) {
	item.Index = len(s.Items)
	s.Items = append(s.Items, item)
	s.Total++
	switch item.Status {
	case "ok", "dry_run":
		s.Succeeded++
	case "skipped":
		s.Skipped++
	case "failed":
		s.Failed++
	}
	if item.Warning != "" {
		s.addWarning(item.Warning)
	}
	if hook != nil {
		hook(item)
	}
}

func (s *BulkSummary) addWarning(w string) {
	w = strings.TrimSpace(w)
	if w == "" {
		return
	}
	for _, existing := range s.Warnings {
		if existing == w {
			return
		}
	}
	s.Warnings = append(s.Warnings, w)
}

// MutationCount returns how many items represent actual planned or executed
// write mutations (excluding skips and failures).
func (s BulkSummary) MutationCount() int {
	n := 0
	for _, it := range s.Items {
		if (it.Status == "dry_run" || it.Status == "ok") && it.Action != "skip" && it.Action != "error" {
			n++
		}
	}
	return n
}

func combineBulkHooks(onItem func(BulkItemResult), onProgress func(done, total int, item BulkItemResult), total int) func(BulkItemResult) {
	if onProgress == nil {
		return onItem
	}
	return func(item BulkItemResult) {
		if onItem != nil {
			onItem(item)
		}
		onProgress(item.Index+1, total, item)
	}
}

// BulkRefreshOptions configures BulkRefresh.
type BulkRefreshOptions struct {
	FreeOnly      bool
	CategoryID    int
	TitleContains string
	MinAge        time.Duration
	Limit         int
	DryRun        bool
	StopOnError   bool
	Now           func() time.Time
	OnItem        func(BulkItemResult)
	OnProgress    func(done, total int, item BulkItemResult)
}

// BulkRefresh bumps eligible active listings oldest-bumped first, strictly
// capping at free refresh quota when opts.FreeOnly is true.
func BulkRefresh(ctx context.Context, gateway port.PikGateway, opts BulkRefreshOptions) (BulkSummary, error) {
	summary := newBulkSummary("refresh", opts.DryRun)
	ag, ok := port.AsAccountGateway(gateway)
	if !ok {
		return summary, fmt.Errorf("gateway does not support seller account queries")
	}
	var wg port.PikWriteGateway
	if !opts.DryRun {
		var okW bool
		wg, okW = port.AsWriteGateway(gateway)
		if !okW {
			return summary, fmt.Errorf("gateway does not support listing mutations")
		}
	}

	limits, err := ag.RefreshLimits(ctx)
	if err != nil {
		return summary, fmt.Errorf("fetching refresh limits: %w", err)
	}
	remainingFree := limits.FreeLimit - limits.FreeCount
	if remainingFree < 0 {
		remainingFree = 0
	}

	active, err := fetchAllMyListings(ctx, ag, domain.ListingStateActive)
	if err != nil {
		return summary, fmt.Errorf("fetching active listings: %w", err)
	}

	nowFn := opts.Now
	if nowFn == nil {
		nowFn = time.Now
	}
	now := nowFn()
	titleNeedle := domain.NormaliseText(opts.TitleContains)

	eligible := make([]domain.Ad, 0, len(active))
	for _, ad := range active {
		if opts.CategoryID > 0 && ad.CategoryID != opts.CategoryID {
			continue
		}
		if titleNeedle != "" && !strings.Contains(domain.NormaliseText(ad.Title), titleNeedle) {
			continue
		}
		if opts.MinAge > 0 && ad.Date > 0 {
			bumpedAt := time.Unix(ad.Date, 0)
			if now.Sub(bumpedAt) < opts.MinAge {
				continue
			}
		}
		eligible = append(eligible, ad)
	}

	// Oldest-bumped first so stale listings get refreshed first.
	sort.Slice(eligible, func(i, j int) bool {
		if eligible[i].Date != eligible[j].Date {
			return eligible[i].Date < eligible[j].Date
		}
		return eligible[i].ID < eligible[j].ID
	})

	itemHook := combineBulkHooks(opts.OnItem, opts.OnProgress, len(eligible))
	quotaExhausted := false
	for i, ad := range eligible {
		if opts.Limit > 0 && i >= opts.Limit {
			summary.addItem(BulkItemResult{
				ListingID: ad.ID,
				Title:     ad.Title,
				Action:    "skip",
				Status:    "skipped",
				Message:   fmt.Sprintf("limit reached (%d)", opts.Limit),
			}, itemHook)
			continue
		}
		if opts.FreeOnly && i >= remainingFree {
			summary.addItem(BulkItemResult{
				ListingID: ad.ID,
				Title:     ad.Title,
				Action:    "skip",
				Status:    "skipped",
				Message:   "free quota exhausted",
			}, itemHook)
			continue
		}

		if opts.DryRun {
			summary.addItem(BulkItemResult{
				ListingID: ad.ID,
				Title:     ad.Title,
				Action:    "refresh",
				Status:    "dry_run",
				Message:   refreshDryRunMessage(ad.Date, now),
			}, itemHook)
			continue
		}

		if quotaExhausted {
			summary.addItem(BulkItemResult{
				ListingID: ad.ID,
				Title:     ad.Title,
				Action:    "skip",
				Status:    "skipped",
				Message:   "stopped: quota or credit limit reached",
			}, itemHook)
			continue
		}

		if err := ctx.Err(); err != nil {
			summary.Cancelled = true
			break
		}

		res, err := wg.RefreshListing(ctx, ad.ID)
		if err != nil {
			summary.addItem(BulkItemResult{
				ListingID: ad.ID,
				Title:     ad.Title,
				Action:    "refresh",
				Status:    "failed",
				Error:     err.Error(),
			}, itemHook)
			if isQuotaOrCreditError(err) {
				quotaExhausted = true
				summary.addWarning("stopped remaining refreshes after quota/credit error from PIK API")
				continue
			}
			if opts.StopOnError {
				break
			}
			continue
		}

		msg := strings.TrimSpace(res.Message)
		if msg == "" {
			msg = "refreshed"
		}
		summary.addItem(BulkItemResult{
			ListingID: ad.ID,
			Title:     ad.Title,
			Action:    "refresh",
			Status:    "ok",
			Message:   msg,
		}, itemHook)
	}

	return summary, nil
}

// BulkPriceOptions configures BulkPriceUpdate.
type BulkPriceOptions struct {
	IDs           []int
	CategoryID    int
	TitleContains string
	Mode          string  // "percent" | "fixed" | "set"
	Amount        float64 // percent delta (e.g. -10), fixed KM delta (e.g. -50), or exact KM price
	Limit         int     // max items to process (default 100, hard cap 500)
	DryRun        bool
	StopOnError   bool
	OnItem        func(BulkItemResult)
	OnProgress    func(done, total int, item BulkItemResult)
}

// BulkPriceUpdate adjusts the price of multiple listings at once by percentage,
// fixed KM delta, or exact price. Always supports DryRun for safe previews.
func BulkPriceUpdate(ctx context.Context, gateway port.PikGateway, opts BulkPriceOptions) (BulkSummary, error) {
	summary := newBulkSummary("price_update", opts.DryRun)
	mode := strings.ToLower(strings.TrimSpace(opts.Mode))
	switch mode {
	case "percent", "fixed", "set":
	default:
		return summary, fmt.Errorf("invalid price update mode %q (expected percent, fixed, or set)", opts.Mode)
	}
	if mode == "set" && opts.Amount <= 0 {
		return summary, fmt.Errorf("amount must be greater than 0 when mode='set'")
	}
	if (mode == "percent" || mode == "fixed") && opts.Amount == 0 {
		return summary, fmt.Errorf("amount must be non-zero when mode=%q", mode)
	}
	if mode == "percent" && opts.Amount <= -100 {
		return summary, fmt.Errorf("percent amount must be greater than -100 (got %.2f)", opts.Amount)
	}

	ids := dedupePositiveIDs(opts.IDs)
	if len(ids) == 0 && opts.CategoryID <= 0 && strings.TrimSpace(opts.TitleContains) == "" {
		return summary, fmt.Errorf("specify ids, category_id, or title_contains to select listings for bulk price update")
	}

	limit := opts.Limit
	if limit <= 0 {
		limit = 100
	}
	if limit > 500 {
		limit = 500
	}

	var wg port.PikWriteGateway
	if !opts.DryRun {
		var okW bool
		wg, okW = port.AsWriteGateway(gateway)
		if !okW {
			return summary, fmt.Errorf("gateway does not support listing mutations")
		}
	}

	type priceTarget struct {
		id       int
		title    string
		curPrice float64
		hasPrice bool
	}

	var targets []priceTarget
	var itemHook func(BulkItemResult)
	if len(ids) > 0 && opts.CategoryID <= 0 && strings.TrimSpace(opts.TitleContains) == "" {
		if len(ids) > limit {
			ids = ids[:limit]
		}
		itemHook = combineBulkHooks(opts.OnItem, opts.OnProgress, len(ids))
		for _, id := range ids {
			if err := ctx.Err(); err != nil {
				summary.Cancelled = true
				return summary, nil
			}
			det, err := gateway.Listing(ctx, id)
			if err != nil {
				summary.addItem(BulkItemResult{
					ListingID: id,
					Action:    "error",
					Status:    "failed",
					Error:     fmt.Sprintf("loading listing %d: %v", id, err),
				}, itemHook)
				if opts.StopOnError {
					return summary, nil
				}
				continue
			}
			targets = append(targets, priceTarget{
				id:       id,
				title:    det.Title,
				curPrice: det.Price,
				hasPrice: det.Price > 0,
			})
		}
	} else {
		ag, ok := port.AsAccountGateway(gateway)
		if !ok {
			return summary, fmt.Errorf("gateway does not support seller account queries")
		}
		active, err := fetchAllMyListings(ctx, ag, domain.ListingStateActive)
		if err != nil {
			return summary, fmt.Errorf("fetching active listings: %w", err)
		}
		idSet := make(map[int]bool, len(ids))
		for _, id := range ids {
			idSet[id] = true
		}
		titleNeedle := domain.NormaliseText(opts.TitleContains)
		for _, ad := range active {
			if len(idSet) > 0 && !idSet[ad.ID] {
				continue
			}
			if opts.CategoryID > 0 && ad.CategoryID != opts.CategoryID {
				continue
			}
			if titleNeedle != "" && !strings.Contains(domain.NormaliseText(ad.Title), titleNeedle) {
				continue
			}
			targets = append(targets, priceTarget{
				id:       ad.ID,
				title:    ad.Title,
				curPrice: ad.Price,
				hasPrice: ad.Price > 0,
			})
			if len(targets) >= limit {
				break
			}
		}
		itemHook = combineBulkHooks(opts.OnItem, opts.OnProgress, len(targets))
	}

	for _, t := range targets {
		if err := ctx.Err(); err != nil {
			summary.Cancelled = true
			break
		}
		if (mode == "percent" || mode == "fixed") && !t.hasPrice {
			summary.addItem(BulkItemResult{
				ListingID: t.id,
				Title:     t.title,
				Action:    "skip",
				Status:    "skipped",
				Message:   "listing has no numeric price",
			}, itemHook)
			continue
		}

		var nextPrice float64
		switch mode {
		case "percent":
			nextPrice = roundKM(t.curPrice * (1 + opts.Amount/100.0))
		case "fixed":
			nextPrice = roundKM(t.curPrice + opts.Amount)
		case "set":
			nextPrice = roundKM(opts.Amount)
		}

		if nextPrice <= 0 {
			old := t.curPrice
			summary.addItem(BulkItemResult{
				ListingID: t.id,
				Title:     t.title,
				Action:    "skip",
				Status:    "skipped",
				OldPrice:  &old,
				Message:   fmt.Sprintf("computed price %.2f KM is not positive", nextPrice),
			}, itemHook)
			continue
		}

		old := t.curPrice
		np := nextPrice
		if t.hasPrice && math.Abs(old-np) < 0.005 {
			summary.addItem(BulkItemResult{
				ListingID: t.id,
				Title:     t.title,
				Action:    "skip",
				Status:    "skipped",
				OldPrice:  &old,
				NewPrice:  &np,
				Message:   "price unchanged",
			}, itemHook)
			continue
		}

		if opts.DryRun {
			summary.addItem(BulkItemResult{
				ListingID: t.id,
				Title:     t.title,
				Action:    "update",
				Status:    "dry_run",
				OldPrice:  &old,
				NewPrice:  &np,
				Message:   fmt.Sprintf("would update price %.2f -> %.2f KM", old, np),
			}, itemHook)
			continue
		}

		_, err := wg.UpdateListing(ctx, t.id, domain.ListingWriteInput{Price: &np})
		if err != nil {
			summary.addItem(BulkItemResult{
				ListingID: t.id,
				Title:     t.title,
				Action:    "update",
				Status:    "failed",
				OldPrice:  &old,
				NewPrice:  &np,
				Error:     err.Error(),
			}, itemHook)
			if opts.StopOnError {
				break
			}
			continue
		}
		summary.addItem(BulkItemResult{
			ListingID: t.id,
			Title:     t.title,
			Action:    "update",
			Status:    "ok",
			OldPrice:  &old,
			NewPrice:  &np,
			Message:   fmt.Sprintf("updated price %.2f -> %.2f KM", old, np),
		}, itemHook)
	}

	return summary, nil
}

func refreshDryRunMessage(bumpedUnix int64, now time.Time) string {
	if bumpedUnix <= 0 {
		return "would refresh"
	}
	age := now.Sub(time.Unix(bumpedUnix, 0))
	if age < 0 {
		age = 0
	}
	hours := int(age.Hours())
	if hours >= 24 {
		return fmt.Sprintf("would refresh (last bumped %dd ago)", hours/24)
	}
	return fmt.Sprintf("would refresh (last bumped %dh ago)", hours)
}

func isQuotaOrCreditError(err error) bool {
	if err == nil {
		return false
	}
	var apiErr *port.APIError
	if errors.As(err, &apiErr) && apiErr.Status == 402 {
		return true
	}
	msg := strings.ToLower(err.Error())
	for _, kw := range []string{"quota", "refresh limit", "free limit", "credit", "kredit", "insufficient", "nedovoljno", "limit reached", "limit exceeded"} {
		if strings.Contains(msg, kw) {
			return true
		}
	}
	return false
}

// BulkLifecycleOptions configures BulkLifecycle (hide, unhide, finish, publish, delete).
type BulkLifecycleOptions struct {
	Action      string
	ListingIDs  []int
	DryRun      bool
	StopOnError bool
	OnItem      func(BulkItemResult)
	OnProgress  func(done, total int, item BulkItemResult)
}

// BulkLifecycle applies a lifecycle mutation across a list of listing IDs.
func BulkLifecycle(ctx context.Context, gateway port.PikGateway, opts BulkLifecycleOptions) (BulkSummary, error) {
	action := strings.ToLower(strings.TrimSpace(opts.Action))
	switch action {
	case "hide", "unhide", "finish", "publish", "delete":
	default:
		return newBulkSummary(action, opts.DryRun), fmt.Errorf("unsupported bulk lifecycle action %q", opts.Action)
	}

	summary := newBulkSummary(action, opts.DryRun)
	var wg port.PikWriteGateway
	if !opts.DryRun {
		var ok bool
		wg, ok = port.AsWriteGateway(gateway)
		if !ok {
			return summary, fmt.Errorf("gateway does not support listing mutations")
		}
	}

	ids := dedupePositiveIDs(opts.ListingIDs)
	itemHook := combineBulkHooks(opts.OnItem, opts.OnProgress, len(ids))
	for _, id := range ids {
		if opts.DryRun {
			summary.addItem(BulkItemResult{
				ListingID: id,
				Action:    action,
				Status:    "dry_run",
				Message:   "would " + action,
			}, itemHook)
			continue
		}

		if err := ctx.Err(); err != nil {
			summary.Cancelled = true
			break
		}

		var res domain.ListingMutationResult
		var err error
		switch action {
		case "hide":
			res, err = wg.HideListing(ctx, id)
		case "unhide":
			res, err = wg.UnhideListing(ctx, id)
		case "finish":
			res, err = wg.FinishListing(ctx, id)
		case "publish":
			res, err = wg.PublishListing(ctx, id)
		case "delete":
			res, err = wg.DeleteListing(ctx, id)
		}

		if err != nil {
			summary.addItem(BulkItemResult{
				ListingID: id,
				Action:    action,
				Status:    "failed",
				Error:     err.Error(),
			}, itemHook)
			if opts.StopOnError {
				break
			}
			continue
		}

		msg := strings.TrimSpace(res.Message)
		if msg == "" && res.Status != "" {
			msg = "status: " + res.Status
		}
		summary.addItem(BulkItemResult{
			ListingID: id,
			Action:    action,
			Status:    "ok",
			Warning:   res.Warning,
			Message:   msg,
		}, itemHook)
	}

	return summary, nil
}

// BulkDiscountOptions configures BulkDiscount.
type BulkDiscountOptions struct {
	ListingIDs  []int
	Percent     *float64
	FixedPrice  *float64
	Days        int
	DryRun      bool
	StopOnError bool
	OnItem      func(BulkItemResult)
	OnProgress  func(done, total int, item BulkItemResult)
}

// BulkDiscount applies a percentage-based or fixed-price discount across listing IDs.
func BulkDiscount(ctx context.Context, gateway port.PikGateway, opts BulkDiscountOptions) (BulkSummary, error) {
	summary := newBulkSummary("discount_set", opts.DryRun)
	if opts.Days != 3 && opts.Days != 7 && opts.Days != 30 {
		return summary, fmt.Errorf("invalid discount days %d (expected 3, 7, or 30)", opts.Days)
	}
	if opts.Percent == nil && opts.FixedPrice == nil {
		return summary, fmt.Errorf("either --percent or --price is required")
	}
	if opts.Percent != nil && opts.FixedPrice != nil {
		return summary, fmt.Errorf("pass either --percent or --price, not both")
	}
	if opts.Percent != nil && (*opts.Percent <= 0 || *opts.Percent >= 100) {
		return summary, fmt.Errorf("discount percent must be between 0 and 100 (exclusive), got %.2f", *opts.Percent)
	}
	if opts.FixedPrice != nil && *opts.FixedPrice <= 0 {
		return summary, fmt.Errorf("discount price must be greater than 0, got %.2f", *opts.FixedPrice)
	}

	var wg port.PikWriteGateway
	if !opts.DryRun {
		var ok bool
		wg, ok = port.AsWriteGateway(gateway)
		if !ok {
			return summary, fmt.Errorf("gateway does not support listing discounts")
		}
	}

	ids := dedupePositiveIDs(opts.ListingIDs)
	itemHook := combineBulkHooks(opts.OnItem, opts.OnProgress, len(ids))
	for _, id := range ids {
		if err := ctx.Err(); err != nil {
			summary.Cancelled = true
			break
		}

		var oldPrice *float64
		var newPrice float64
		var title string

		if opts.Percent != nil {
			detail, err := gateway.Listing(ctx, id)
			if err != nil {
				summary.addItem(BulkItemResult{
					ListingID: id,
					Action:    "discount_set",
					Status:    "failed",
					Error:     fmt.Sprintf("fetching listing: %v", err),
				}, itemHook)
				if opts.StopOnError {
					break
				}
				continue
			}
			title = detail.Title
			basePrice := detail.Price
			if detail.HasDiscount && detail.RegularPrice != nil && *detail.RegularPrice > 0 {
				basePrice = *detail.RegularPrice
			}
			if basePrice <= 0 {
				summary.addItem(BulkItemResult{
					ListingID: id,
					Title:     title,
					Action:    "discount_set",
					Status:    "failed",
					Error:     "listing has no positive price to discount",
				}, itemHook)
				if opts.StopOnError {
					break
				}
				continue
			}
			op := roundKM(basePrice)
			oldPrice = &op
			newPrice = roundKM(basePrice * (1.0 - *opts.Percent/100.0))
			if newPrice <= 0 || newPrice >= op {
				summary.addItem(BulkItemResult{
					ListingID: id,
					Title:     title,
					Action:    "discount_set",
					Status:    "failed",
					OldPrice:  oldPrice,
					Error:     fmt.Sprintf("computed discounted price %.2f KM is invalid for base price %.2f KM", newPrice, op),
				}, itemHook)
				if opts.StopOnError {
					break
				}
				continue
			}
		} else {
			newPrice = roundKM(*opts.FixedPrice)
		}

		req := domain.DiscountRequest{Price: newPrice, Days: opts.Days}
		if err := req.Validate(); err != nil {
			summary.addItem(BulkItemResult{
				ListingID: id,
				Title:     title,
				Action:    "discount_set",
				Status:    "failed",
				OldPrice:  oldPrice,
				Error:     err.Error(),
			}, itemHook)
			if opts.StopOnError {
				break
			}
			continue
		}

		np := newPrice
		if opts.DryRun {
			msg := fmt.Sprintf("would set discount to %.2f KM for %d days", np, opts.Days)
			if opts.Percent != nil {
				msg = fmt.Sprintf("would apply -%.1f%% (%.2f KM for %d days)", *opts.Percent, np, opts.Days)
			}
			summary.addItem(BulkItemResult{
				ListingID: id,
				Title:     title,
				Action:    "discount_set",
				Status:    "dry_run",
				OldPrice:  oldPrice,
				NewPrice:  &np,
				Message:   msg,
			}, itemHook)
			continue
		}

		res, err := wg.SetDiscount(ctx, id, req)
		if err != nil {
			summary.addItem(BulkItemResult{
				ListingID: id,
				Title:     title,
				Action:    "discount_set",
				Status:    "failed",
				OldPrice:  oldPrice,
				NewPrice:  &np,
				Error:     err.Error(),
			}, itemHook)
			if opts.StopOnError {
				break
			}
			continue
		}

		msg := strings.TrimSpace(res.Message)
		if msg == "" {
			msg = fmt.Sprintf("discount set to %.2f KM for %d days", np, opts.Days)
		}
		summary.addItem(BulkItemResult{
			ListingID: id,
			Title:     title,
			Action:    "discount_set",
			Status:    "ok",
			OldPrice:  oldPrice,
			NewPrice:  &np,
			Message:   msg,
		}, itemHook)
	}

	return summary, nil
}

// BulkUpdateRow describes one listing update in a batch file.
type BulkUpdateRow struct {
	ListingID int                      `json:"listing_id"`
	Input     domain.ListingWriteInput `json:"input"`
	AttrSpecs []string                 `json:"attrs,omitempty"`
}

// BulkUpdateOptions configures BulkUpdate.
type BulkUpdateOptions struct {
	Rows         []BulkUpdateRow
	DryRun       bool
	AllowPublish bool
	StopOnError  bool
	OnItem       func(BulkItemResult)
}

// BulkUpdate applies per-listing field updates from a batch file, guarding
// against PIK's DRAFT auto-publish trap unless AllowPublish is set.
func BulkUpdate(ctx context.Context, gateway port.PikGateway, opts BulkUpdateOptions) (BulkSummary, error) {
	summary := newBulkSummary("update", opts.DryRun)
	var wg port.PikWriteGateway
	if !opts.DryRun {
		var ok bool
		wg, ok = port.AsWriteGateway(gateway)
		if !ok {
			return summary, fmt.Errorf("gateway does not support listing updates")
		}
	}

	attrCache := map[int]domain.AttributeSet{}

	for _, row := range opts.Rows {
		if err := ctx.Err(); err != nil {
			summary.Cancelled = true
			break
		}

		if row.ListingID <= 0 {
			summary.addItem(BulkItemResult{
				Action: "update",
				Status: "failed",
				Error:  "invalid or missing listing_id",
			}, opts.OnItem)
			if opts.StopOnError {
				break
			}
			continue
		}

		in := row.Input
		if len(row.AttrSpecs) > 0 {
			catID := 0
			if in.CategoryID != nil {
				catID = *in.CategoryID
			}
			resolved, err := resolveBulkAttrs(ctx, gateway, attrCache, catID, row.AttrSpecs)
			if err != nil {
				summary.addItem(BulkItemResult{
					ListingID: row.ListingID,
					Action:    "update",
					Status:    "failed",
					Error:     err.Error(),
				}, opts.OnItem)
				if opts.StopOnError {
					break
				}
				continue
			}
			in.Attributes = append(in.Attributes, resolved...)
		}

		if err := in.ValidateUpdate(); err != nil {
			summary.addItem(BulkItemResult{
				ListingID: row.ListingID,
				Action:    "update",
				Status:    "failed",
				Error:     err.Error(),
			}, opts.OnItem)
			if opts.StopOnError {
				break
			}
			continue
		}

		var oldPrice *float64
		var title string
		var warning string
		isDraft := false

		if detail, err := gateway.Listing(ctx, row.ListingID); err == nil {
			title = detail.Title
			if detail.Price > 0 {
				p := roundKM(detail.Price)
				oldPrice = &p
			}
			if isDraftOrInactiveStatus(detail.Status) {
				isDraft = true
				warning = domain.DraftAutoPublishWarning
			}
		}

		if isDraft && !opts.DryRun && !opts.AllowPublish {
			summary.addItem(BulkItemResult{
				ListingID: row.ListingID,
				Title:     title,
				Action:    "update",
				Status:    "failed",
				OldPrice:  oldPrice,
				NewPrice:  in.Price,
				Warning:   warning,
				Error:     "target listing is DRAFT/inactive and PUT would auto-publish it (re-run with --allow-publish)",
			}, opts.OnItem)
			if opts.StopOnError {
				break
			}
			continue
		}

		if opts.DryRun {
			msg := "would update"
			if isDraft {
				msg = "would update (WARNING: DRAFT listing will auto-publish)"
			}
			summary.addItem(BulkItemResult{
				ListingID: row.ListingID,
				Title:     title,
				Action:    "update",
				Status:    "dry_run",
				OldPrice:  oldPrice,
				NewPrice:  in.Price,
				Warning:   warning,
				Message:   msg,
			}, opts.OnItem)
			continue
		}

		res, err := wg.UpdateListing(ctx, row.ListingID, in)
		if err != nil {
			summary.addItem(BulkItemResult{
				ListingID: row.ListingID,
				Title:     title,
				Action:    "update",
				Status:    "failed",
				OldPrice:  oldPrice,
				NewPrice:  in.Price,
				Warning:   warning,
				Error:     err.Error(),
			}, opts.OnItem)
			if opts.StopOnError {
				break
			}
			continue
		}

		if warning == "" && res.Warning != "" {
			warning = res.Warning
		}
		msg := strings.TrimSpace(res.Message)
		if msg == "" {
			msg = "updated"
		}
		summary.addItem(BulkItemResult{
			ListingID: row.ListingID,
			Title:     title,
			Action:    "update",
			Status:    "ok",
			OldPrice:  oldPrice,
			NewPrice:  in.Price,
			Warning:   warning,
			Message:   msg,
		}, opts.OnItem)
	}

	return summary, nil
}

// CatalogRow represents one product row in a CSV/JSON/JSONL catalog sheet for
// SKU-based synchronization.
type CatalogRow struct {
	SKU              string                         `json:"sku"`
	Title            string                         `json:"title,omitempty"`
	CategoryID       *int                           `json:"category_id,omitempty"`
	BrandID          *int                           `json:"brand_id,omitempty"`
	ModelID          *int                           `json:"model_id,omitempty"`
	Price            *float64                       `json:"price,omitempty"`
	Quantity         *int                           `json:"quantity,omitempty"`
	State            string                         `json:"state,omitempty"`
	ListingType      string                         `json:"listing_type,omitempty"`
	CityID           *int                           `json:"city_id,omitempty"`
	CantonID         *int                           `json:"canton_id,omitempty"`
	CountryID        *int                           `json:"country_id,omitempty"`
	Address          string                         `json:"address,omitempty"`
	Description      string                         `json:"description,omitempty"`
	ShortDescription string                         `json:"short_description,omitempty"`
	Shipping         string                         `json:"shipping,omitempty"`
	FreeDelivery     *bool                          `json:"free_delivery,omitempty"`
	Attrs            []string                       `json:"attrs,omitempty"`
	Attributes       []domain.ListingAttributeInput `json:"attributes,omitempty"`
	Images           []string                       `json:"images,omitempty"`
}

// SyncCatalogOptions configures SyncCatalog.
type SyncCatalogOptions struct {
	Rows          []CatalogRow
	Publish       bool
	AllowPublish  bool
	FinishMissing bool
	DryRun        bool
	StopOnError   bool
	OnItem        func(BulkItemResult)
	OnProgress    func(done, total int, item BulkItemResult)
}

type existingSKUListing struct {
	Detail     domain.ListingDetail
	IsInactive bool
}

// SyncCatalog reconciles catalog rows against the authenticated seller's active
// and inactive listings matched by normalized SkuNumber.
func SyncCatalog(ctx context.Context, gateway port.PikGateway, opts SyncCatalogOptions) (BulkSummary, error) {
	summary := newBulkSummary("sync", opts.DryRun)
	ag, ok := port.AsAccountGateway(gateway)
	if !ok {
		return summary, fmt.Errorf("gateway does not support seller account queries")
	}
	var wg port.PikWriteGateway
	if !opts.DryRun {
		var okW bool
		wg, okW = port.AsWriteGateway(gateway)
		if !okW {
			return summary, fmt.Errorf("gateway does not support listing mutations")
		}
	}

	// Load active + inactive listings and index by normalized SKU.
	skuIndex := map[string][]existingSKUListing{}
	seenIDs := map[int]bool{}

	for _, st := range []domain.ListingState{domain.ListingStateActive, domain.ListingStateInactive} {
		ads, err := fetchAllMyListings(ctx, ag, st)
		if err != nil {
			return summary, fmt.Errorf("fetching %s listings: %w", st, err)
		}
		for _, ad := range ads {
			if seenIDs[ad.ID] {
				continue
			}
			seenIDs[ad.ID] = true
			detail, err := gateway.Listing(ctx, ad.ID)
			if err != nil {
				return summary, fmt.Errorf("fetching detail for listing %d: %w", ad.ID, err)
			}
			norm := normalizeSKU(detail.SkuNumber)
			if norm == "" {
				continue
			}
			isInactive := st == domain.ListingStateInactive || isDraftOrInactiveStatus(detail.Status)
			skuIndex[norm] = append(skuIndex[norm], existingSKUListing{
				Detail:     detail,
				IsInactive: isInactive,
			})
		}
	}

	var missingToFinish []existingSKUListing
	if opts.FinishMissing {
		inputSKUs := make(map[string]bool, len(opts.Rows))
		for _, row := range opts.Rows {
			if norm := normalizeSKU(row.SKU); norm != "" {
				inputSKUs[norm] = true
			}
		}
		for norm, matches := range skuIndex {
			if inputSKUs[norm] {
				continue
			}
			for _, m := range matches {
				if !m.IsInactive {
					missingToFinish = append(missingToFinish, m)
				}
			}
		}
		sort.Slice(missingToFinish, func(i, j int) bool {
			return missingToFinish[i].Detail.ID < missingToFinish[j].Detail.ID
		})
	}
	itemHook := combineBulkHooks(opts.OnItem, opts.OnProgress, len(opts.Rows)+len(missingToFinish))

	attrCache := map[int]domain.AttributeSet{}
	seenInputSKU := map[string]bool{}
	stoppedOnError := false

	for _, row := range opts.Rows {
		if err := ctx.Err(); err != nil {
			summary.Cancelled = true
			break
		}

		normSKU := normalizeSKU(row.SKU)
		if normSKU == "" {
			summary.addItem(BulkItemResult{
				Title:  row.Title,
				Action: "error",
				Status: "failed",
				Error:  "missing sku",
			}, itemHook)
			if opts.StopOnError {
				stoppedOnError = true
				break
			}
			continue
		}

		if seenInputSKU[normSKU] {
			summary.addItem(BulkItemResult{
				SKU:    row.SKU,
				Title:  row.Title,
				Action: "error",
				Status: "failed",
				Error:  fmt.Sprintf("duplicate SKU %q in catalog input", row.SKU),
			}, itemHook)
			if opts.StopOnError {
				stoppedOnError = true
				break
			}
			continue
		}
		seenInputSKU[normSKU] = true

		matches := skuIndex[normSKU]
		if len(matches) > 1 {
			ids := make([]string, 0, len(matches))
			for _, m := range matches {
				ids = append(ids, strconv.Itoa(m.Detail.ID))
			}
			summary.addItem(BulkItemResult{
				SKU:    row.SKU,
				Title:  row.Title,
				Action: "error",
				Status: "failed",
				Error:  fmt.Sprintf("ambiguous SKU %q matches multiple listings (%s)", row.SKU, strings.Join(ids, ", ")),
			}, itemHook)
			if opts.StopOnError {
				stoppedOnError = true
				break
			}
			continue
		}

		// Case 1: No existing listing -> CREATE.
		if len(matches) == 0 {
			in, err := catalogRowToCreateInput(ctx, gateway, attrCache, row)
			if err != nil {
				summary.addItem(BulkItemResult{
					SKU:    row.SKU,
					Title:  row.Title,
					Action: "create",
					Status: "failed",
					Error:  err.Error(),
				}, itemHook)
				if opts.StopOnError {
					stoppedOnError = true
					break
				}
				continue
			}

			if opts.DryRun {
				msg := "would create draft"
				if len(row.Images) > 0 && opts.Publish {
					msg = fmt.Sprintf("would create, upload %d image(s), and publish", len(row.Images))
				} else if opts.Publish {
					msg = "would create and publish"
				} else if len(row.Images) > 0 {
					msg = fmt.Sprintf("would create draft and upload %d image(s)", len(row.Images))
				}
				summary.addItem(BulkItemResult{
					SKU:      row.SKU,
					Title:    row.Title,
					Action:   "create",
					Status:   "dry_run",
					NewPrice: row.Price,
					Message:  msg,
				}, itemHook)
				continue
			}

			res, err := wg.CreateListing(ctx, in)
			if err != nil {
				summary.addItem(BulkItemResult{
					SKU:      row.SKU,
					Title:    row.Title,
					Action:   "create",
					Status:   "failed",
					NewPrice: row.Price,
					Error:    err.Error(),
				}, itemHook)
				if opts.StopOnError {
					stoppedOnError = true
					break
				}
				continue
			}

			var notes []string
			notes = append(notes, "created")
			if len(row.Images) > 0 && res.ID > 0 {
				if _, imgErr := wg.UploadListingImages(ctx, res.ID, row.Images); imgErr != nil {
					summary.addItem(BulkItemResult{
						ListingID: res.ID,
						SKU:       row.SKU,
						Title:     row.Title,
						Action:    "create",
						Status:    "failed",
						NewPrice:  row.Price,
						Error:     fmt.Sprintf("created #%d but image upload failed: %v", res.ID, imgErr),
					}, itemHook)
					if opts.StopOnError {
						stoppedOnError = true
						break
					}
					continue
				}
				notes = append(notes, fmt.Sprintf("uploaded %d image(s)", len(row.Images)))
			}
			if opts.Publish && res.ID > 0 {
				if _, pubErr := wg.PublishListing(ctx, res.ID); pubErr != nil {
					summary.addItem(BulkItemResult{
						ListingID: res.ID,
						SKU:       row.SKU,
						Title:     row.Title,
						Action:    "create",
						Status:    "failed",
						NewPrice:  row.Price,
						Error:     fmt.Sprintf("created #%d but publish failed: %v", res.ID, pubErr),
					}, itemHook)
					if opts.StopOnError {
						stoppedOnError = true
						break
					}
					continue
				}
				notes = append(notes, "published")
			}

			summary.addItem(BulkItemResult{
				ListingID: res.ID,
				SKU:       row.SKU,
				Title:     row.Title,
				Action:    "create",
				Status:    "ok",
				NewPrice:  row.Price,
				Message:   strings.Join(notes, ", "),
			}, itemHook)
			continue
		}

		// Case 2: Single existing listing -> DIFF & UPDATE or SKIP.
		existing := matches[0]
		diffInput, changedFields, oldPrice, newPrice := diffCatalogRow(row, existing.Detail)
		if len(changedFields) == 0 {
			summary.addItem(BulkItemResult{
				ListingID: existing.Detail.ID,
				SKU:       row.SKU,
				Title:     existing.Detail.Title,
				Action:    "skip",
				Status:    "skipped",
				Message:   "no changes",
			}, itemHook)
			continue
		}

		if err := diffInput.ValidateUpdate(); err != nil {
			summary.addItem(BulkItemResult{
				ListingID: existing.Detail.ID,
				SKU:       row.SKU,
				Title:     existing.Detail.Title,
				Action:    "update",
				Status:    "failed",
				OldPrice:  oldPrice,
				NewPrice:  newPrice,
				Error:     err.Error(),
			}, itemHook)
			if opts.StopOnError {
				stoppedOnError = true
				break
			}
			continue
		}

		var warning string
		if existing.IsInactive {
			warning = domain.DraftAutoPublishWarning
		}

		if existing.IsInactive && !opts.DryRun && !opts.AllowPublish && !opts.Publish {
			summary.addItem(BulkItemResult{
				ListingID: existing.Detail.ID,
				SKU:       row.SKU,
				Title:     existing.Detail.Title,
				Action:    "update",
				Status:    "failed",
				OldPrice:  oldPrice,
				NewPrice:  newPrice,
				Warning:   warning,
				Error:     "matched listing is DRAFT/inactive and PUT would auto-publish it (re-run with --allow-publish)",
			}, itemHook)
			if opts.StopOnError {
				stoppedOnError = true
				break
			}
			continue
		}

		if opts.DryRun {
			msg := "changed: " + strings.Join(changedFields, ", ")
			if existing.IsInactive {
				msg += " (WARNING: DRAFT/inactive will auto-publish)"
			}
			summary.addItem(BulkItemResult{
				ListingID: existing.Detail.ID,
				SKU:       row.SKU,
				Title:     existing.Detail.Title,
				Action:    "update",
				Status:    "dry_run",
				OldPrice:  oldPrice,
				NewPrice:  newPrice,
				Warning:   warning,
				Message:   msg,
			}, itemHook)
			continue
		}

		res, err := wg.UpdateListing(ctx, existing.Detail.ID, diffInput)
		if err != nil {
			summary.addItem(BulkItemResult{
				ListingID: existing.Detail.ID,
				SKU:       row.SKU,
				Title:     existing.Detail.Title,
				Action:    "update",
				Status:    "failed",
				OldPrice:  oldPrice,
				NewPrice:  newPrice,
				Warning:   warning,
				Error:     err.Error(),
			}, itemHook)
			if opts.StopOnError {
				stoppedOnError = true
				break
			}
			continue
		}
		if warning == "" && res.Warning != "" {
			warning = res.Warning
		}
		summary.addItem(BulkItemResult{
			ListingID: existing.Detail.ID,
			SKU:       row.SKU,
			Title:     existing.Detail.Title,
			Action:    "update",
			Status:    "ok",
			OldPrice:  oldPrice,
			NewPrice:  newPrice,
			Warning:   warning,
			Message:   "updated: " + strings.Join(changedFields, ", "),
		}, itemHook)
	}

	// Case 3: Active SKU-bearing listings absent from the catalog -> FINISH (when FinishMissing=true).
	if opts.FinishMissing && !summary.Cancelled && !stoppedOnError {
		for _, m := range missingToFinish {
			if err := ctx.Err(); err != nil {
				summary.Cancelled = true
				break
			}
			if opts.DryRun {
				summary.addItem(BulkItemResult{
					ListingID: m.Detail.ID,
					SKU:       m.Detail.SkuNumber,
					Title:     m.Detail.Title,
					Action:    "finish",
					Status:    "dry_run",
					Message:   "would finish (missing from catalog)",
				}, itemHook)
				continue
			}
			if _, err := wg.FinishListing(ctx, m.Detail.ID); err != nil {
				summary.addItem(BulkItemResult{
					ListingID: m.Detail.ID,
					SKU:       m.Detail.SkuNumber,
					Title:     m.Detail.Title,
					Action:    "finish",
					Status:    "failed",
					Error:     err.Error(),
				}, itemHook)
				if opts.StopOnError {
					break
				}
				continue
			}
			summary.addItem(BulkItemResult{
				ListingID: m.Detail.ID,
				SKU:       m.Detail.SkuNumber,
				Title:     m.Detail.Title,
				Action:    "finish",
				Status:    "ok",
				Message:   "finished (missing from catalog)",
			}, itemHook)
		}
	}

	return summary, nil
}

func catalogRowToCreateInput(
	ctx context.Context,
	gateway port.PikGateway,
	attrCache map[int]domain.AttributeSet,
	row CatalogRow,
) (domain.ListingWriteInput, error) {
	in := domain.ListingWriteInput{
		Title:            strings.TrimSpace(row.Title),
		Description:      strings.TrimSpace(row.Description),
		ShortDescription: strings.TrimSpace(row.ShortDescription),
		CategoryID:       row.CategoryID,
		BrandID:          row.BrandID,
		ModelID:          row.ModelID,
		Price:            row.Price,
		ListingType:      strings.TrimSpace(row.ListingType),
		State:            strings.TrimSpace(row.State),
		CityID:           row.CityID,
		CantonID:         row.CantonID,
		CountryID:        row.CountryID,
		Address:          strings.TrimSpace(row.Address),
		Quantity:         row.Quantity,
		SkuNumber:        strings.TrimSpace(row.SKU),
		Shipping:         strings.TrimSpace(row.Shipping),
		FreeDelivery:     row.FreeDelivery,
		Attributes:       append([]domain.ListingAttributeInput(nil), row.Attributes...),
	}
	if len(row.Attrs) > 0 {
		catID := 0
		if in.CategoryID != nil {
			catID = *in.CategoryID
		}
		resolved, err := resolveBulkAttrs(ctx, gateway, attrCache, catID, row.Attrs)
		if err != nil {
			return domain.ListingWriteInput{}, err
		}
		in.Attributes = append(in.Attributes, resolved...)
	}
	if err := in.ValidateCreate(); err != nil {
		return domain.ListingWriteInput{}, err
	}
	return in, nil
}

func diffCatalogRow(row CatalogRow, existing domain.ListingDetail) (domain.ListingWriteInput, []string, *float64, *float64) {
	var in domain.ListingWriteInput
	var changed []string
	var oldPrice, newPrice *float64

	if t := strings.TrimSpace(row.Title); t != "" && t != strings.TrimSpace(existing.Title) {
		in.Title = t
		changed = append(changed, "title")
	}
	if row.Price != nil && math.Abs(*row.Price-existing.Price) > 0.005 {
		p := roundKM(*row.Price)
		in.Price = &p
		op := roundKM(existing.Price)
		oldPrice = &op
		newPrice = &p
		changed = append(changed, "price")
	}
	if row.Quantity != nil && *row.Quantity != existing.Quantity {
		q := *row.Quantity
		in.Quantity = &q
		changed = append(changed, "quantity")
	}
	if d := strings.TrimSpace(row.Description); d != "" && d != strings.TrimSpace(existing.DescriptionText()) {
		in.Description = d
		changed = append(changed, "description")
	}
	if sd := strings.TrimSpace(row.ShortDescription); sd != "" && sd != strings.TrimSpace(existing.ShortDescription) {
		in.ShortDescription = sd
		changed = append(changed, "short_description")
	}
	if st := strings.TrimSpace(row.State); st != "" && !strings.EqualFold(st, strings.TrimSpace(existing.State)) {
		in.State = st
		changed = append(changed, "state")
	}
	if sh := strings.TrimSpace(row.Shipping); sh != "" && sh != strings.TrimSpace(existing.Shipping) {
		in.Shipping = sh
		changed = append(changed, "shipping")
	}
	if row.FreeDelivery != nil && *row.FreeDelivery != existing.FreeDelivery {
		fd := *row.FreeDelivery
		in.FreeDelivery = &fd
		changed = append(changed, "free_delivery")
	}

	return in, changed, oldPrice, newPrice
}

func resolveBulkAttrs(
	ctx context.Context,
	gateway port.PikGateway,
	cache map[int]domain.AttributeSet,
	catID int,
	specs []string,
) ([]domain.ListingAttributeInput, error) {
	if len(domain.SplitAttributeSpecs(specs)) == 0 {
		return nil, nil
	}
	if catID > 0 {
		set, ok := cache[catID]
		if !ok {
			attrs, err := gateway.CategoryAttributes(ctx, catID)
			if err != nil {
				return nil, fmt.Errorf("loading attributes of category %d: %w", catID, err)
			}
			set = domain.AttributeSetFor(catID, attrs)
			cache[catID] = set
		}
		return domain.ResolveWriteAttributes(set, specs)
	}
	return domain.ParseNumericWriteAttributes(specs)
}

func fetchAllMyListings(ctx context.Context, ag port.PikAccountGateway, state domain.ListingState) ([]domain.Ad, error) {
	const maxPages = 500
	var out []domain.Ad
	seen := map[int]bool{}

	for page := 1; page <= maxPages; page++ {
		if err := ctx.Err(); err != nil {
			return out, err
		}
		res, err := ag.MyListings(ctx, state, page)
		if err != nil {
			return nil, err
		}
		for _, ad := range res.Ads {
			if seen[ad.ID] {
				continue
			}
			seen[ad.ID] = true
			out = append(out, ad)
		}
		if len(res.Ads) == 0 || res.Meta.LastPage <= 0 || page >= res.Meta.LastPage {
			break
		}
	}
	return out, nil
}

func normalizeSKU(s string) string {
	return strings.ToUpper(strings.TrimSpace(s))
}

func isDraftOrInactiveStatus(status string) bool {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "draft", "inactive", "neaktivan", "nacrt":
		return true
	default:
		return false
	}
}

func dedupePositiveIDs(ids []int) []int {
	seen := make(map[int]bool, len(ids))
	out := make([]int, 0, len(ids))
	for _, id := range ids {
		if id <= 0 || seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, id)
	}
	return out
}

func roundKM(v float64) float64 {
	return math.Round(v*100) / 100
}

// ParseListingIDsReader parses one listing ID or PIK article URL per line,
// ignoring blank lines and '#' comments.
func ParseListingIDsReader(r io.Reader) ([]int, error) {
	sc := bufio.NewScanner(r)
	var ids []int
	seen := map[int]bool{}
	lineNo := 0
	for sc.Scan() {
		lineNo++
		line := strings.TrimSpace(sc.Text())
		line = strings.TrimPrefix(line, "\uFEFF")
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if idx := strings.Index(line, "#"); idx >= 0 {
			line = strings.TrimSpace(line[:idx])
		}
		line = strings.TrimRight(line, ",;")
		if line == "" {
			continue
		}
		id, err := domain.ParseListingID(line)
		if err != nil {
			return nil, fmt.Errorf("line %d: %w", lineNo, err)
		}
		if !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	return ids, nil
}

// ParseBulkUpdateFile reads a CSV, JSON, or JSONL batch update file.
func ParseBulkUpdateFile(path string) ([]BulkUpdateRow, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("reading batch file %s: %w", path, err)
	}
	ext := strings.ToLower(strings.TrimPrefix(filepath.Ext(path), "."))
	return ParseBulkUpdateReader(bytes.NewReader(raw), ext)
}

// ParseBulkUpdateReader parses CSV, JSON array, or JSONL batch update rows.
func ParseBulkUpdateReader(r io.Reader, format string) ([]BulkUpdateRow, error) {
	raw, err := io.ReadAll(r)
	if err != nil {
		return nil, err
	}
	raw = bytes.TrimPrefix(raw, []byte("\xef\xbb\xbf"))
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return nil, nil
	}

	fmtNorm := strings.ToLower(strings.TrimSpace(format))
	if fmtNorm == "" {
		if trimmed[0] == '[' || trimmed[0] == '{' {
			fmtNorm = "json"
		} else {
			fmtNorm = "csv"
		}
	}

	switch fmtNorm {
	case "csv":
		return parseBulkUpdateCSV(bytes.NewReader(trimmed))
	case "json", "jsonl", "ndjson":
		return parseBulkUpdateJSON(trimmed)
	default:
		return nil, fmt.Errorf("unsupported batch format %q (expected csv, json, or jsonl)", format)
	}
}

func parseBulkUpdateCSV(r io.Reader) ([]BulkUpdateRow, error) {
	cr := csv.NewReader(r)
	cr.FieldsPerRecord = -1
	cr.TrimLeadingSpace = true

	records, err := cr.ReadAll()
	if err != nil {
		return nil, fmt.Errorf("parsing batch CSV: %w", err)
	}
	if len(records) < 2 {
		return nil, nil
	}
	headers := normalizeCSVHeaders(records[0])
	rows := make([]BulkUpdateRow, 0, len(records)-1)

	for rowIdx, rec := range records[1:] {
		if isBlankCSVRow(rec) {
			continue
		}
		var row BulkUpdateRow
		for i, h := range headers {
			if i >= len(rec) {
				continue
			}
			val := strings.TrimSpace(rec[i])
			if val == "" {
				continue
			}
			switch h {
			case "id", "listing_id":
				id, err := domain.ParseListingID(val)
				if err != nil {
					return nil, fmt.Errorf("csv row %d: invalid %s %q: %w", rowIdx+2, h, val, err)
				}
				row.ListingID = id
			default:
				if err := applyCSVFieldToWriteInput(&row.Input, &row.AttrSpecs, nil, h, val); err != nil {
					return nil, fmt.Errorf("csv row %d: %w", rowIdx+2, err)
				}
			}
		}
		rows = append(rows, row)
	}
	return rows, nil
}

func parseBulkUpdateJSON(raw []byte) ([]BulkUpdateRow, error) {
	var objs []map[string]json.RawMessage
	if raw[0] == '[' {
		if err := json.Unmarshal(raw, &objs); err != nil {
			return nil, fmt.Errorf("parsing batch JSON array: %w", err)
		}
	} else {
		sc := bufio.NewScanner(bytes.NewReader(raw))
		sc.Buffer(make([]byte, 64*1024), 4*1024*1024)
		lineNo := 0
		for sc.Scan() {
			lineNo++
			line := bytes.TrimSpace(sc.Bytes())
			if len(line) == 0 {
				continue
			}
			var obj map[string]json.RawMessage
			if err := json.Unmarshal(line, &obj); err != nil {
				return nil, fmt.Errorf("parsing batch JSONL line %d: %w", lineNo, err)
			}
			objs = append(objs, obj)
		}
		if err := sc.Err(); err != nil {
			return nil, err
		}
	}

	rows := make([]BulkUpdateRow, 0, len(objs))
	for i, obj := range objs {
		blob, err := json.Marshal(obj)
		if err != nil {
			return nil, err
		}
		var in domain.ListingWriteInput
		if err := json.Unmarshal(blob, &in); err != nil {
			return nil, fmt.Errorf("batch item %d: %w", i+1, err)
		}
		// Accept "sku" alias in JSON.
		if in.SkuNumber == "" {
			if rawSKU, ok := obj["sku"]; ok {
				var s string
				if json.Unmarshal(rawSKU, &s) == nil {
					in.SkuNumber = s
				}
			}
		}
		// Extract listing_id or id.
		var id int
		if rawID, ok := obj["listing_id"]; ok {
			id, err = parseJSONListingID(rawID)
			if err != nil {
				return nil, fmt.Errorf("batch item %d: invalid listing_id: %w", i+1, err)
			}
		} else if rawID, ok := obj["id"]; ok {
			id, err = parseJSONListingID(rawID)
			if err != nil {
				return nil, fmt.Errorf("batch item %d: invalid id: %w", i+1, err)
			}
		}
		// Optional "attrs" array or string.
		var attrSpecs []string
		if rawAttrs, ok := obj["attrs"]; ok {
			attrSpecs = parseJSONStringSlice(rawAttrs)
		}
		rows = append(rows, BulkUpdateRow{
			ListingID: id,
			Input:     in,
			AttrSpecs: attrSpecs,
		})
	}
	return rows, nil
}

// ParseCatalogFile reads a CSV, JSON, or JSONL catalog file for SyncCatalog.
func ParseCatalogFile(path string) ([]CatalogRow, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("reading catalog file %s: %w", path, err)
	}
	ext := strings.ToLower(strings.TrimPrefix(filepath.Ext(path), "."))
	return ParseCatalogReader(bytes.NewReader(raw), ext)
}

// ParseCatalogReader parses CSV, JSON array, or JSONL catalog rows.
func ParseCatalogReader(r io.Reader, format string) ([]CatalogRow, error) {
	raw, err := io.ReadAll(r)
	if err != nil {
		return nil, err
	}
	raw = bytes.TrimPrefix(raw, []byte("\xef\xbb\xbf"))
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return nil, nil
	}

	fmtNorm := strings.ToLower(strings.TrimSpace(format))
	if fmtNorm == "" {
		if trimmed[0] == '[' || trimmed[0] == '{' {
			fmtNorm = "json"
		} else {
			fmtNorm = "csv"
		}
	}

	switch fmtNorm {
	case "csv":
		return parseCatalogCSV(bytes.NewReader(trimmed))
	case "json", "jsonl", "ndjson":
		return parseCatalogJSON(trimmed)
	default:
		return nil, fmt.Errorf("unsupported catalog format %q (expected csv, json, or jsonl)", format)
	}
}

func parseCatalogCSV(r io.Reader) ([]CatalogRow, error) {
	cr := csv.NewReader(r)
	cr.FieldsPerRecord = -1
	cr.TrimLeadingSpace = true

	records, err := cr.ReadAll()
	if err != nil {
		return nil, fmt.Errorf("parsing catalog CSV: %w", err)
	}
	if len(records) < 2 {
		return nil, nil
	}
	headers := normalizeCSVHeaders(records[0])
	rows := make([]CatalogRow, 0, len(records)-1)

	for rowIdx, rec := range records[1:] {
		if isBlankCSVRow(rec) {
			continue
		}
		var in domain.ListingWriteInput
		var attrs []string
		var images []string
		for i, h := range headers {
			if i >= len(rec) {
				continue
			}
			val := strings.TrimSpace(rec[i])
			if val == "" {
				continue
			}
			if err := applyCSVFieldToWriteInput(&in, &attrs, &images, h, val); err != nil {
				return nil, fmt.Errorf("csv row %d: %w", rowIdx+2, err)
			}
		}
		rows = append(rows, CatalogRow{
			SKU:              in.SkuNumber,
			Title:            in.Title,
			CategoryID:       in.CategoryID,
			BrandID:          in.BrandID,
			ModelID:          in.ModelID,
			Price:            in.Price,
			Quantity:         in.Quantity,
			State:            in.State,
			ListingType:      in.ListingType,
			CityID:           in.CityID,
			CantonID:         in.CantonID,
			CountryID:        in.CountryID,
			Address:          in.Address,
			Description:      in.Description,
			ShortDescription: in.ShortDescription,
			Shipping:         in.Shipping,
			FreeDelivery:     in.FreeDelivery,
			Attrs:            attrs,
			Images:           images,
		})
	}
	return rows, nil
}

func parseCatalogJSON(raw []byte) ([]CatalogRow, error) {
	var objs []map[string]json.RawMessage
	if raw[0] == '[' {
		if err := json.Unmarshal(raw, &objs); err != nil {
			return nil, fmt.Errorf("parsing catalog JSON array: %w", err)
		}
	} else {
		sc := bufio.NewScanner(bytes.NewReader(raw))
		sc.Buffer(make([]byte, 64*1024), 4*1024*1024)
		lineNo := 0
		for sc.Scan() {
			lineNo++
			line := bytes.TrimSpace(sc.Bytes())
			if len(line) == 0 {
				continue
			}
			var obj map[string]json.RawMessage
			if err := json.Unmarshal(line, &obj); err != nil {
				return nil, fmt.Errorf("parsing catalog JSONL line %d: %w", lineNo, err)
			}
			objs = append(objs, obj)
		}
		if err := sc.Err(); err != nil {
			return nil, err
		}
	}

	rows := make([]CatalogRow, 0, len(objs))
	for i, obj := range objs {
		blob, err := json.Marshal(obj)
		if err != nil {
			return nil, err
		}
		var row CatalogRow
		if err := json.Unmarshal(blob, &row); err != nil {
			return nil, fmt.Errorf("catalog item %d: %w", i+1, err)
		}
		if row.SKU == "" {
			if rawSKU, ok := obj["sku_number"]; ok {
				var s string
				if json.Unmarshal(rawSKU, &s) == nil {
					row.SKU = s
				}
			}
		}
		if len(row.Attrs) == 0 {
			if rawAttrs, ok := obj["attrs"]; ok {
				row.Attrs = parseJSONStringSlice(rawAttrs)
			}
		}
		if len(row.Images) == 0 {
			if rawImgs, ok := obj["images"]; ok {
				row.Images = parseJSONStringSlice(rawImgs)
			}
		}
		rows = append(rows, row)
	}
	return rows, nil
}

func normalizeCSVHeaders(raw []string) []string {
	out := make([]string, len(raw))
	for i, h := range raw {
		h = strings.TrimPrefix(h, "\uFEFF")
		h = strings.ToLower(strings.TrimSpace(h))
		h = strings.ReplaceAll(h, "-", "_")
		h = strings.ReplaceAll(h, " ", "_")
		out[i] = h
	}
	return out
}

func isBlankCSVRow(rec []string) bool {
	for _, c := range rec {
		if strings.TrimSpace(c) != "" {
			return false
		}
	}
	return true
}

func applyCSVFieldToWriteInput(in *domain.ListingWriteInput, attrs *[]string, images *[]string, key, val string) error {
	switch key {
	case "sku", "sku_number":
		in.SkuNumber = val
	case "title":
		in.Title = val
	case "description", "desc":
		in.Description = val
	case "short_description", "short_desc":
		in.ShortDescription = val
	case "category_id", "category":
		n, err := strconv.Atoi(val)
		if err != nil {
			return fmt.Errorf("invalid %s %q", key, val)
		}
		in.CategoryID = &n
	case "brand_id", "brand":
		n, err := strconv.Atoi(val)
		if err != nil {
			return fmt.Errorf("invalid %s %q", key, val)
		}
		in.BrandID = &n
	case "model_id", "model":
		n, err := strconv.Atoi(val)
		if err != nil {
			return fmt.Errorf("invalid %s %q", key, val)
		}
		in.ModelID = &n
	case "price":
		f, err := strconv.ParseFloat(strings.ReplaceAll(val, ",", "."), 64)
		if err != nil {
			return fmt.Errorf("invalid price %q", val)
		}
		in.Price = &f
	case "price_by_agreement":
		b, err := parseCSVBool(val)
		if err != nil {
			return fmt.Errorf("invalid price_by_agreement %q", val)
		}
		in.PriceByAgreement = &b
	case "show_price":
		b, err := parseCSVBool(val)
		if err != nil {
			return fmt.Errorf("invalid show_price %q", val)
		}
		in.ShowPrice = &b
	case "listing_type":
		in.ListingType = val
	case "state":
		in.State = val
	case "city_id", "city":
		n, err := strconv.Atoi(val)
		if err != nil {
			return fmt.Errorf("invalid %s %q", key, val)
		}
		in.CityID = &n
	case "canton_id", "canton":
		n, err := strconv.Atoi(val)
		if err != nil {
			return fmt.Errorf("invalid %s %q", key, val)
		}
		in.CantonID = &n
	case "country_id", "country":
		n, err := strconv.Atoi(val)
		if err != nil {
			return fmt.Errorf("invalid %s %q", key, val)
		}
		in.CountryID = &n
	case "address":
		in.Address = val
	case "available":
		b, err := parseCSVBool(val)
		if err != nil {
			return fmt.Errorf("invalid available %q", val)
		}
		in.Available = &b
	case "quantity", "qty":
		n, err := strconv.Atoi(val)
		if err != nil {
			return fmt.Errorf("invalid quantity %q", val)
		}
		in.Quantity = &n
	case "shipping":
		in.Shipping = val
	case "free_delivery":
		b, err := parseCSVBool(val)
		if err != nil {
			return fmt.Errorf("invalid free_delivery %q", val)
		}
		in.FreeDelivery = &b
	case "attrs", "attributes":
		if attrs != nil {
			*attrs = append(*attrs, splitListField(val)...)
		}
	case "images", "image":
		if images != nil {
			*images = append(*images, splitListField(val)...)
		}
	}
	return nil
}

func splitListField(val string) []string {
	sep := ","
	if strings.Contains(val, ";") {
		sep = ";"
	} else if strings.Contains(val, "|") {
		sep = "|"
	}
	parts := strings.Split(val, sep)
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func parseCSVBool(s string) (bool, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "true", "1", "yes", "da":
		return true, nil
	case "false", "0", "no", "ne":
		return false, nil
	default:
		return false, fmt.Errorf("expected boolean")
	}
}

func parseJSONListingID(raw json.RawMessage) (int, error) {
	var n int
	if err := json.Unmarshal(raw, &n); err == nil {
		if n <= 0 {
			return 0, fmt.Errorf("listing id must be positive")
		}
		return n, nil
	}
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		return domain.ParseListingID(s)
	}
	return 0, fmt.Errorf("expected integer or URL string")
}

func parseJSONStringSlice(raw json.RawMessage) []string {
	var slice []string
	if err := json.Unmarshal(raw, &slice); err == nil {
		return slice
	}
	var s string
	if err := json.Unmarshal(raw, &s); err == nil && strings.TrimSpace(s) != "" {
		return splitListField(s)
	}
	return nil
}
