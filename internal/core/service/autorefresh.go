package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/mustafaGlobal/pik-mcp/internal/core/domain"
	"github.com/mustafaGlobal/pik-mcp/internal/core/port"
)

const (
	// DefaultAutoRefreshMinAge is the default minimum age since last bump before
	// a listing becomes eligible for auto-refresh.
	DefaultAutoRefreshMinAge = 24 * time.Hour

	autoRefreshBaseBackoff = 1 * time.Hour
	autoRefreshMaxBackoff  = 24 * time.Hour
)

// AutoRefreshConfig configures a single quota-aware auto-refresh scheduling pass.
type AutoRefreshConfig struct {
	Profile     string
	StatePath   string        // optional override; defaults to per-profile autorefresh-state.json
	MinAge      time.Duration // default 24h when 0
	MaxPerRun   int           // 0 = unlimited (up to free quota)
	ReserveFree int           // keep N free bumps unused (default 0)
	CategoryIDs []int
	IncludeIDs  []int
	ExcludeIDs  []int
	WindowStart string // optional "HH:MM" local time
	WindowEnd   string // optional "HH:MM" local time
	DryRun      bool
	RPS         float64 // optional pacing for jittered sleep between bumps

	Now        func() time.Time
	Sleep      func(ctx context.Context, d time.Duration) error
	OnProgress func(done, total int, item AutoRefreshOutcome)
}

// AutoRefreshOutcome describes one planned, executed, or failed listing bump.
type AutoRefreshOutcome struct {
	ListingID int    `json:"listing_id"`
	Title     string `json:"title,omitempty"`
	URL       string `json:"url,omitempty"`
	Status    string `json:"status"` // "refreshed" | "dry_run" | "error"
	Message   string `json:"message,omitempty"`
	Error     string `json:"error,omitempty"`
}

// AutoRefreshRunResult summarizes one auto-refresh scheduling pass.
type AutoRefreshRunResult struct {
	SchemaVersion  int                  `json:"schema_version"`
	RanAt          string               `json:"ran_at"`
	Profile        string               `json:"profile,omitempty"`
	DryRun         bool                 `json:"dry_run"`
	OutsideWindow  bool                 `json:"outside_window,omitempty"`
	FreeLimit      int                  `json:"free_limit"`
	FreeUsedBefore int                  `json:"free_used_before"`
	FreeRemaining  int                  `json:"free_remaining"`
	ReserveFree    int                  `json:"reserve_free,omitempty"`
	Budget         int                  `json:"budget"`
	EligibleCount  int                  `json:"eligible_count"`
	Refreshed      []AutoRefreshOutcome `json:"refreshed"`
	Skipped        int                  `json:"skipped"`
	Errors         []AutoRefreshOutcome `json:"errors,omitempty"`
	StoppedReason  string               `json:"stopped_reason,omitempty"`
	AuthExpired    bool                 `json:"auth_expired,omitempty"`
}

// AutoRefreshListingState tracks local refresh timestamps and error backoff for
// a single listing ID.
type AutoRefreshListingState struct {
	LastRefreshedAt *time.Time `json:"last_refreshed_at,omitempty"`
	RetryAfter      *time.Time `json:"retry_after,omitempty"`
	ConsecutiveErrs int        `json:"consecutive_errors,omitempty"`
	LastError       string     `json:"last_error,omitempty"`
}

// AutoRefreshState is persisted in autorefresh-state[-<profile>].json (0600).
type AutoRefreshState struct {
	SchemaVersion int                                `json:"schema_version"`
	Profile       string                             `json:"profile,omitempty"`
	UpdatedAt     time.Time                          `json:"updated_at"`
	Listings      map[string]AutoRefreshListingState `json:"listings"`
}

// AutoRefreshStateStore persists AutoRefreshState atomically on disk with 0600 mode.
type AutoRefreshStateStore struct {
	mu   sync.Mutex
	path string
}

