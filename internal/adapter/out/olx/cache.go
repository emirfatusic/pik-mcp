package olx

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"time"
)

// responseCache stores raw response bodies keyed by URL. It is intentionally
// tiny: one JSON file per request, atomic rename on write, no eviction.
type responseCache struct {
	dir string
}

type cacheEntry struct {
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
	if c == nil || c.dir == "" {
		return nil, false
	}
	raw, err := os.ReadFile(c.path(url))
	if err != nil {
		return nil, false
	}
	var e cacheEntry
	if err := json.Unmarshal(raw, &e); err != nil {
		return nil, false
	}
	if ttl > 0 && time.Since(e.FetchedAt) > ttl {
		return nil, false
	}
	return e.Body, true
}

func (c *responseCache) put(url string, body []byte) {
	if c == nil || c.dir == "" {
		return
	}
	if err := os.MkdirAll(c.dir, 0o700); err != nil {
		return
	}
	raw, err := json.Marshal(cacheEntry{FetchedAt: time.Now(), Body: body})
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
