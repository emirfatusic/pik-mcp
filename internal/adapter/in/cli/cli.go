package cli

import (
	"context"
	"fmt"
	"os"

	"github.com/alecthomas/kong"

	"github.com/mustafaGlobal/pik-mcp/internal/core/port"
)

// GreetCmd prints the greeting.
type GreetCmd struct{}

func (c *GreetCmd) Run(ctx context.Context, greeter port.Greeter) error {
	_, err := greeter.Greet(ctx)
	return err
}

// CLI is the kong command tree (inbound adapter). Commands receive
// core ports by injection — they never construct adapters themselves.
type CLI struct {
	Greet GreetCmd `cmd:"" default:"1" help:"Print the greeting."`
}

// Run parses args and executes the matched command. Returns process exit code.
func Run(ctx context.Context, args []string, greeter port.Greeter) int {
	var cli CLI
	parser, err := kong.New(&cli,
		kong.Name("pik"),
		kong.Description("OLX.ba CLI"),
		kong.UsageOnError(),
		kong.BindTo(greeter, (*port.Greeter)(nil)),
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
