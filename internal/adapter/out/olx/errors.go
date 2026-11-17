package olx

import "github.com/mustafaGlobal/pik-mcp/internal/core/port"

// Sentinel errors for OLX API responses, aliased from port so inbound adapters
// can inspect them without coupling to this package.
var (
	// ErrRateLimited is returned when the OLX API returns 429 (Too Many Requests).
	ErrRateLimited = port.ErrRateLimited

	// ErrBlocked is returned when the OLX API returns 403 (Forbidden/Banned).
	ErrBlocked = port.ErrBlocked

	// ErrNotFound is returned when the OLX API returns 404.
	ErrNotFound = port.ErrNotFound

	// ErrServerError is returned when the OLX API returns 5xx.
	ErrServerError = port.ErrServerError

	// ErrCacheMiss is returned in --offline mode when the URL is not cached.
	ErrCacheMiss = port.ErrCacheMiss
)
