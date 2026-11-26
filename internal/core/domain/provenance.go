package domain

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// Provenance source and confidence constants for key listing facts so agents
// never confuse structured PIK attributes with seller-written claims or treat
// missing data as negative values.
const (
	FieldSourceAttribute   = "structured_attribute"
	FieldSourceListing     = "listing_field"
	FieldSourceTitle       = "title"
	FieldSourceDescription = "description"
	FieldSourceMissing     = "missing"

	ConfidenceHigh   = "high"
	ConfidenceMedium = "medium"
	ConfidenceLow    = "low"
	ConfidenceNone   = "none"

	MissingFieldDisplay = "nije navedeno"
)

// FieldFact carries a value together with where it came from, parsing
// confidence, and explicit missingness.
type FieldFact struct {
	Value      any    `json:"value,omitempty"`
	Source     string `json:"source"`
	Confidence string `json:"confidence"`
	Missing    bool   `json:"missing"`
	Display    string `json:"display,omitempty"`
}

func missingFact() FieldFact {
	return FieldFact{
		Source:     FieldSourceMissing,
		Confidence: ConfidenceNone,
		Missing:    true,
		Display:    MissingFieldDisplay,
	}
}

var (
	batteryHealthPctRe = regexp.MustCompile(`(?i)\b(?:zdravlje\s+baterije|stanje\s+baterije|battery\s+health|kapacitet\s+baterije|bh)\s*[:=-]?\s*(\d{2,3})\s*%`)
	batteryBarePctRe   = regexp.MustCompile(`(?i)\bbaterij[ae]\s*[:=-]?\s*(\d{2,3})\s*%`)
	batteryMahRe       = regexp.MustCompile(`(?i)\b(\d{4,5})\s*mah\b`)
	warrantyNoRe       = regexp.MustCompile(`(?i)\b(?:bez\s+garancij[ae]|nema\s+garancij[eu]|garancija\s*[:=-]?\s*(?:ne|nema))\b`)
	warrantyDetailRe   = regexp.MustCompile(`(?i)\b(?:pisan[ae]\s+garancij[aeu]|garancija(?:\s+(?:do|jos|još|traje))?\s*[:=-]?\s*(?:\d{1,2}\s*(?:mjesec[ai]?|godin[aeu]?|mj\.?)|[a-zčćžšđ0-9./-]{2,20}))`)
)

// ExtractFieldFacts builds provenance-annotated facts for key decision fields
// from a search card and optional hydrated detail. Structured attributes are
// never overwritten by seller-written title/description text, and absent fields
// are marked missing=true ("nije navedeno").
func ExtractFieldFacts(ad Ad, detail *ListingDetail) map[string]FieldFact {
	catID := ad.CategoryID
	if catID == 0 && detail != nil {
		catID = detail.CategoryID
		if catID == 0 {
			catID = detail.Category.ID
		}
	}

	isTech := IsTechCategory(catID)
	if detail == nil && !isTech {
		return nil
	}

	facts := make(map[string]FieldFact, 8)
	var attrs map[string]any
	desc := ""
	if detail != nil {
		attrs = detail.TriStateAttributes()
		desc = detail.DescriptionText()
		if detail.ShortDescription != "" {
			if desc != "" {
				desc = StripHTML(detail.ShortDescription) + "\n" + desc
			} else {
				desc = StripHTML(detail.ShortDescription)
			}
		}
	}

	facts["condition"] = extractConditionFact(ad, detail, attrs)
	facts["warranty"] = extractWarrantyFact(attrs, ad.Title, desc)
	if detail != nil {
		facts["delivery"] = FieldFact{
			Value:      detail.HasDelivery(),
			Source:     FieldSourceListing,
			Confidence: ConfidenceHigh,
			Missing:    false,
		}
	}

	if isTech {
		var attrSpecs TechSpecs
		if detail != nil {
			applyTechDetailAttrs(&attrSpecs, detail)
		}
		var titleSpecs TechSpecs
		if ad.Title != "" {
			applyTechText(&titleSpecs, ad.Title)
		}
		var descSpecs TechSpecs
		if desc != "" {
			applyTechText(&descSpecs, desc)
		}

		facts["ram_gb"] = pickTechIntFact(attrSpecs.RAMGB, titleSpecs.RAMGB, descSpecs.RAMGB)
		facts["storage_gb"] = pickTechIntFact(attrSpecs.SSDGB, titleSpecs.SSDGB, descSpecs.SSDGB)
		facts["display_inch"] = pickTechFloatFact(attrSpecs.DisplayInch, titleSpecs.DisplayInch, descSpecs.DisplayInch)
		cpuFact := pickTechCPUFact(attrSpecs, titleSpecs, descSpecs)
		if !cpuFact.Missing || (catID != 31 && catID != 7 && catID != 754) {
			facts["cpu"] = cpuFact
		}
		facts["battery_health_pct"] = extractBatteryHealthFact(attrs, ad.Title, desc)
		facts["battery_mah"] = extractBatteryMahFact(attrs, ad.Title, desc)
	}

	return facts
}