// NewAutoRefreshStateStore creates a state store backed by path.
func NewAutoRefreshStateStore(path string) *AutoRefreshStateStore {
	return &AutoRefreshStateStore{path: path}
}

// Path returns the backing file path.
func (s *AutoRefreshStateStore) Path() string {
	return s.path
}

// NormalizeAutoRefreshProfile validates and normalizes a profile name for state
// file scoping. Empty or "default" returns "default".
func NormalizeAutoRefreshProfile(name string) (string, error) {
	trimmed := strings.TrimSpace(name)
	if trimmed == "" || trimmed == "default" {
		return "default", nil
	}
	if len(trimmed) > 64 || strings.Contains(trimmed, "..") {
		return "", fmt.Errorf("invalid profile name %q: must be 1-64 chars without '..'", name)
	}
	for i := 0; i < len(trimmed); i++ {
		ch := trimmed[i]
		isAlphaNum := (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || (ch >= '0' && ch <= '9')
		if i == 0 && !isAlphaNum {
			return "", fmt.Errorf("invalid profile name %q: must start with an alphanumeric character", name)
		}
		if !isAlphaNum && ch != '-' && ch != '_' && ch != '.' {
			return "", fmt.Errorf("invalid profile name %q: allowed characters are letters, digits, '.', '_', '-'", name)
		}
	}
	return trimmed, nil
}

// DefaultAutoRefreshStatePath returns the per-profile state file path, honoring
// PIK_CONFIG_DIR / PIK_MCP_CONFIG_DIR and falling back to <UserConfigDir>/pik/.
func DefaultAutoRefreshStatePath(profile string) (string, error) {
	norm, err := NormalizeAutoRefreshProfile(profile)
	if err != nil {
		return "", err
	}
	var dir string
	switch {
	case strings.TrimSpace(os.Getenv("PIK_CONFIG_DIR")) != "":
		dir = strings.TrimSpace(os.Getenv("PIK_CONFIG_DIR"))
	case strings.TrimSpace(os.Getenv("PIK_MCP_CONFIG_DIR")) != "":
		dir = strings.TrimSpace(os.Getenv("PIK_MCP_CONFIG_DIR"))
	default:
		base, err := os.UserConfigDir()
		if err != nil {
			return "", fmt.Errorf("resolve auto-refresh config dir: %w", err)
		}
		dir = filepath.Join(base, "pik")
	}
	filename := "autorefresh-state.json"
	if norm != "default" {
		filename = fmt.Sprintf("autorefresh-state-%s.json", norm)
	}
	return filepath.Join(dir, filename), nil
}

// Load reads the state file, returning an initialized empty state if it does not exist.
func (s *AutoRefreshStateStore) Load(profile string) (*AutoRefreshState, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	raw, err := os.ReadFile(s.path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return &AutoRefreshState{
				SchemaVersion: domain.SchemaVersion,
				Profile:       profile,
				Listings:      map[string]AutoRefreshListingState{},
			}, nil
		}
		return nil, fmt.Errorf("reading %s: %w", s.path, err)
	}
	var st AutoRefreshState
	if err := json.Unmarshal(raw, &st); err != nil {
		return nil, fmt.Errorf("parsing %s: %w", s.path, err)
	}
	if st.SchemaVersion == 0 {
		st.SchemaVersion = domain.SchemaVersion
	}
	if st.Profile == "" {
		st.Profile = profile
	}
	if st.Listings == nil {
		st.Listings = map[string]AutoRefreshListingState{}
	}
	return &st, nil
}

// Save writes st atomically with 0600 permissions.
func (s *AutoRefreshStateStore) Save(st *AutoRefreshState) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if st == nil {
		return fmt.Errorf("auto-refresh state is nil")
	}
	if st.SchemaVersion == 0 {
		st.SchemaVersion = domain.SchemaVersion
	}
	if st.Listings == nil {
		st.Listings = map[string]AutoRefreshListingState{}
	}
	dir := filepath.Dir(s.path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("creating auto-refresh state dir: %w", err)
	}
	raw, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".autorefresh-state-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if _, err := tmp.Write(raw); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, s.path); err != nil {
		return err
	}
	return nil
}

