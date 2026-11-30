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
// "315 000 km", "315000km", "315k km". Only lowercase "km" counts, so the
// currency ("KM", "Km") never matches.
var kmMentionRe = regexp.MustCompile(`(?:^|[^\d.,])(\d{1,3}(?:[.,\s]\d{3})+|\d{4,7}|\d{2,3}\s?k)\s?(?:km|kilometara|kilometra)\b`)

// kmFutureCues mark figures that are limits, not driven mileage (warranty,
// next service, service intervals).
var kmFutureCues = []string{"garanc", "sljede", "slijede", "svakih", "do "}

// kmMentions returns the mileage figures written in a description.
func kmMentions(text string) []int {
	var out []int
	for _, idx := range kmMentionRe.FindAllStringSubmatchIndex(text, -1) {
		window := strings.ToLower(text[max(0, idx[0]-30):min(len(text), idx[1]+15)])
		skip := false
		for _, cue := range kmFutureCues {
			if strings.Contains(window, cue) {
				skip = true
				break
			}
		}
		if skip {
			continue
		}
		raw := strings.TrimSpace(text[idx[2]:idx[3]])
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
	if f := bodyTypeFlag(d, attrs); f != nil {
		flags = append(flags, *f)
	}
	return flags
}

// wagonOnlyModels lists car variants built only as a wagon (PIK body type
// "Karavan"). Names are matched against the model name, then the title.
var wagonOnlyModels = []string{
	"octavia scout", "superb scout",
	"a4 allroad", "a6 allroad",
	"passat alltrack", "golf alltrack",
	"v60 cross country", "v90 cross country",
}

// bodyTypeFlag reports a body type that contradicts the model.
func bodyTypeFlag(d ListingDetail, attrs map[string]any) *DataFlag {
	body, _ := attrs["tip"].(string)
	body = strings.TrimSpace(body)
	if body == "" || strings.EqualFold(body, "Karavan") {
		return nil
	}
	for _, src := range []string{d.Model.Name, d.Title} {
		norm := NormaliseText(src)
		for _, variant := range wagonOnlyModels {
			if strings.Contains(norm, NormaliseText(variant)) {
				return &DataFlag{
					Code:     "body_type_inconsistent",
					Severity: "warning",
					Message: fmt.Sprintf("%s is only built as a wagon (Karavan) but the listing says %s; check the model or body type",
						variantDisplay(src, variant), body),
				}
			}
		}
	}
	return nil
}

// variantDisplay returns the variant as written in src when possible.
func variantDisplay(src, variant string) string {
	if i := strings.Index(strings.ToLower(src), variant); i >= 0 {
		return src[i : i+len(variant)]
	}
	return variant
}
