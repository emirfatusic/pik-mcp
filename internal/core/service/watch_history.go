package service

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/mustafaGlobal/pik-mcp/internal/core/domain"
)

const (
	watchHistoryDirName   = "watch-history"
	listingsHistoryFile   = "listings.jsonl"
	marketsHistoryFile    = "markets.jsonl"
	historyLockFileName   = ".lock"
	marketThrottleWindow  = time.Hour
	historyScannerMaxLine = 1024 * 1024 // 1 MiB
	staleLockAge          = 5 * time.Minute
)

// WatchHistoryDirForWatchPath returns the sibling watch-history directory
// alongside the given watches.json path.
func WatchHistoryDirForWatchPath(watchPath string) string {
	return filepath.Join(filepath.Dir(watchPath), watchHistoryDirName)
}

// DefaultWatchHistoryDir returns the default watch-history directory,
// honoring PIK_CONFIG_DIR alongside watches.json.
func DefaultWatchHistoryDir() (string, error) {
	watchPath, err := DefaultWatchPath()
	if err != nil {
		return "", err
	}
	return WatchHistoryDirForWatchPath(watchPath), nil
}

// WatchHistoryStore manages append-only JSONL price history logs for listings
// and watch-level market statistics.
type WatchHistoryStore struct {
	mu           sync.Mutex
	dir          string
	Warn         io.Writer
	lastMarket   map[string]domain.MarketHistoryPoint
	marketLoaded bool
}

// NewWatchHistoryStore creates a WatchHistoryStore rooted at dir.
func NewWatchHistoryStore(dir string) *WatchHistoryStore {
	return &WatchHistoryStore{dir: dir}
}

// DefaultWatchHistoryStore creates a WatchHistoryStore using DefaultWatchHistoryDir.
func DefaultWatchHistoryStore() (*WatchHistoryStore, error) {
	dir, err := DefaultWatchHistoryDir()
	if err != nil {
		return nil, err
	}
	return NewWatchHistoryStore(dir), nil
}

// Dir returns the backing watch-history directory path.
func (s *WatchHistoryStore) Dir() string {
	return s.dir
}

// ListingsPath returns the path to listings.jsonl.
func (s *WatchHistoryStore) ListingsPath() string {
	return filepath.Join(s.dir, listingsHistoryFile)
}

// MarketsPath returns the path to markets.jsonl.
func (s *WatchHistoryStore) MarketsPath() string {
	return filepath.Join(s.dir, marketsHistoryFile)
}

// AppendListing appends one or more listing history observations to listings.jsonl.
func (s *WatchHistoryStore) AppendListing(points ...domain.ListingHistoryPoint) error {
	if len(points) == 0 {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.appendListingUnlocked(points)
}

func (s *WatchHistoryStore) appendListingUnlocked(points []domain.ListingHistoryPoint) error {
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return fmt.Errorf("creating watch-history dir: %w", err)
	}
	var buf bytes.Buffer
	for _, p := range points {
		raw, err := json.Marshal(p)
		if err != nil {
			return fmt.Errorf("marshaling listing history point: %w", err)
		}
		buf.Write(raw)
		buf.WriteByte('\n')
	}
	f, err := os.OpenFile(s.ListingsPath(), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return fmt.Errorf("opening %s: %w", s.ListingsPath(), err)
	}
	defer f.Close()
	if _, err := f.Write(buf.Bytes()); err != nil {
		return fmt.Errorf("writing %s: %w", s.ListingsPath(), err)
	}
	return nil
}

// AppendMarket appends a watch-level market summary point to markets.jsonl.
// Points for the same watch are throttled to at most once per hour unless the
// median price changed. Returns true when the point was written.
func (s *WatchHistoryStore) AppendMarket(point domain.MarketHistoryPoint) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.appendMarketUnlocked(point)
}

func (s *WatchHistoryStore) appendMarketUnlocked(point domain.MarketHistoryPoint) (bool, error) {
	if !s.marketLoaded {
		s.loadLastMarketsUnlocked()
	}
	if prev, ok := s.lastMarket[point.Watch]; ok {
		prevTS, errPrev := time.Parse(time.RFC3339, prev.Timestamp)
		curTS, errCur := time.Parse(time.RFC3339, point.Timestamp)
		if errPrev == nil && errCur == nil {
			delta := curTS.Sub(prevTS)
			if delta >= 0 && delta < marketThrottleWindow && point.Median == prev.Median {
				return false, nil
			}
		}
	}

	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return false, fmt.Errorf("creating watch-history dir: %w", err)
	}
	raw, err := json.Marshal(point)
	if err != nil {
		return false, fmt.Errorf("marshaling market history point: %w", err)
	}
	raw = append(raw, '\n')

	f, err := os.OpenFile(s.MarketsPath(), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return false, fmt.Errorf("opening %s: %w", s.MarketsPath(), err)
	}
	defer f.Close()
	if _, err := f.Write(raw); err != nil {
		return false, fmt.Errorf("writing %s: %w", s.MarketsPath(), err)
	}
	if s.lastMarket == nil {
		s.lastMarket = map[string]domain.MarketHistoryPoint{}
	}
	s.lastMarket[point.Watch] = point
	return true, nil
}

