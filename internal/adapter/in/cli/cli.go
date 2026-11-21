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
	"github.com/mustafaGlobal/pik-mcp/internal/version"
)

// TuiCmd starts the interactive terminal UI (Bubble Tea).
type TuiCmd struct{}

func (c *TuiCmd) Run(ctx context.Context, gateway port.OlxGateway) error {
	return tui.Run(ctx, gateway)
}

// CLI is the kong command tree (inbound adapter). Commands receive
// core ports by injection — they never construct adapters themselves.
type CLI struct {
	Profile     string           `name:"profile" env:"OLX_PROFILE" help:"Authentication profile name (default uses auth.json; named profiles use profiles/<name>.json)."`
	VersionFlag kong.VersionFlag `name:"version" help:"Print build version and exit."`

	Search     SearchCmd     `cmd:"" help:"Search listings."`
	Show       ShowCmd       `cmd:"" aliases:"listing,get" help:"Show the full detail of one or more listings (use --envelope for uniform JSON)."`
	Compare    CompareCmd    `cmd:"" help:"Compare 2 to 10 listings side by side."`
	Similar    SimilarCmd    `cmd:"" help:"Find and rank listings similar to a listing ID or URL."`
	Deals      DealsCmd      `cmd:"" help:"Find listings priced below the OLX market median."`
	Attributes AttributesCmd `cmd:"" help:"List validated filter attributes of a category."`
	Watch      WatchCmd      `cmd:"" help:"Save searches and emit new/price-changed/removed listings."`
	Categories CategoriesCmd `cmd:"" help:"List, search, or inspect categories."`
	Locations  LocationsCmd  `cmd:"" help:"List countries and their cantons."`
	Cities     CitiesCmd     `cmd:"" help:"List cities of a canton, all cities, or a city by ID."`
	Brands     BrandsCmd     `cmd:"" help:"List brands of a category."`
	Models     ModelsCmd     `cmd:"" help:"List models of a brand within a category."`
	Seller     SellerCmd     `cmd:"" help:"Browse active listings of a seller by username."`
	Me         MeCmd         `cmd:"" help:"Show authenticated OLX.ba user profile and credit balance."`
	MyListings MyListingsCmd `cmd:"" help:"List your own OLX.ba listings across active, finished, inactive, expired, or hidden states."`
	Limits     LimitsCmd     `cmd:"" help:"Show posting segment quotas and ad-refresh limits."`
	Listings   ListingsCmd   `cmd:"" help:"Create, update, publish, manage images, discount, sponsor, or delete your listings."`
	Login      LoginCmd      `cmd:"" help:"Sign in to OLX.ba interactively and save token to auth.json."`
	Logout     LogoutCmd     `cmd:"" help:"Sign out and remove the saved OLX.ba token."`
	Auth       AuthCmd       `cmd:"" help:"Inspect OLX.ba authentication status."`
	Completion CompletionCmd `cmd:"" help:"Generate shell completion scripts (bash, zsh, fish)."`
	Complete   CompleteCmd   `cmd:"" name:"__complete" hidden:"" passthrough:"" help:"Internal dynamic shell completion helper."`
	Version    VersionCmd    `cmd:"" help:"Print build version, commit, and build date."`
	Update     UpdateCmd     `cmd:"" help:"Check for updates or self-update the olx binary from GitHub Releases."`
	Mcp        mcp.McpCmd    `cmd:"" help:"Serve MCP (Model Context Protocol) over stdio for AI agents."`
	Tui        TuiCmd        `cmd:"" help:"Interactive TUI — search listings and manage the MCP server."`
}

// commands is the set of known subcommand names, used to detect when the
// first argument is a search keyword instead.
var commands = map[string]bool{
	"search": true, "show": true, "listing": true, "get": true, "compare": true, "similar": true, "deals": true, "attributes": true, "watch": true, "help": true,
	"categories": true, "locations": true,
	"cities": true, "brands": true, "models": true, "seller": true,
	"me": true, "my-listings": true, "limits": true, "listings": true,
	"login": true, "logout": true, "auth": true,
	"completion": true, "__complete": true,
	"version": true, "update": true,
	"mcp": true, "tui": true,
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

// normalizeArgs keeps the documented spellings working with kong's bool
// parser: --dedupe=off / --dedupe=on become --no-dedupe / --dedupe.
func normalizeArgs(args []string) []string {
	if len(args) > 1 && args[1] == "__complete" {
		return args
	}
	out := make([]string, 0, len(args))
	for i := 0; i < len(args); i++ {
		a := args[i]
		// `watch add --search "-c 18 ..."` would otherwise look like flags.
		if a == "--search" && i+1 < len(args) && strings.HasPrefix(args[i+1], "-") {
			out = append(out, "--search="+args[i+1])
			i++
			continue
		}
		switch strings.ToLower(a) {
		case "--dedupe=off", "--dedupe=false", "--dedupe=no", "--dedupe=0":
			out = append(out, "--no-dedupe")
		case "--dedupe=on", "--dedupe=true", "--dedupe=yes", "--dedupe=1":
			out = append(out, "--dedupe")
		default:
			out = append(out, a)
		}
	}
	return out
}

func bareProfileArg(args []string) (string, bool) {
	if len(args) == 3 && args[1] == "--profile" && !strings.HasPrefix(args[2], "-") {
		return args[2], true
	}
	if len(args) == 2 && strings.HasPrefix(args[1], "--profile=") {
		return strings.TrimPrefix(args[1], "--profile="), true
	}
	return "", false
}

// Run parses args and executes the matched command. Returns process exit code.
func Run(ctx context.Context, args []string, gateway port.OlxGateway, out io.Writer) int {
	// `pik` with no arguments (or only `--profile <name>`) launches the interactive TUI.
	if len(args) == 1 {
		if err := tui.Run(ctx, gateway); err != nil {
			fmt.Fprintf(os.Stderr, "error: %v\n", err)
			return 1
		}
		return 0
	}
	if profile, ok := bareProfileArg(args); ok {
		if err := port.ConfigureProfile(gateway, profile); err != nil {
			fmt.Fprintf(os.Stderr, "error: %v\n", err)
			return 1
		}
		if err := tui.Run(ctx, gateway); err != nil {
			fmt.Fprintf(os.Stderr, "error: %v\n", err)
			return 1
		}
		return 0
	}

	if len(args) == 2 && args[1] == "--version" {
		if _, err := fmt.Fprintln(out, version.String()); err != nil {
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
		kong.Vars{"version": version.String()},
		kong.Writers(out, os.Stderr),
		kong.BindTo(gateway, (*port.OlxGateway)(nil)),
		kong.BindTo(out, (*io.Writer)(nil)),
		kong.BindTo(ctx, (*context.Context)(nil)),
	)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		return 1
	}
	kctx, err := parser.Parse(normalizeArgs(defaultToSearch(args))[1:])
	parser.FatalIfErrorf(err)
	if cli.Profile != "" {
		if err := port.ConfigureProfile(gateway, cli.Profile); err != nil {
			fmt.Fprintf(os.Stderr, "error: %v\n", err)
			return 1
		}
	}
	if err := kctx.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		return 1
	}
	return 0
}