// ParseTimeWindow parses an "HH:MM-HH:MM" local time-of-day window specification.
func ParseTimeWindow(spec string) (start, end string, err error) {
	spec = strings.TrimSpace(spec)
	if spec == "" {
		return "", "", nil
	}
	parts := strings.Split(spec, "-")
	if len(parts) != 2 {
		return "", "", fmt.Errorf("invalid --window %q: expected HH:MM-HH:MM (e.g. 08:00-21:00)", spec)
	}
	s := strings.TrimSpace(parts[0])
	e := strings.TrimSpace(parts[1])
	if _, err := parseClockMinutes(s); err != nil {
		return "", "", fmt.Errorf("invalid --window start %q: %w", s, err)
	}
	if _, err := parseClockMinutes(e); err != nil {
		return "", "", fmt.Errorf("invalid --window end %q: %w", e, err)
	}
	return s, e, nil
}

// InTimeWindow reports whether now's local time-of-day falls within [startSpec, endSpec]
// inclusive. Supports both daytime windows (e.g. 08:00-21:00) and overnight windows
// crossing midnight (e.g. 22:00-06:00). Empty startSpec and endSpec always return true.
func InTimeWindow(now time.Time, startSpec, endSpec string) (bool, error) {
	startSpec = strings.TrimSpace(startSpec)
	endSpec = strings.TrimSpace(endSpec)
	if startSpec == "" && endSpec == "" {
		return true, nil
	}
	if startSpec == "" || endSpec == "" {
		return false, fmt.Errorf("both window start and end must be set")
	}
	startMin, err := parseClockMinutes(startSpec)
	if err != nil {
		return false, fmt.Errorf("invalid window start %q: %w", startSpec, err)
	}
	endMin, err := parseClockMinutes(endSpec)
	if err != nil {
		return false, fmt.Errorf("invalid window end %q: %w", endSpec, err)
	}
	curMin := now.Hour()*60 + now.Minute()
	if startMin <= endMin {
		return curMin >= startMin && curMin <= endMin, nil
	}
	// Overnight window crossing midnight (e.g. 22:00-06:00).
	return curMin >= startMin || curMin <= endMin, nil
}

func parseClockMinutes(hhmm string) (int, error) {
	parts := strings.Split(strings.TrimSpace(hhmm), ":")
	if len(parts) != 2 || len(parts[0]) != 2 || len(parts[1]) != 2 {
		return 0, fmt.Errorf("expected 24h HH:MM")
	}
	h, err := strconv.Atoi(parts[0])
	if err != nil || h < 0 || h > 23 {
		return 0, fmt.Errorf("hour must be 00-23")
	}
	m, err := strconv.Atoi(parts[1])
	if err != nil || m < 0 || m > 59 {
		return 0, fmt.Errorf("minute must be 00-59")
	}
	return h*60 + m, nil
}

// AutoRefreshService executes quota-aware auto-refresh passes against an PikGateway.
type AutoRefreshService struct {
	gateway port.PikGateway
}

// NewAutoRefreshService constructs an AutoRefreshService backed by gateway.
func NewAutoRefreshService(gateway port.PikGateway) *AutoRefreshService {
	return &AutoRefreshService{gateway: gateway}
}

// ComputeAutoRefreshBudget calculates the safe free-only refresh budget.
// Hard invariant: never exceeds remaining free quota minus reserveFree, and
// fails closed (0) when FreeLimit <= 0 or FreeCount >= FreeLimit.
func ComputeAutoRefreshBudget(limits domain.RefreshLimits, reserveFree, maxPerRun int) int {
	if limits.FreeLimit <= 0 {
		return 0
	}
	budget := limits.FreeLimit - limits.FreeCount - reserveFree
	if budget <= 0 {
		return 0
	}
	if maxPerRun > 0 && budget > maxPerRun {
		budget = maxPerRun
	}
	return budget
}