func (s *WatchHistoryStore) loadLastMarketsUnlocked() {
	s.lastMarket = map[string]domain.MarketHistoryPoint{}
	s.marketLoaded = true

	points, err := s.readMarketPointsUnlocked()
	if err != nil {
		return
	}
	for _, p := range points {
		prev, exists := s.lastMarket[p.Watch]
		if !exists {
			s.lastMarket[p.Watch] = p
			continue
		}
		tPrev, errPrev := time.Parse(time.RFC3339, prev.Timestamp)
		tCur, errCur := time.Parse(time.RFC3339, p.Timestamp)
		if errPrev != nil || errCur != nil || !tCur.Before(tPrev) {
			s.lastMarket[p.Watch] = p
		}
	}
}

// RecordWatchRun persists listing transitions and watch-level market stats
// produced by a single watch run.
func (s *WatchHistoryStore) RecordWatchRun(watch string, events []domain.WatchEvent, ads []domain.Ad, now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	ts := now.UTC().Format(time.RFC3339)

	// Index CategoryID by listing ID from current ads.
	catByID := make(map[int]int, len(ads))
	for _, ad := range ads {
		if ad.CategoryID != 0 {
			catByID[ad.ID] = ad.CategoryID
		}
	}

	// Only scan existing listing history when there are "new" events to
	// distinguish first_seen from reappeared (after a prior removed event).
	var newIDs map[int]struct{}
	for _, ev := range events {
		if ev.Type == domain.WatchEventNew {
			if newIDs == nil {
				newIDs = make(map[int]struct{})
			}
			newIDs[ev.ID] = struct{}{}
		}
	}
	var lastByID map[int]domain.ListingHistoryPoint
	if len(newIDs) > 0 {
		lastByID = s.lastListingPointsForIDsUnlocked(newIDs)
	}

	points := make([]domain.ListingHistoryPoint, 0, len(events))
	for _, ev := range events {
		evTS := ev.At
		if evTS == "" {
			evTS = ts
		}
		pt := domain.ListingHistoryPoint{
			Timestamp:  evTS,
			Watch:      watch,
			ListingID:  ev.ID,
			Price:      ev.Price,
			Title:      ev.Title,
			CategoryID: catByID[ev.ID],
		}
		switch ev.Type {
		case domain.WatchEventNew:
			if last, ok := lastByID[ev.ID]; ok && last.Event == domain.HistoryEventRemoved {
				pt.Event = domain.HistoryEventReappeared
				if last.Price > 0 && ev.Price > 0 && last.Price != ev.Price {
					pt.PrevPrice = last.Price
				}
			} else {
				pt.Event = domain.HistoryEventFirstSeen
			}
		case domain.WatchEventPriceChanged:
			pt.Event = domain.HistoryEventPriceChanged
			pt.PrevPrice = ev.OldPrice
		case domain.WatchEventRemoved:
			pt.Event = domain.HistoryEventRemoved
		default:
			continue
		}
		points = append(points, pt)
	}

	var firstErr error
	if len(points) > 0 {
		if err := s.appendListingUnlocked(points); err != nil {
			firstErr = err
		}
	}

	if stats := domain.ComputePriceStats(ads); stats != nil && stats.Count >= 1 {
		mp := domain.MarketHistoryPoint{
			Timestamp: ts,
			Watch:     watch,
			Count:     stats.Count,
			Min:       stats.Min,
			P25:       stats.P25,
			Median:    stats.Median,
			Mean:      stats.Mean,
			P75:       stats.P75,
			Max:       stats.Max,
		}
		if _, err := s.appendMarketUnlocked(mp); err != nil && firstErr == nil {
			firstErr = err
		}
	}

	return firstErr
}

