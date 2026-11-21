package service

import (
	"context"
	"fmt"
	"strings"

	"github.com/mustafaGlobal/pik-mcp/internal/core/domain"
	"github.com/mustafaGlobal/pik-mcp/internal/core/port"
)

// DerivedFilterInput carries high-level typed filters (year, km, power, fuel,
// transmission) that map to server attributes when available on a category and
// fall back to client-side filtering otherwise.
type DerivedFilterInput struct {
	Fuel         string
	Transmission string
	MinYear      *int
	MaxYear      *int
	MinKM        *int
	MaxKM        *int
	MinPower     *int
	MaxPower     *int
	MinRAMGB     *int
	MaxRAMGB     *int
	MinSSDGB     *int
	CPU          string
	MinCPUGen    *int
	RAMType      string
}

// HasAny reports whether any server-mappable derived filter field is set.
func (d DerivedFilterInput) HasAny() bool {
	return d.Fuel != "" || d.Transmission != "" ||
		d.MinYear != nil || d.MaxYear != nil ||
		d.MinKM != nil || d.MaxKM != nil ||
		d.MinPower != nil || d.MaxPower != nil
}

// TechFilterReports returns client-side FilterReport entries for derived tech filters.
func (d DerivedFilterInput) TechFilterReports() []domain.FilterReport {
	var reports []domain.FilterReport
	if d.MinRAMGB != nil || d.MaxRAMGB != nil {
		from, to := "", ""
		if d.MinRAMGB != nil {
			from = fmt.Sprint(*d.MinRAMGB)
		}
		if d.MaxRAMGB != nil {
			to = fmt.Sprint(*d.MaxRAMGB)
		}
		reports = append(reports, domain.FilterReport{
			Name: "ram_gb", Value: strings.Trim(from+"-"+to, "-"), Kind: "number",
			Source: domain.FilterClient, Applied: true, Note: "derived from title/detail",
		})
	}
	if d.MinSSDGB != nil {
		reports = append(reports, domain.FilterReport{
			Name: "min_ssd_gb", Value: fmt.Sprint(*d.MinSSDGB), Kind: "number",
			Source: domain.FilterClient, Applied: true, Note: "derived from title/detail",
		})
	}
	if strings.TrimSpace(d.CPU) != "" {
		reports = append(reports, domain.FilterReport{
			Name: "cpu", Value: strings.TrimSpace(d.CPU), Kind: "text",
			Source: domain.FilterClient, Applied: true, Note: "derived from title/detail",
		})
	}
	if d.MinCPUGen != nil {
		reports = append(reports, domain.FilterReport{
			Name: "min_cpu_gen", Value: fmt.Sprint(*d.MinCPUGen), Kind: "number",
			Source: domain.FilterClient, Applied: true, Note: "derived from title/detail",
		})
	}
	if strings.TrimSpace(d.RAMType) != "" {
		reports = append(reports, domain.FilterReport{
			Name: "ram_type", Value: strings.TrimSpace(d.RAMType), Kind: "enum",
			Source: domain.FilterClient, Applied: true, Note: "derived from title/detail",
		})
	}
	return reports
}

// CanonicalFuel normalises common Bosnian and English fuel names to OLX values.
func CanonicalFuel(s string) string {
	return domain.CanonicalFuel(s)
}

// CanonicalTransmission normalises manual/automatic transmission aliases to OLX values.
func CanonicalTransmission(s string) string {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "manual", "manuelni", "manuel":
		return "Manuelni"
	case "automatic", "automatik", "auto":
		return "Automatik"
	}
	return s
}

// ResolvedCategoryFilters holds the output of resolving explicit --attr specs
// and derived typed filters against a category's attribute schema.
type ResolvedCategoryFilters struct {
	ServerAttrs      []domain.AttributeFilter
	ClientAttrChecks []domain.AttributeFilter
	NeedDetails      bool
	Reports          []domain.FilterReport
	AttrSet          domain.AttributeSet
	HaveSet          bool
}

