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

// FormatMoney renders an amount without locale grouping. currency is KM or
// EUR; the value is converted when necessary.
func FormatMoney(amountKM float64, currency string) string {
	if currency == CurrencyEUR {
		return fmt.Sprintf("%.2f EUR", KMToEUR(amountKM))
	}
	return fmt.Sprintf("%.0f KM", amountKM)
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