func extractConditionFact(ad Ad, detail *ListingDetail, attrs map[string]any) FieldFact {
	state := strings.TrimSpace(ad.State)
	if detail != nil && strings.TrimSpace(detail.State) != "" {
		state = strings.TrimSpace(detail.State)
	}
	damaged := ""
	if attrs != nil {
		for _, k := range []string{"ostecen", "o-tecen"} {
			if v, ok := attrs[k]; ok && v != nil {
				if b, okB := v.(bool); okB && b {
					damaged = "oštećen"
				} else if s := stringFromAny(v); s != nil {
					damaged = *s
				}
			}
		}
	}
	if state != "" {
		val := state
		if damaged != "" {
			val = fmt.Sprintf("%s (%s)", state, damaged)
		}
		return FieldFact{
			Value:      val,
			Source:     FieldSourceListing,
			Confidence: ConfidenceHigh,
			Missing:    false,
		}
	}
	if detail != nil {
		if cond := ListingCondition(detail); cond != "" {
			return FieldFact{
				Value:      cond,
				Source:     FieldSourceAttribute,
				Confidence: ConfidenceHigh,
				Missing:    false,
			}
		}
	}
	return missingFact()
}

func extractWarrantyFact(attrs map[string]any, title, desc string) FieldFact {
	if attrs != nil {
		if v, ok := attrs["garancija"]; ok && v != nil {
			if s := stringFromAny(v); s != nil {
				return FieldFact{
					Value:      *s,
					Source:     FieldSourceAttribute,
					Confidence: ConfidenceHigh,
					Missing:    false,
				}
			}
			if b, okB := v.(bool); okB && b {
				return FieldFact{
					Value:      true,
					Source:     FieldSourceAttribute,
					Confidence: ConfidenceHigh,
					Missing:    false,
				}
			}
		}
	}
	for _, src := range []struct {
		text string
		name string
	}{
		{title, FieldSourceTitle},
		{desc, FieldSourceDescription},
	} {
		if src.text == "" {
			continue
		}
		if m := warrantyNoRe.FindString(src.text); m != "" {
			return FieldFact{
				Value:      strings.TrimSpace(m),
				Source:     src.name,
				Confidence: ConfidenceMedium,
				Missing:    false,
			}
		}
		if m := warrantyDetailRe.FindString(src.text); m != "" {
			return FieldFact{
				Value:      strings.TrimSpace(m),
				Source:     src.name,
				Confidence: ConfidenceMedium,
				Missing:    false,
			}
		}
	}
	return missingFact()
}