// ResolveCategoryFilters validates explicit attrSpecs (which require a single
// categoryID) and maps derived filters to server/client attribute filters.
func ResolveCategoryFilters(
	ctx context.Context,
	gateway port.OlxGateway,
	categoryID *int,
	attrSpecs []string,
	derived DerivedFilterInput,
	onWarn func(string),
) (ResolvedCategoryFilters, error) {
	var out ResolvedCategoryFilters
	out.Reports = append(out.Reports, derived.TechFilterReports()...)
	needAttrs := len(attrSpecs) > 0 || derived.HasAny()
	if !needAttrs {
		return out, nil
	}

	if categoryID == nil {
		if len(attrSpecs) > 0 {
			return out, fmt.Errorf("--attr requires --category (-c) so the attribute codes can be validated")
		}
		if derived.Transmission != "" || derived.MinPower != nil || derived.MaxPower != nil {
			out.NeedDetails = true
		}
	} else {
		attrs, err := gateway.CategoryAttributes(ctx, *categoryID)
		if err != nil {
			if len(attrSpecs) > 0 {
				return out, fmt.Errorf("loading attributes of category %d: %w", *categoryID, err)
			}
			if onWarn != nil {
				onWarn(fmt.Sprintf("warning: could not load attributes (%v); filtering derived fields on the client", err))
			}
			out.NeedDetails = true
		} else {
			out.AttrSet = domain.AttributeSetFor(*categoryID, attrs)
			out.HaveSet = true
		}
	}

	var resolvedServer []domain.AttributeFilter
	addFilter := func(f domain.AttributeFilter) {
		isFreeString := f.Descriptor.Type == "string" && len(f.Descriptor.Values) == 0
		if f.Descriptor.Filterable && !isFreeString {
			resolvedServer = append(resolvedServer, f)
		}
		if f.NeedsClientCheck() {
			out.ClientAttrChecks = append(out.ClientAttrChecks, f)
			out.NeedDetails = true
			if !f.Descriptor.Filterable || isFreeString {
				out.Reports = append(out.Reports, domain.FilterReport{
					Name: f.Descriptor.Code, Value: strings.Join(f.Values, ","), Kind: f.Descriptor.Type,
					Source: domain.FilterClient, Applied: true, Note: "client-side over hydrated details",
				})
			}
		}
	}
	clientOnly := func(name, value, kind, note string) {
		out.Reports = append(out.Reports, domain.FilterReport{
			Name: name, Value: value, Kind: kind, Source: domain.FilterClient, Applied: true, Note: note,
		})
	}

	if len(attrSpecs) > 0 {
		fs, err := domain.ResolveAttributeSpecs(out.AttrSet, attrSpecs)
		if err != nil {
			return out, err
		}
		for _, f := range fs {
			addFilter(f)
		}
	}

	derivedServer := func(code, spec string) (bool, error) {
		if !out.HaveSet {
			return false, nil
		}
		d, ok := out.AttrSet.Find(code)
		if !ok || !d.Filterable {
			return false, nil
		}
		f, err := domain.ResolveAttributeSpec(out.AttrSet, spec)
		if err != nil {
			return false, err
		}
		addFilter(f)
		return true, nil
	}

	if derived.Fuel != "" {
		fuel := domain.CanonicalFuelList(derived.Fuel)
		server, err := derivedServer("gorivo", "gorivo:"+fuel)
		if err != nil {
			return out, err
		}
		if !server {
			clientOnly("fuel", fuel, "enum", "attribute not server-filterable")
		}
	}
	if derived.Transmission != "" {
		gear := CanonicalTransmission(derived.Transmission)
		server, err := derivedServer("transmisija", "transmisija:"+gear)
		if err != nil {
			return out, err
		}
		if !server {
			out.NeedDetails = true
			clientOnly("transmission", gear, "enum", "client-side over hydrated details")
		}
	}

	addRange := func(code string, minVal, maxVal *int, needDetail bool) error {
		if minVal == nil && maxVal == nil {
			return nil
		}
		from, to := "", ""
		if minVal != nil {
			from = fmt.Sprint(*minVal)
		}
		if maxVal != nil {
			to = fmt.Sprint(*maxVal)
		}
		value := strings.Trim(from+"-"+to, "-")
		spec := fmt.Sprintf("%s:%s-%s", code, from, to)
		server, err := derivedServer(code, spec)
		if err != nil {
			return err
		}
		if !server {
			if needDetail {
				out.NeedDetails = true
			}
			clientOnly(code, value, "number", "attribute not server-filterable")
		}
		return nil
	}
	if err := addRange("godiste", derived.MinYear, derived.MaxYear, false); err != nil {
		return out, err
	}
	if err := addRange("kilometra-a", derived.MinKM, derived.MaxKM, false); err != nil {
		return out, err
	}
	if err := addRange("kilovata-kw", derived.MinPower, derived.MaxPower, true); err != nil {
		return out, err
	}

	if len(resolvedServer) > 0 {
		out.ServerAttrs = domain.MergeAttributeFilters(resolvedServer)
		for _, f := range out.ServerAttrs {
			note := ""
			if f.StrictMin || f.StrictMax {
				note = "strict bound enforced client-side"
			}
			out.Reports = append(out.Reports, domain.FilterReport{
				Name: f.Descriptor.Code, Value: strings.Join(f.Values, ","), Kind: f.Descriptor.Type,
				Source: domain.FilterServer, Applied: true, Note: note,
			})
		}
	}

	return out, nil
}
