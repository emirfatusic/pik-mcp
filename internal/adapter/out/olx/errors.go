package olx

import "errors"

// Sentinel errors for OLX API responses.
var (
	// ErrRateLimited is returned when the OLX API returns 429 (Too Many Requests).
	ErrRateLimited = errors.New("rate limited by OLX API")

	// ErrBlocked is returned when the OLX API returns 403 (Forbidden/Banned).
	ErrBlocked = errors.New("blocked by OLX API")

	// ErrNotFound is returned when the OLX API returns 404.
	ErrNotFound = errors.New("resource not found on OLX API")

	// ErrServerError is returned when the OLX API returns 5xx.
	ErrServerError = errors.New("OLX API server error")

	// ErrCacheMiss is returned in --offline mode when the URL is not cached.
	ErrCacheMiss = errors.New("no cached response")
)