// RunOnce executes one quota-aware auto-refresh scheduling pass.
func (s *AutoRefreshService) RunOnce(ctx context.Context, cfg AutoRefreshConfig) (AutoRefreshRunResult, error) {
	nowFn := cfg.Now
	if nowFn == nil {
		nowFn = time.Now
	}
	now := nowFn()

	profile, err := NormalizeAutoRefreshProfile(cfg.Profile)
	if err != nil {
		return AutoRefreshRunResult{}, err
	}

	result := AutoRefreshRunResult{
		SchemaVersion: domain.SchemaVersion,
		RanAt:         now.UTC().Format(time.RFC3339),
		Profile:       profile,
		DryRun:        cfg.DryRun,
		ReserveFree:   cfg.ReserveFree,
		Refreshed:     []AutoRefreshOutcome{},
	}

	if cfg.MinAge < 0 {
		return result, fmt.Errorf("min_age cannot be negative")
	}
	if cfg.ReserveFree < 0 {
		return result, fmt.Errorf("reserve_free cannot be negative")
	}
	if cfg.MaxPerRun < 0 {
		return result, fmt.Errorf("max_per_run cannot be negative")
	}
	minAge := cfg.MinAge
	if minAge == 0 {
		minAge = DefaultAutoRefreshMinAge
	}

	// Step 1: Time-window check (zero API calls when outside window).
	inWindow, err := InTimeWindow(now, cfg.WindowStart, cfg.WindowEnd)
	if err != nil {
		return result, err
	}
	if !inWindow {
		result.OutsideWindow = true
		result.Budget = 0
		return result, nil
	}

	ag, ok := port.AsAccountGateway(s.gateway)
	if !ok {
		return result, fmt.Errorf("gateway does not support seller account queries")
	}
	var wg port.PikWriteGateway
	if !cfg.DryRun {
		var okW bool
		wg, okW = port.AsWriteGateway(s.gateway)
		if !okW {
			return result, fmt.Errorf("gateway does not support listing mutations")
		}
	}

	// Step 2: Quota check (fail closed — never spend paid PIK credits).
	limits, err := ag.RefreshLimits(ctx)
	if err != nil {
		if IsUnauthorizedError(err) {
			result.AuthExpired = true
		}
		return result, fmt.Errorf("fetching refresh limits: %w", err)
	}
	result.FreeLimit = limits.FreeLimit
	result.FreeUsedBefore = limits.FreeCount
	freeRemaining := limits.FreeLimit - limits.FreeCount
	if freeRemaining < 0 {
		freeRemaining = 0
	}
	result.FreeRemaining = freeRemaining

	budget := ComputeAutoRefreshBudget(limits, cfg.ReserveFree, cfg.MaxPerRun)
	result.Budget = budget
	if budget <= 0 {
		return result, nil
	}

	// Load local state file for last_refreshed_at and error-backoff tracking.
	statePath := strings.TrimSpace(cfg.StatePath)
	if statePath == "" {
		statePath, err = DefaultAutoRefreshStatePath(profile)
		if err != nil {
			return result, err
		}
	}
	store := NewAutoRefreshStateStore(statePath)
	state, err := store.Load(profile)
	if err != nil {
		return result, err
	}

	// Step 3: Candidate selection.
	active, err := fetchAllMyListings(ctx, ag, domain.ListingStateActive)
	if err != nil {
		if IsUnauthorizedError(err) {
			result.AuthExpired = true
		}
		return result, fmt.Errorf("fetching active listings: %w", err)
	}

	catSet := intSet(cfg.CategoryIDs)
	includeSet := intSet(cfg.IncludeIDs)
	excludeSet := intSet(cfg.ExcludeIDs)

	eligible := make([]domain.Ad, 0, len(active))
	for _, ad := range active {
		if len(excludeSet) > 0 && excludeSet[ad.ID] {
			result.Skipped++
			continue
		}
		if len(includeSet) > 0 && !includeSet[ad.ID] {
			result.Skipped++
			continue
		}
		if len(catSet) > 0 && !catSet[ad.CategoryID] {
			result.Skipped++
			continue
		}
		if ad.Date > 0 {
			bumpedAt := time.Unix(ad.Date, 0)
			if now.Sub(bumpedAt) < minAge {
				result.Skipped++
				continue
			}
		}
		if lst, exists := state.Listings[strconv.Itoa(ad.ID)]; exists {
			if lst.LastRefreshedAt != nil && now.Sub(*lst.LastRefreshedAt) < minAge {
				result.Skipped++
				continue
			}
			if lst.RetryAfter != nil && lst.RetryAfter.After(now) {
				result.Skipped++
				continue
			}
		}
		eligible = append(eligible, ad)
	}

	// Step 4: Priority ordering — oldest bumped first, tie-breaking by ID ascending.
	sort.Slice(eligible, func(i, j int) bool {
		if eligible[i].Date != eligible[j].Date {
			return eligible[i].Date < eligible[j].Date
		}
		return eligible[i].ID < eligible[j].ID
	})

	result.EligibleCount = len(eligible)

	toProcess := eligible
	if len(toProcess) > budget {
		result.Skipped += len(toProcess) - budget
		toProcess = toProcess[:budget]
	}

	sleepFn := cfg.Sleep
	if sleepFn == nil {
		sleepFn = sleepWithContext
	}

	// Step 5: Paced execution.
	totalToProcess := len(toProcess)
	for i, ad := range toProcess {
		if err := ctx.Err(); err != nil {
			result.StoppedReason = "cancelled"
			result.Skipped += len(toProcess) - i
			break
		}

		if cfg.DryRun {
			outcome := AutoRefreshOutcome{
				ListingID: ad.ID,
				Title:     ad.Title,
				URL:       ad.URL(),
				Status:    "dry_run",
				Message:   refreshDryRunMessage(ad.Date, now),
			}
			result.Refreshed = append(result.Refreshed, outcome)
			if cfg.OnProgress != nil {
				cfg.OnProgress(i+1, totalToProcess, outcome)
			}
			continue
		}

		if i > 0 {
			delay := jitteredPacingDelay(cfg.RPS)
			if delay > 0 {
				if err := sleepFn(ctx, delay); err != nil {
					result.StoppedReason = "cancelled"
					result.Skipped += len(toProcess) - i
					break
				}
			}
		}

		res, err := wg.RefreshListing(ctx, ad.ID)
		key := strconv.Itoa(ad.ID)
		if err != nil {
			errOutcome := AutoRefreshOutcome{
				ListingID: ad.ID,
				Title:     ad.Title,
				URL:       ad.URL(),
				Status:    "error",
				Error:     err.Error(),
			}
			result.Errors = append(result.Errors, errOutcome)
			if cfg.OnProgress != nil {
				cfg.OnProgress(i+1, totalToProcess, errOutcome)
			}

			if IsUnauthorizedError(err) {
				result.AuthExpired = true
				result.StoppedReason = "auth_expired"
				result.Skipped += len(toProcess) - i - 1
				break
			}

			if isAutoRefreshQuotaError(err) {
				result.StoppedReason = "quota_exhausted"
				result.Skipped += len(toProcess) - i - 1
				break
			}

			// Per-listing error: apply exponential backoff so we don't hammer PIK.
			cur := state.Listings[key]
			cur.ConsecutiveErrs++
			retryAt := now.Add(listingErrorBackoff(cur.ConsecutiveErrs))
			cur.RetryAfter = &retryAt
			cur.LastError = err.Error()
			state.Listings[key] = cur
			state.UpdatedAt = now.UTC()
			if saveErr := store.Save(state); saveErr != nil {
				return result, fmt.Errorf("saving auto-refresh state: %w", saveErr)
			}
			continue
		}

		bumpedNow := now.UTC()
		state.Listings[key] = AutoRefreshListingState{
			LastRefreshedAt: &bumpedNow,
		}
		state.UpdatedAt = bumpedNow
		if saveErr := store.Save(state); saveErr != nil {
			return result, fmt.Errorf("saving auto-refresh state: %w", saveErr)
		}

		msg := strings.TrimSpace(res.Message)
		if msg == "" {
			msg = "refreshed"
		}
		outcome := AutoRefreshOutcome{
			ListingID: ad.ID,
			Title:     ad.Title,
			URL:       ad.URL(),
			Status:    "refreshed",
			Message:   msg,
		}
		result.Refreshed = append(result.Refreshed, outcome)
		if cfg.OnProgress != nil {
			cfg.OnProgress(i+1, totalToProcess, outcome)
		}
	}

	if !cfg.DryRun && len(result.Refreshed) > 0 {
		rem := result.FreeLimit - result.FreeUsedBefore - len(result.Refreshed)
		if rem < 0 {
			rem = 0
		}
		result.FreeRemaining = rem
	}

	return result, nil
}

