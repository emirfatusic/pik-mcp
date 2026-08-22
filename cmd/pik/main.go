package main

import (
	"context"
	"os"

	"github.com/mustafaGlobal/pik-mcp/internal/adapter/in/cli"
	"github.com/mustafaGlobal/pik-mcp/internal/adapter/out/olx"
)

// main is the composition root: wire adapters to the core via ports.
func main() {
	gateway := olx.NewClient()

	os.Exit(cli.Run(context.Background(), os.Args, gateway, os.Stdout))
}
