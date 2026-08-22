package cli

import (
	"context"
	"fmt"
	"io"
	"os"

	"github.com/alecthomas/kong"

	"github.com/mustafaGlobal/pik-mcp/internal/core/port"
)

// CLI is the kong command tree (inbound adapter). Commands receive
// core ports by injection — they never construct adapters themselves.
type CLI struct {
	Search     SearchCmd     `cmd:"" help:"Search listings."`
	Categories CategoriesCmd `cmd:"" help:"List the category tree."`
	Locations  LocationsCmd  `cmd:"" help:"List countries and their cantons."`
	Cities     CitiesCmd     `cmd:"" help:"List cities of a canton."`
	Brands     BrandsCmd     `cmd:"" help:"List brands of a category."`
	Models     ModelsCmd     `cmd:"" help:"List models of a brand within a category."`
}

// Run parses args and executes the matched command. Returns process exit code.
func Run(ctx context.Context, args []string, gateway port.OlxGateway, out io.Writer) int {
	var cli CLI
	parser, err := kong.New(&cli,
		kong.Name("pik"),
		kong.Description("OLX.ba CLI — search listings from the terminal."),
		kong.UsageOnError(),
		kong.BindTo(gateway, (*port.OlxGateway)(nil)),
		kong.BindTo(out, (*io.Writer)(nil)),
		kong.BindTo(ctx, (*context.Context)(nil)),
	)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		return 1
	}
	kctx, err := parser.Parse(args[1:])
	parser.FatalIfErrorf(err)
	if err := kctx.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		return 1
	}
	return 0
}