// IsUnauthorizedError reports whether err represents a 401 Unauthorized response.
func IsUnauthorizedError(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, port.ErrUnauthorized) {
		return true
	}
	var apiErr *port.APIError
	return errors.As(err, &apiErr) && apiErr.Status == http.StatusUnauthorized
}

func isAutoRefreshQuotaError(err error) bool {
	if err == nil {
		return false
	}
	if isQuotaOrCreditError(err) {
		return true
	}
	var apiErr *port.APIError
	if errors.As(err, &apiErr) {
		if apiErr.Status == http.StatusPaymentRequired {
			return true
		}
		if apiErr.Status == http.StatusForbidden || apiErr.Status == http.StatusUnprocessableEntity {
			msg := strings.ToLower(apiErr.Error())
			for _, kw := range []string{"free refresh", "besplat", "paid", "placen", "naplat", "refresh"} {
				if strings.Contains(msg, kw) && (strings.Contains(msg, "limit") || strings.Contains(msg, "exhaust") || strings.Contains(msg, "credit") || strings.Contains(msg, "kredit") || strings.Contains(msg, "quota") || strings.Contains(msg, "paid") || strings.Contains(msg, "naplat")) {
					return true
				}
			}
		}
	}
	return false
}

func listingErrorBackoff(consecutiveErrs int) time.Duration {
	if consecutiveErrs <= 1 {
		return autoRefreshBaseBackoff
	}
	d := autoRefreshBaseBackoff
	for i := 1; i < consecutiveErrs && d < autoRefreshMaxBackoff; i++ {
		d *= 2
	}
	if d > autoRefreshMaxBackoff {
		return autoRefreshMaxBackoff
	}
	return d
}