func (s *WatchHistoryStore) lastListingPointsForIDsUnlocked(ids map[int]struct{}) map[int]domain.ListingHistoryPoint {
	out := make(map[int]domain.ListingHistoryPoint, len(ids))
	all, err := s.readListingPointsUnlocked()
	if err != nil {
		return out
	}
	for _, p := range all {
		if _, ok := ids[p.ListingID]; !ok {
			continue
		}
		out[p.ListingID] = p
	}
	return out
}

// QueryListing returns the chronological price trajectory and summary stats for
// one listing ID, optionally filtered to points at or after since.
func (s *WatchHistoryStore) QueryListing(listingID int, since *time.Time) (domain.ListingPriceHistory, error) {
	if listingID <= 0 {
		return domain.ListingPriceHistory{}, fmt.Errorf("listing_id must be positive")
	}
	s.mu.Lock()
	all, err := s.readListingPointsUnlocked()
	s.mu.Unlock()
	if err != nil {
		return domain.ListingPriceHistory{}, err
	}

	type timedPoint struct {
		pt domain.ListingHistoryPoint
		ts time.Time
	}
	var matched []timedPoint
	for _, p := range all {
		if p.ListingID != listingID {
			continue
		}
		ts, _ := time.Parse(time.RFC3339, p.Timestamp)
		if since != nil && !ts.IsZero() && ts.Before(*since) {
			continue
		}
		matched = append(matched, timedPoint{pt: p, ts: ts})
	}

	sort.SliceStable(matched, func(i, j int) bool {
		return matched[i].ts.Before(matched[j].ts)
	})

	points := make([]domain.ListingHistoryPoint, 0, len(matched))
	for _, m := range matched {
		points = append(points, m.pt)
	}

	res := domain.ListingPriceHistory{
		SchemaVersion: domain.SchemaVersion,
		ListingID:     listingID,
		URL:           fmt.Sprintf("https://olx.ba/artikal/%d", listingID),
		Points:        points,
	}
	if len(points) == 0 {
		return res, nil
	}

	res.FirstSeen = points[0].Timestamp
	res.LastSeen = points[len(points)-1].Timestamp

	var initialPrice, currentPrice, lowest, highest float64
	for _, p := range points {
		if p.Title != "" {
			res.Title = p.Title
		}
		if p.Price <= 0 {
			continue
		}
		if initialPrice == 0 {
			initialPrice = p.Price
		}
		if p.Event != domain.HistoryEventRemoved || currentPrice == 0 {
			currentPrice = p.Price
		}
		if lowest == 0 || p.Price < lowest {
			lowest = p.Price
		}
		if p.Price > highest {
			highest = p.Price
		}
	}

	res.InitialPrice = initialPrice
	res.CurrentPrice = currentPrice
	res.LowestPrice = lowest
	res.HighestPrice = highest
	if initialPrice > 0 && currentPrice > 0 {
		res.TotalDeltaKM = round2(currentPrice - initialPrice)
		res.TotalDeltaPct = round1(((currentPrice - initialPrice) / initialPrice) * 100)
	}
	return res, nil
}

// QueryMarket returns the chronological market trend report for one watch,
// optionally filtered to points at or after since.
func (s *WatchHistoryStore) QueryMarket(watch string, since *time.Time) (domain.MarketHistoryReport, error) {
	watch = strings.TrimSpace(watch)
	if watch == "" {
		return domain.MarketHistoryReport{}, fmt.Errorf("watch name is required")
	}
	s.mu.Lock()
	all, err := s.readMarketPointsUnlocked()
	s.mu.Unlock()
	if err != nil {
		return domain.MarketHistoryReport{}, err
	}

	type timedPoint struct {
		pt domain.MarketHistoryPoint
		ts time.Time
	}
	var matched []timedPoint
	for _, p := range all {
		if p.Watch != watch {
			continue
		}
		ts, _ := time.Parse(time.RFC3339, p.Timestamp)
		if since != nil && !ts.IsZero() && ts.Before(*since) {
			continue
		}
		matched = append(matched, timedPoint{pt: p, ts: ts})
	}

	sort.SliceStable(matched, func(i, j int) bool {
		return matched[i].ts.Before(matched[j].ts)
	})

	points := make([]domain.MarketHistoryPoint, 0, len(matched))
	medians := make([]float64, 0, len(matched))
	for _, m := range matched {
		points = append(points, m.pt)
		medians = append(medians, m.pt.Median)
	}

	rep := domain.MarketHistoryReport{
		SchemaVersion: domain.SchemaVersion,
		Watch:         watch,
		Runs:          len(points),
		Points:        points,
	}
	if len(points) == 0 {
		return rep, nil
	}

	rep.FirstRun = points[0].Timestamp
	rep.LastRun = points[len(points)-1].Timestamp
	rep.InitialMedian = points[0].Median
	rep.LatestMedian = points[len(points)-1].Median
	lowest, highest := points[0].Median, points[0].Median
	for _, p := range points[1:] {
		if p.Median < lowest {
			lowest = p.Median
		}
		if p.Median > highest {
			highest = p.Median
		}
	}
	rep.LowestMedian = lowest
	rep.HighestMedian = highest
	if rep.InitialMedian > 0 {
		rep.MedianDeltaKM = round2(rep.LatestMedian - rep.InitialMedian)
		rep.MedianDeltaPct = round1(((rep.LatestMedian - rep.InitialMedian) / rep.InitialMedian) * 100)
	}
	rep.Sparkline = domain.Sparkline(medians)
	return rep, nil
}

