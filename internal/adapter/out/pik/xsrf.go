package pik

import (
	"crypto/rand"
	"encoding/base64"
)

// generateXSRFToken generates a random token for the x-xsrf-token header.
// The PIK API expects the header to be present; its value is not validated
// against a cookie for read-only endpoints.
func generateXSRFToken() string {
	b := make([]byte, 40)
	if _, err := rand.Read(b); err != nil {
		return ""
	}
	return base64.URLEncoding.EncodeToString(b)
}