func jitteredPacingDelay(rps float64) time.Duration {
	base := 500 * time.Millisecond
	if rps > 0 {
		base = time.Duration(float64(time.Second) / rps)
		if base < 100*time.Millisecond {
			base = 100 * time.Millisecond
		}
	}
	jitterMax := base / 4
	if jitterMax <= 0 {
		return base
	}
	return base + time.Duration(rand.Int64N(int64(jitterMax)))
}

func sleepWithContext(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return nil
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func intSet(vals []int) map[int]bool {
	if len(vals) == 0 {
		return nil
	}
	out := make(map[int]bool, len(vals))
	for _, v := range vals {
		if v > 0 {
			out[v] = true
		}
	}
	return out
}

// FormatAutoRefreshNotification formats a concise summary for webhook notifications.
func FormatAutoRefreshNotification(res AutoRefreshRunResult, errMsg string) (title, text string) {
	if res.AuthExpired {
		title = "PIK Auto-Refresh: Auth Expired"
		detail := strings.TrimSpace(errMsg)
		if detail == "" {
			detail = "PIK API returned 401 Unauthorized"
		}
		text = fmt.Sprintf("PIK Auto-Refresh (%s): authentication expired (%s). Run `pik login` to refresh credentials.", res.Profile, detail)
		return title, text
	}
	if strings.TrimSpace(errMsg) != "" {
		title = "PIK Auto-Refresh Error"
		text = fmt.Sprintf("PIK Auto-Refresh (%s) error: %s", res.Profile, strings.TrimSpace(errMsg))
		return title, text
	}
	title = fmt.Sprintf("PIK Auto-Refresh: %d listing(s) bumped", len(res.Refreshed))
	var lines []string
	usedAfter := res.FreeUsedBefore + len(res.Refreshed)
	lines = append(lines, fmt.Sprintf("Bumped %d listing(s) (free quota: %d/%d used)", len(res.Refreshed), usedAfter, res.FreeLimit))
	for _, item := range res.Refreshed {
		if item.Title != "" {
			lines = append(lines, fmt.Sprintf("- #%d %s %s", item.ListingID, item.Title, item.URL))
		} else {
			lines = append(lines, fmt.Sprintf("- #%d %s", item.ListingID, item.URL))
		}
	}
	if res.StoppedReason != "" {
		lines = append(lines, fmt.Sprintf("Stopped early: %s", res.StoppedReason))
	}
	return title, strings.Join(lines, "\n")
}

// DispatchAutoRefreshWebhook sends a notification for completed bumps or errors
// (such as 401 auth expiry) using the same webhook format auto-detection as watch alerts.
func DispatchAutoRefreshWebhook(ctx context.Context, rawURL, format string, res AutoRefreshRunResult, errMsg string, client *http.Client) error {
	rawURL = strings.TrimSpace(rawURL)
	if rawURL == "" {
		return nil
	}
	title, summary := FormatAutoRefreshNotification(res, errMsg)
	resolvedFormat := DetectWebhookFormat(rawURL, format)

	var (
		body        []byte
		contentType = "application/json"
		headers     = map[string]string{}
		targetURL   = rawURL
	)

	switch resolvedFormat {
	case WebhookFormatDiscord:
		content := title + "\n" + summary
		if len(content) > 1950 {
			content = content[:1947] + "..."
		}
		var err error
		body, err = json.Marshal(map[string]any{"content": content})
		if err != nil {
			return err
		}

	case WebhookFormatTelegram:
		u, err := url.Parse(rawURL)
		if err != nil {
			return err
		}
		q := u.Query()
		chatID := q.Get("chat_id")
		payload := map[string]any{
			"text":                     title + "\n" + summary,
			"disable_web_page_preview": false,
		}
		if chatID != "" {
			payload["chat_id"] = chatID
			q.Del("chat_id")
			u.RawQuery = q.Encode()
			targetURL = u.String()
		}
		body, err = json.Marshal(payload)
		if err != nil {
			return err
		}

	case WebhookFormatNtfy:
		contentType = "text/plain; charset=utf-8"
		body = []byte(summary)
		headers["Title"] = title
		if len(res.Refreshed) > 0 && res.Refreshed[0].URL != "" {
			headers["Click"] = res.Refreshed[0].URL
		}

	default: // json
		event := "auto_refresh"
		if res.AuthExpired {
			event = "auth_expired"
		} else if strings.TrimSpace(errMsg) != "" {
			event = "error"
		}
		payload := map[string]any{
			"schema_version": domain.SchemaVersion,
			"event":          event,
			"title":          title,
			"text":           summary,
			"result":         res,
		}
		if strings.TrimSpace(errMsg) != "" {
			payload["error"] = strings.TrimSpace(errMsg)
		}
		var err error
		body, err = json.Marshal(payload)
		if err != nil {
			return err
		}
	}

	return postWebhookPayload(ctx, client, targetURL, contentType, headers, body)
}
