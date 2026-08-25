package cli

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/alecthomas/kong"

	"github.com/mustafaGlobal/pik-mcp/internal/adapter/in/mcp"
	"github.com/mustafaGlobal/pik-mcp/internal/adapter/in/tui"
	"github.com/mustafaGlobal/pik-mcp/internal/core/port"
)

// TuiCmd starts the interactive terminal UI (Bubble Tea).
type TuiCmd struct{}

func (c *TuiCmd) Run(ctx context.Context, gateway port.OlxGateway) error {
	return tui.Run(ctx, gateway)
}

// CLI is the kong command tree (inbound adapter). Commands receive
// core ports by injection — they never construct adapters themselves.
type CLI struct {
	Search     SearchCmd     `cmd:"" help:"Search listings."`
	Categories CategoriesCmd `cmd:"" help:"List the category tree."`
	Locations  LocationsCmd  `cmd:"" help:"List countries and their cantons."`
	Cities     CitiesCmd     `cmd:"" help:"List cities of a canton."`
	Brands     BrandsCmd     `cmd:"" help:"List brands of a category."`
	Models     ModelsCmd     `cmd:"" help:"List models of a brand within a category."`
	Mcp        mcp.McpCmd    `cmd:"" help:"Serve MCP (Model Context Protocol) over stdio for AI agents."`
	Tui        TuiCmd        `cmd:"" help:"Interactive TUI — search listings and manage the MCP server."`
}

// commands is the set of known subcommand names, used to detect when the
// first argument is a search keyword instead.
var commands = map[string]bool{
	"search": true, "categories": true, "locations": true,
	"cities": true, "brands": true, "models": true, "mcp": true, "tui": true,
}

// defaultToSearch rewrites `pik <keyword> ...` to `pik search <keyword> ...`
// when the first argument is neither a flag nor a known command.
func defaultToSearch(args []string) []string {
	if len(args) < 2 {
		return args
	}
	if first := args[1]; strings.HasPrefix(first, "-") || commands[first] {
		return args
	}
	return append([]string{args[0], "search"}, args[1:]...)
}

// Run parses args and executes the matched command. Returns process exit code.
func Run(ctx context.Context, args []string, gateway port.OlxGateway, out io.Writer) int {
	// `pik` with no arguments launches the interactive TUI.
	if len(args) == 1 {
		if err := tui.Run(ctx, gateway); err != nil {
			fmt.Fprintf(os.Stderr, "error: %v\n", err)
			return 1
		}
		return 0
	}

	var cli CLI
	parser, err := kong.New(&cli,
		kong.Name("pik"),
		kong.Description("OLX.ba CLI — search listings from the terminal.\n\n`pik` launches the interactive TUI; `pik <keyword>` is shorthand for `pik search <keyword>`."),
		kong.UsageOnError(),
		kong.BindTo(gateway, (*port.OlxGateway)(nil)),
		kong.BindTo(out, (*io.Writer)(nil)),
		kong.BindTo(ctx, (*context.Context)(nil)),
	)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		return 1
	}
	kctx, err := parser.Parse(defaultToSearch(args)[1:])
	parser.FatalIfErrorf(err)
	if err := kctx.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		return 1
	}
	return 0
}