// Prune rewrites listings.jsonl and markets.jsonl atomically under a lockfile,
// removing entries older than olderThan relative to now.
func (s *WatchHistoryStore) Prune(olderThan time.Duration, now time.Time) (domain.WatchHistoryPruneResult, error) {
	return s.prune(olderThan, now, false)
}

// PruneDryRun previews how many entries in listings.jsonl and markets.jsonl
// would be removed vs kept for olderThan relative to now without modifying disk.
func (s *WatchHistoryStore) PruneDryRun(olderThan time.Duration, now time.Time) (domain.WatchHistoryPruneResult, error) {
	return s.prune(olderThan, now, true)
}

func (s *WatchHistoryStore) prune(olderThan time.Duration, now time.Time, dryRun bool) (domain.WatchHistoryPruneResult, error) {
	if olderThan <= 0 {
		return domain.WatchHistoryPruneResult{}, fmt.Errorf("older-than duration must be positive")
	}
	if now.IsZero() {
		now = time.Now()
	}
	cutoff := now.UTC().Add(-olderThan)

	s.mu.Lock()
	defer s.mu.Unlock()

	if !dryRun {
		if err := os.MkdirAll(s.dir, 0o700); err != nil {
			return domain.WatchHistoryPruneResult{}, fmt.Errorf("creating watch-history dir: %w", err)
		}

		unlock, err := acquireHistoryLock(filepath.Join(s.dir, historyLockFileName))
		if err != nil {
			return domain.WatchHistoryPruneResult{}, err
		}
		defer unlock()
	}

	lRemoved, lKept, err := s.pruneJSONLFile(s.ListingsPath(), cutoff, dryRun)
	if err != nil {
		return domain.WatchHistoryPruneResult{}, err
	}
	mRemoved, mKept, err := s.pruneJSONLFile(s.MarketsPath(), cutoff, dryRun)
	if err != nil {
		return domain.WatchHistoryPruneResult{}, err
	}

	if !dryRun {
		// Reset cached market state so subsequent AppendMarket calls re-read.
		s.lastMarket = nil
		s.marketLoaded = false
	}

	return domain.WatchHistoryPruneResult{
		SchemaVersion:   domain.SchemaVersion,
		Cutoff:          cutoff.Format(time.RFC3339),
		DryRun:          dryRun,
		ListingsRemoved: lRemoved,
		ListingsKept:    lKept,
		MarketsRemoved:  mRemoved,
		MarketsKept:     mKept,
	}, nil
}

func (s *WatchHistoryStore) pruneJSONLFile(path string, cutoff time.Time, dryRun bool) (removed, kept int, err error) {
	f, err := os.Open(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return 0, 0, nil
		}
		return 0, 0, fmt.Errorf("opening %s: %w", path, err)
	}

	var keptLines [][]byte
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), historyScannerMaxLine)
	lineNo := 0
	for sc.Scan() {
		lineNo++
		line := bytes.TrimSpace(sc.Bytes())
		if len(line) == 0 {
			continue
		}
		var env struct {
			Timestamp string `json:"ts"`
		}
		if uerr := json.Unmarshal(line, &env); uerr != nil {
			s.warnf("watch-history: skipping malformed line %d in %s: %v", lineNo, filepath.Base(path), uerr)
			removed++
			continue
		}
		ts, perr := time.Parse(time.RFC3339, env.Timestamp)
		if perr != nil {
			s.warnf("watch-history: skipping line %d with invalid timestamp in %s: %v", lineNo, filepath.Base(path), perr)
			removed++
			continue
		}
		if ts.Before(cutoff) {
			removed++
			continue
		}
		if !dryRun {
			cp := make([]byte, len(line))
			copy(cp, line)
			keptLines = append(keptLines, cp)
		}
		kept++
	}
	scanErr := sc.Err()
	f.Close()
	if scanErr != nil {
		return 0, 0, fmt.Errorf("scanning %s: %w", path, scanErr)
	}
	if dryRun {
		return removed, kept, nil
	}

	tmp, err := os.CreateTemp(s.dir, "."+filepath.Base(path)+"-*")
	if err != nil {
		return 0, 0, fmt.Errorf("creating temp file: %w", err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)

	for _, line := range keptLines {
		if _, err := tmp.Write(line); err != nil {
			tmp.Close()
			return 0, 0, err
		}
		if _, err := tmp.Write([]byte{'\n'}); err != nil {
			tmp.Close()
			return 0, 0, err
		}
	}
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return 0, 0, err
	}
	if err := tmp.Close(); err != nil {
		return 0, 0, err
	}
	if err := os.Rename(tmpName, path); err != nil {
		return 0, 0, fmt.Errorf("replacing %s: %w", path, err)
	}
	return removed, kept, nil
}

