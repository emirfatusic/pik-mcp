package olx

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// responseCache stores raw response bodies keyed by URL. It is intentionally
// tiny: one JSON file per request, atomic rename on write, no eviction.
type responseCache struct {
	dir string
}

type cacheEntry struct {
	URL       string    `json:"url,omitempty"`
	FetchedAt time.Time `json:"fetched_at"`
	Body      []byte    `json:"body"`
}

func newResponseCache(dir string, disabled bool) *responseCache {
	if disabled {
		return &responseCache{}
	}
	if dir == "" {
		if base, err := os.UserCacheDir(); err == nil {
			dir = filepath.Join(base, "olx-ba", "http")
		}
	}
	return &responseCache{dir: dir}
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
	if c == nil || c.dir == "" {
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
	return e.Body, e.FetchedAt, true
}

func (c *responseCache) put(url string, body []byte) {
	if c == nil || c.dir == "" {
		return
	}
	if err := os.MkdirAll(c.dir, 0o700); err != nil {
		return
	}
	raw, err := json.Marshal(cacheEntry{URL: url, FetchedAt: time.Now(), Body: body})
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
	if c == nil || c.dir == "" || url == "" {
		return
	}
	_ = os.Remove(c.path(url))
}

// deleteMatching removes cached entries whose recorded URL contains any of the
// given substrings. Entries without a recorded URL are left intact.
func (c *responseCache) deleteMatching(substrings ...string) {
	if c == nil || c.dir == "" || len(substrings) == 0 {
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
