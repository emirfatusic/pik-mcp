package olx

import "github.com/mustafaGlobal/pik-mcp/internal/core/port"

// APIError is an alias to port.APIError for convenience inside this package.
type APIError = port.APIError

// Sentinel errors for OLX API responses, aliased from port so inbound adapters
// can inspect them without coupling to this package.
var (
	// ErrUnauthorized is returned when authentication is missing or rejected (401).
	ErrUnauthorized = port.ErrUnauthorized

	// ErrRateLimited is returned when the OLX API returns 429 (Too Many Requests).
	ErrRateLimited = port.ErrRateLimited

	// ErrBlocked is returned when the OLX API returns 403 (Forbidden/Banned).
	ErrBlocked = port.ErrBlocked

	// ErrNotFound is returned when the OLX API returns 404.
	ErrNotFound = port.ErrNotFound

	// ErrValidation is returned when the OLX API returns 422 (Unprocessable Entity).
	ErrValidation = port.ErrValidation

	// ErrServerError is returned when the OLX API returns 5xx.
	ErrServerError = port.ErrServerError

	// ErrTimeout is returned when a request exceeds the configured timeout.
	ErrTimeout = port.ErrTimeout

	// ErrCacheMiss is returned in --offline mode when the URL is not cached.
	ErrCacheMiss = port.ErrCacheMiss
)
