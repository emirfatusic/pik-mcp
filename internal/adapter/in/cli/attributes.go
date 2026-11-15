package cli

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"
	"text/tabwriter"

	"github.com/mustafaGlobal/pik-mcp/internal/core/domain"
	"github.com/mustafaGlobal/pik-mcp/internal/core/port"
)

// AttributesCmd lists the validated filter descriptors of a category.
type AttributesCmd struct {
	OutputFlags `embed:""`
	HTTPFlags   `embed:""`
	Category    int    `arg:"" help:"Category ID (see 'olx categories')."`
	Attribute   string `arg:"" optional:"" help:"Optional attribute code to inspect in full."`
}

func (c *AttributesCmd) Run(ctx context.Context, gateway port.OlxGateway, out io.Writer) error {
	port.Configure(gateway, c.HTTPFlags.options())
	attrs, err := gateway.CategoryAttributes(ctx, c.Category)
	if err != nil {
		return err
	}
	set := domain.AttributeSetFor(c.Category, attrs)
	descriptors := set.Descriptors
	if c.Attribute != "" {
		var matched []domain.AttributeDescriptor
		for _, d := range set.Descriptors {
			if strings.EqualFold(d.Code, c.Attribute) {
				matched = append(matched, d)
				break
			}
		}
		if len(matched) == 0 {
			codes := make([]string, 0, len(set.Descriptors))
			for _, d := range set.Descriptors {
				codes = append(codes, d.Code)
			}
			return fmt.Errorf("unknown attribute %q for category %d (valid: %s)", c.Attribute, c.Category, strings.Join(codes, ", "))
		}
		descriptors = matched
	}

	t, err := openOutput(c.OutputFlags, out)
	if err != nil {
		return err
	}
	defer t.close()
	if err := rejectTabular(t, "olx attributes"); err != nil {
		return err
	}

	if !t.human {
		if len(t.fields) == 0 {
			if t.format == "jsonl" {
				return writeJSONLines(t.w, descriptors)
			}
			return writeJSONDoc(t.w, descriptors, true)
		}
		projected := make([]map[string]any, 0, len(descriptors))
		for _, d := range descriptors {
			m, err := project(d, t.fields)
			if err != nil {
				return err
			}
			projected = append(projected, m)
		}
		if t.format == "jsonl" {
			return writeJSONLines(t.w, projected)
		}
		return writeJSONDoc(t.w, projected, true)
	}

	if c.Attribute != "" {
		d := descriptors[0]
		fmt.Fprintf(t.w, "Code:       %s\nName:       %s\nType:       %s\nFilterable: %v\n", d.Code, d.Name, d.Type, d.Filterable)
		if len(d.Values) > 0 {
			fmt.Fprintf(t.w, "Values (%d):\n", len(d.Values))
			for _, v := range d.Values {
				fmt.Fprintf(t.w, "  %s\n", v)
			}
		} else if d.Type == "number" && d.Min != nil && d.Max != nil {
			fmt.Fprintf(t.w, "Range:      %g..%g\n", *d.Min, *d.Max)
		}
		return nil
	}

	full := c.Wide
	truncated := false
	tw := tabwriter.NewWriter(t.w, 0, 4, 2, ' ', 0)
	fmt.Fprintln(tw, "CODE\tNAME\tTYPE\tVALUES / RANGE\tFILTERABLE")
	for _, d := range descriptors {
		vals := ""
		switch {
		case len(d.Values) > 0:
			vals = strings.Join(d.Values, ", ")
		case d.Type == "number" && d.Min != nil && d.Max != nil:
			vals = fmt.Sprintf("%g..%g", *d.Min, *d.Max)
		}
		display := vals
		if !full {
			display = truncate(vals, 60)
			if display != vals {
				truncated = true
			}
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%v\n", d.Code, d.Name, d.Type, display, d.Filterable)
	}
	tw.Flush()
	if truncated {
		fmt.Fprintf(os.Stderr, "note: values truncated; use --wide, --json, or 'olx attributes %d <code>' for full values\n", c.Category)
	}
	return nil
}
