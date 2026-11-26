package pik

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const maxMemCacheEntries = 512

// responseCache stores raw response bodies keyed by URL in a bounded in-memory
// map backed by an on-disk cache (one JSON file per request, atomic rename).
type responseCache struct {
	dir      string
	disabled bool

	mu  sync.RWMutex
	mem map[string]cacheEntry
}

type cacheEntry struct {
	URL       string    `json:"url,omitempty"`
	FetchedAt time.Time `json:"fetched_at"`
	Body      []byte    `json:"body"`
}

func newResponseCache(dir string, disabled bool) *responseCache {
	if disabled {
		return &responseCache{disabled: true}
	}
	if dir == "" {
		if base, err := os.UserCacheDir(); err == nil {
			dir = filepath.Join(base, "pik", "http")
		}
	}
	return &responseCache{
		dir: dir,
		mem: make(map[string]cacheEntry),
	}
}

func (c *responseCache) path(url string) string {
	sum := sha256.Sum256([]byte(url))
	return filepath.Join(c.dir, hex.EncodeToString(sum[:])+".json")
}

// get returns a cached body. ttl == 0 means "no expiry" (used by --offline).
func (c *responseCache) get(url string, ttl time.Duration) ([]byte, bool) {
	body, _, ok := c.getWithMeta(url, ttl)
	return body, ok
}

// getWithMeta returns a cached body together with the timestamp at which it was fetched.
func (c *responseCache) getWithMeta(url string, ttl time.Duration) ([]byte, time.Time, bool) {
	if c == nil || c.disabled {
		return nil, time.Time{}, false
	}

	c.mu.RLock()
	if e, ok := c.mem[url]; ok {
		c.mu.RUnlock()
		if ttl == 0 || time.Since(e.FetchedAt) <= ttl {
			cp := make([]byte, len(e.Body))
			copy(cp, e.Body)
			return cp, e.FetchedAt, true
		}
		if c.dir != "" {
			c.mu.Lock()
			delete(c.mem, url)
			c.mu.Unlock()
		}
	} else {
		c.mu.RUnlock()
	}

	if c.dir == "" {
		return nil, time.Time{}, false
	}
	raw, err := os.ReadFile(c.path(url))
	if err != nil {
		return nil, time.Time{}, false
	}
	var e cacheEntry
	if err := json.Unmarshal(raw, &e); err != nil {
		return nil, time.Time{}, false
	}
	if ttl > 0 && time.Since(e.FetchedAt) > ttl {
		return nil, time.Time{}, false
	}
	c.memPut(url, e)
	return e.Body, e.FetchedAt, true
}

func (c *responseCache) memPut(url string, e cacheEntry) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.mem == nil {
		c.mem = make(map[string]cacheEntry)
	}
	if _, exists := c.mem[url]; !exists && len(c.mem) >= maxMemCacheEntries {
		var oldestKey string
		var oldestTime time.Time
		for k, v := range c.mem {
			if oldestKey == "" || v.FetchedAt.Before(oldestTime) {
				oldestKey = k
				oldestTime = v.FetchedAt
			}
		}
		if oldestKey != "" {
			delete(c.mem, oldestKey)
		}
	}
	bodyCopy := make([]byte, len(e.Body))
	copy(bodyCopy, e.Body)
	c.mem[url] = cacheEntry{
		URL:       url,
		FetchedAt: e.FetchedAt,
		Body:      bodyCopy,
	}
}

func (c *responseCache) put(url string, body []byte) {
	if c == nil || c.disabled {
		return
	}
	now := time.Now()
	c.memPut(url, cacheEntry{URL: url, FetchedAt: now, Body: body})
	if c.dir == "" {
		return
	}
	if err := os.MkdirAll(c.dir, 0o700); err != nil {
		return
	}
	raw, err := json.Marshal(cacheEntry{URL: url, FetchedAt: now, Body: body})
	if err != nil {
		return
	}
	tmp, err := os.CreateTemp(c.dir, ".tmp-*")
	if err != nil {
		return
	}
	name := tmp.Name()
	if _, err := tmp.Write(raw); err != nil {
		tmp.Close()
		os.Remove(name)
		return
	}
	if err := tmp.Close(); err != nil {
		os.Remove(name)
		return
	}
	os.Rename(name, c.path(url)) //nolint:errcheck // best effort cache
}

// deleteURL removes a single cached entry by exact URL.
func (c *responseCache) deleteURL(url string) {
	if c == nil || url == "" {
		return
	}
	c.mu.Lock()
	delete(c.mem, url)
	c.mu.Unlock()
	if c.dir == "" {
		return
	}
	_ = os.Remove(c.path(url))
}

// deleteMatching removes cached entries whose recorded URL contains any of the
// given substrings. Entries without a recorded URL are left intact.
func (c *responseCache) deleteMatching(substrings ...string) {
	if c == nil || len(substrings) == 0 {
		return
	}
	c.mu.Lock()
	for k := range c.mem {
		for _, sub := range substrings {
			if sub != "" && strings.Contains(k, sub) {
				delete(c.mem, k)
				break
			}
		}
	}
	c.mu.Unlock()
	if c.dir == "" {
		return
	}
	entries, err := os.ReadDir(c.dir)
	if err != nil {
		return
	}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		p := filepath.Join(c.dir, entry.Name())
		raw, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		var ce cacheEntry
		if json.Unmarshal(raw, &ce) != nil || ce.URL == "" {
			continue
		}
		for _, sub := range substrings {
			if sub != "" && strings.Contains(ce.URL, sub) {
				_ = os.Remove(p)
				break
			}
		}
	}
}
