package cli

import (
	"context"
	"fmt"
	"os"

	"github.com/mustafaGlobal/pik-mcp/internal/core/port"
)

// CLI is an inbound (driving) adapter that invokes the core through ports.
type CLI struct {
	greeter port.Greeter
}

func New(greeter port.Greeter) *CLI {
	return &CLI{greeter: greeter}
}

// Run executes the root command. Returns process exit code.
func (c *CLI) Run(ctx context.Context, args []string) int {
	if len(args) > 1 {
		fmt.Fprintf(os.Stderr, "usage: %s\n", args[0])
		return 2
	}
	if _, err := c.greeter.Greet(ctx); err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		return 1
	}
	return 0
}