func extractBatteryHealthFact(attrs map[string]any, title, desc string) FieldFact {
	if attrs != nil {
		for _, key := range []string{"baterija", "zdravlje-baterije"} {
			if v, ok := attrs[key]; ok && v != nil {
				if n := intFromAny(v); n != nil && *n >= 1 && *n <= 100 {
					return FieldFact{
						Value:      *n,
						Source:     FieldSourceAttribute,
						Confidence: ConfidenceHigh,
						Missing:    false,
					}
				}
			}
		}
	}
	for _, src := range []struct {
		text string
		name string
	}{
		{title, FieldSourceTitle},
		{desc, FieldSourceDescription},
	} {
		if src.text == "" {
			continue
		}
		for _, re := range []*regexp.Regexp{batteryHealthPctRe, batteryBarePctRe} {
			if m := re.FindStringSubmatch(src.text); len(m) >= 2 {
				if pct, err := strconv.Atoi(m[1]); err == nil && pct >= 1 && pct <= 100 {
					return FieldFact{
						Value:      pct,
						Source:     src.name,
						Confidence: ConfidenceMedium,
						Missing:    false,
					}
				}
			}
		}
	}
	return missingFact()
}

func extractBatteryMahFact(attrs map[string]any, title, desc string) FieldFact {
	if attrs != nil {
		if v, ok := attrs["kapacitet-baterije-mah"]; ok && v != nil {
			if n := intFromAny(v); n != nil && *n > 0 {
				return FieldFact{
					Value:      *n,
					Source:     FieldSourceAttribute,
					Confidence: ConfidenceHigh,
					Missing:    false,
				}
			}
		}
	}
	for _, src := range []struct {
		text string
		name string
	}{
		{title, FieldSourceTitle},
		{desc, FieldSourceDescription},
	} {
		if src.text == "" {
			continue
		}
		if m := batteryMahRe.FindStringSubmatch(src.text); len(m) >= 2 {
			if mah, err := strconv.Atoi(m[1]); err == nil && mah >= 500 && mah <= 50000 {
				return FieldFact{
					Value:      mah,
					Source:     src.name,
					Confidence: ConfidenceMedium,
					Missing:    false,
				}
			}
		}
	}
	return missingFact()
}

func pickTechIntFact(attrVal, titleVal, descVal *int) FieldFact {
	if attrVal != nil {
		return FieldFact{Value: *attrVal, Source: FieldSourceAttribute, Confidence: ConfidenceHigh}
	}
	if titleVal != nil {
		return FieldFact{Value: *titleVal, Source: FieldSourceTitle, Confidence: ConfidenceMedium}
	}
	if descVal != nil {
		return FieldFact{Value: *descVal, Source: FieldSourceDescription, Confidence: ConfidenceMedium}
	}
	return missingFact()
}

func pickTechFloatFact(attrVal, titleVal, descVal *float64) FieldFact {
	if attrVal != nil {
		return FieldFact{Value: *attrVal, Source: FieldSourceAttribute, Confidence: ConfidenceHigh}
	}
	if titleVal != nil {
		return FieldFact{Value: *titleVal, Source: FieldSourceTitle, Confidence: ConfidenceMedium}
	}
	if descVal != nil {
		return FieldFact{Value: *descVal, Source: FieldSourceDescription, Confidence: ConfidenceMedium}
	}
	return missingFact()
}

func pickTechCPUFact(attrSpecs, titleSpecs, descSpecs TechSpecs) FieldFact {
	label := func(t TechSpecs) string {
		if t.CPUModel != "" {
			return t.CPUModel
		}
		if t.CPUTier != "" {
			return t.CPUTier
		}
		return t.CPUVendor
	}
	if v := label(attrSpecs); v != "" {
		return FieldFact{Value: v, Source: FieldSourceAttribute, Confidence: ConfidenceHigh}
	}
	if v := label(titleSpecs); v != "" {
		return FieldFact{Value: v, Source: FieldSourceTitle, Confidence: ConfidenceMedium}
	}
	if v := label(descSpecs); v != "" {
		return FieldFact{Value: v, Source: FieldSourceDescription, Confidence: ConfidenceMedium}
	}
	return missingFact()
}
