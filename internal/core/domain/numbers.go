package domain

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
)

// Fixed exchange rate used by OLX.ba: 1 EUR = 1.95583 KM.
const KMPerEUR = 1.95583

// CurrencyKM and CurrencyEUR are the two display currencies.
const (
	CurrencyKM  = "KM"
	CurrencyEUR = "EUR"
)

// KMToEUR converts convertible marks to euro.
func KMToEUR(km float64) float64 { return km / KMPerEUR }

// EURToKM converts euro to convertible marks.
func EURToKM(eur float64) float64 { return eur * KMPerEUR }

// RoundKM rounds a converted amount to the nearest whole KM, matching the
// budget sugar documented in the feature request.
func RoundKM(km float64) int { return int(math.Round(km)) }

// FormatMoney renders an amount for the human output. KM uses Bosnian
// thousands grouping (1.850 KM); JSON never uses this function.
func FormatMoney(amountKM float64, currency string) string {
	if currency == CurrencyEUR {
		return fmt.Sprintf("%.2f EUR", KMToEUR(amountKM))
	}
	return groupThousands(int64(math.Round(amountKM))) + " KM"
}

func groupThousands(n int64) string {
	neg := n < 0
	if neg {
		n = -n
	}
	s := strconv.FormatInt(n, 10)
	var parts []string
	for len(s) > 3 {
		parts = append([]string{s[len(s)-3:]}, parts...)
		s = s[:len(s)-3]
	}
	parts = append([]string{s}, parts...)
	out := strings.Join(parts, ".")
	if neg {
		return "-" + out
	}
	return out
}

// FormatAmount renders just the number in the requested currency.
func FormatAmount(amountKM float64, currency string) string {
	if currency == CurrencyEUR {
		return fmt.Sprintf("%.2f", KMToEUR(amountKM))
	}
	return fmt.Sprintf("%.0f", amountKM)
}

func parseNumber(s string) (float64, bool) {
	s = strings.TrimSpace(strings.ReplaceAll(s, ",", "."))
	f, err := strconv.ParseFloat(s, 64)
	return f, err == nil
}

// ParseAgeDuration parses durations such as 7d, 12h, 30m (time.ParseDuration
// does not understand days).
func ParseAgeDuration(s string) (time.Duration, error) {
	s = strings.TrimSpace(strings.ToLower(s))
	if strings.HasSuffix(s, "d") {
		days, err := strconv.ParseFloat(strings.TrimSuffix(s, "d"), 64)
		if err != nil {
			return 0, fmt.Errorf("invalid duration %q", s)
		}
		return time.Duration(days * 24 * float64(time.Hour)), nil
	}
	return time.ParseDuration(s)
}

// RelativeAge formats an RFC3339 timestamp as a compact human-readable age
// relative to now (e.g. "<1h", "3h", "2d", "4m", "1y"). Returns ("", false)
// when createdAt is empty or cannot be parsed.
func RelativeAge(createdAt string, now time.Time) (string, bool) {
	createdAt = strings.TrimSpace(createdAt)
	if createdAt == "" {
		return "", false
	}
	t, err := time.Parse(time.RFC3339, createdAt)
	if err != nil {
		return "", false
	}
	return FormatDurationAge(now.Sub(t)), true
}

// FormatDurationAge formats d as a compact relative age ("<1h", "3h", "2d",
// "4m", "1y"). Negative durations (future/clock-skew timestamps) clamp to "<1h".
func FormatDurationAge(d time.Duration) string {
	if d < time.Hour {
		return "<1h"
	}
	if d < 24*time.Hour {
		return fmt.Sprintf("%dh", int(d/time.Hour))
	}
	days := int(d / (24 * time.Hour))
	if days < 30 {
		return fmt.Sprintf("%dd", days)
	}
	if days < 365 {
		return fmt.Sprintf("%dm", days/30)
	}
	return fmt.Sprintf("%dy", days/365)
}
