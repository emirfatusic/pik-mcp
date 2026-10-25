package cli

import (
	"context"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"

	"github.com/mustafaGlobal/pik-mcp/internal/core/domain"
	"github.com/mustafaGlobal/pik-mcp/internal/core/port"
)

// AttributesCmd lists the validated filter descriptors of a category.
type AttributesCmd struct {
	OutputFlags `embed:""`
	Category    int `arg:"" help:"Category ID (see 'olx categories')."`
}

func (c *AttributesCmd) Run(ctx context.Context, gateway port.OlxGateway, out io.Writer) error {
	attrs, err := gateway.CategoryAttributes(ctx, c.Category)
	if err != nil {
		return err
	}
	set := domain.AttributeSetFor(c.Category, attrs)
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
				return writeJSONLines(t.w, set.Descriptors)
			}
			return writeJSONDoc(t.w, set.Descriptors, true)
		}
		projected := make([]map[string]any, 0, len(set.Descriptors))
		for _, d := range set.Descriptors {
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

	tw := tabwriter.NewWriter(t.w, 0, 4, 2, ' ', 0)
	fmt.Fprintln(tw, "CODE\tNAME\tTYPE\tVALUES / RANGE\tFILTERABLE")
	for _, d := range set.Descriptors {
		vals := ""
		switch {
		case len(d.Values) > 0:
			vals = strings.Join(d.Values, ", ")
		case d.Type == "number" && d.Min != nil && d.Max != nil:
			vals = fmt.Sprintf("%g..%g", *d.Min, *d.Max)
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%v\n", d.Code, d.Name, d.Type, truncate(vals, 60), d.Filterable)
	}
	tw.Flush()
	return nil
}
