package domain

import (
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

var reArtikalPath = regexp.MustCompile(`(?:^|/)artikal/(\d+)(?:[/?#]|$)`)

// ParseListingID extracts a positive numeric listing ID from either a bare
// integer ("79571154") or an OLX.ba article URL
// ("https://olx.ba/artikal/79571154", "https://olx.ba/artikal/79571154/slug").
func ParseListingID(raw string) (int, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return 0, fmt.Errorf("empty listing ID or URL")
	}
	if id, err := strconv.Atoi(s); err == nil {
		if id <= 0 {
			return 0, fmt.Errorf("invalid listing ID %q: must be positive", raw)
		}
		return id, nil
	}

	// Accept scheme-less olx.ba/artikal/<id> as well as full http(s) URLs.
	candidate := s
	if !strings.Contains(candidate, "://") && strings.Contains(strings.ToLower(candidate), "olx.ba/") {
		candidate = "https://" + candidate
	}
	if u, err := url.Parse(candidate); err == nil && (u.Scheme != "" || strings.HasPrefix(u.Path, "/artikal/")) {
		if u.Host != "" && !strings.Contains(strings.ToLower(u.Host), "olx.ba") {
			return 0, fmt.Errorf("unsupported URL host %q (expected olx.ba)", u.Host)
		}
		if m := reArtikalPath.FindStringSubmatch(u.Path); len(m) == 2 {
			id, err := strconv.Atoi(m[1])
			if err == nil && id > 0 {
				return id, nil
			}
		}
	}
	if m := reArtikalPath.FindStringSubmatch(s); len(m) == 2 {
		id, err := strconv.Atoi(m[1])
		if err == nil && id > 0 {
			return id, nil
		}
	}
	return 0, fmt.Errorf("invalid listing ID or OLX URL %q", raw)
}