func (s *WatchHistoryStore) readListingPointsUnlocked() ([]domain.ListingHistoryPoint, error) {
	f, err := os.Open(s.ListingsPath())
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, fmt.Errorf("reading %s: %w", s.ListingsPath(), err)
	}
	defer f.Close()

	var out []domain.ListingHistoryPoint
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), historyScannerMaxLine)
	lineNo := 0
	for sc.Scan() {
		lineNo++
		line := bytes.TrimSpace(sc.Bytes())
		if len(line) == 0 {
			continue
		}
		var p domain.ListingHistoryPoint
		if err := json.Unmarshal(line, &p); err != nil {
			s.warnf("watch-history: skipping malformed line %d in %s: %v", lineNo, listingsHistoryFile, err)
			continue
		}
		if p.ListingID <= 0 || p.Timestamp == "" {
			s.warnf("watch-history: skipping incomplete line %d in %s", lineNo, listingsHistoryFile)
			continue
		}
		out = append(out, p)
	}
	if err := sc.Err(); err != nil {
		return out, fmt.Errorf("scanning %s: %w", s.ListingsPath(), err)
	}
	return out, nil
}

func (s *WatchHistoryStore) readMarketPointsUnlocked() ([]domain.MarketHistoryPoint, error) {
	f, err := os.Open(s.MarketsPath())
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, fmt.Errorf("reading %s: %w", s.MarketsPath(), err)
	}
	defer f.Close()

	var out []domain.MarketHistoryPoint
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), historyScannerMaxLine)
	lineNo := 0
	for sc.Scan() {
		lineNo++
		line := bytes.TrimSpace(sc.Bytes())
		if len(line) == 0 {
			continue
		}
		var p domain.MarketHistoryPoint
		if err := json.Unmarshal(line, &p); err != nil {
			s.warnf("watch-history: skipping malformed line %d in %s: %v", lineNo, marketsHistoryFile, err)
			continue
		}
		if p.Watch == "" || p.Timestamp == "" {
			s.warnf("watch-history: skipping incomplete line %d in %s", lineNo, marketsHistoryFile)
			continue
		}
		out = append(out, p)
	}
	if err := sc.Err(); err != nil {
		return out, fmt.Errorf("scanning %s: %w", s.MarketsPath(), err)
	}
	return out, nil
}

func (s *WatchHistoryStore) warnf(format string, args ...any) {
	if s.Warn != nil {
		fmt.Fprintf(s.Warn, format+"\n", args...)
	}
}

func acquireHistoryLock(lockPath string) (func(), error) {
	deadline := time.Now().Add(5 * time.Second)
	for {
		f, err := os.OpenFile(lockPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err == nil {
			_, _ = fmt.Fprintf(f, "%d\n", os.Getpid())
			_ = f.Close()
			return func() { _ = os.Remove(lockPath) }, nil
		}
		if !errors.Is(err, os.ErrExist) {
			return nil, fmt.Errorf("creating history lockfile: %w", err)
		}
		// Recover stale lockfiles left by crashed processes.
		if info, statErr := os.Stat(lockPath); statErr == nil && time.Since(info.ModTime()) > staleLockAge {
			_ = os.Remove(lockPath)
			continue
		}
		if time.Now().After(deadline) {
			return nil, fmt.Errorf("timed out waiting for watch-history lock (%s)", lockPath)
		}
		time.Sleep(25 * time.Millisecond)
	}
}

func round1(v float64) float64 {
	return math.Round(v*10) / 10
}
