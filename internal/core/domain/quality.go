package domain

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// DataFlag is a data-quality warning about a listing, computed from its own
// fields (no extra requests).
type DataFlag struct {
	Code     string `json:"code"`
	Severity string `json:"severity"`
	Message  string `json:"message"`
}

// kmMentionRe finds mileage figures in description text: "315.000 km",
// "315 000 km", "315000km", "315k km". Only lowercase "km"/"Km" counts, so the
// currency "KM" never matches.
var kmMentionRe = regexp.MustCompile(`(?:^|[^\d.,])(\d{1,3}(?:[.,\s]\d{3})+|\d{4,7}|\d{2,3}\s?k)\s?(?:km|Km|kilometara|kilometra)\b`)

// kmMentions returns the mileage figures written in a description.
func kmMentions(text string) []int {
	var out []int
	for _, m := range kmMentionRe.FindAllStringSubmatch(text, -1) {
		raw := strings.TrimSpace(m[1])
		mult := 1
		if strings.HasSuffix(raw, "k") {
			raw = strings.TrimSpace(strings.TrimSuffix(raw, "k"))
			mult = 1000
		}
		digits := strings.Map(func(r rune) rune {
			if r >= '0' && r <= '9' {
				return r
			}
			return -1
		}, raw)
		n, err := strconv.Atoi(digits)
		if err != nil {
			continue
		}
		out = append(out, n*mult)
	}
	return out
}

// kmMismatchTolerance ignores small differences (rounding, a short drive).
const kmMismatchTolerance = 1000

// DataQualityFlags computes the data-quality flags of a listing detail.
func DataQualityFlags(d ListingDetail) []DataFlag {
	var flags []DataFlag
	attrs := d.TriStateAttributes()
	if field := floatFromAny(attrs["kilometra-a"]); field != nil && *field > 0 {
		maxMention := 0
		for _, n := range kmMentions(d.DescriptionText()) {
			if n > maxMention {
				maxMention = n
			}
		}
		if maxMention > int(*field)+kmMismatchTolerance {
			flags = append(flags, DataFlag{
				Code:     "km_mismatch",
				Severity: "warning",
				Message: fmt.Sprintf("description mentions %s km but the mileage field says %s km; the real mileage may be higher",
					groupThousands(int64(maxMention)), groupThousands(int64(*field))),
			})
		}
	}
	return flags
}
