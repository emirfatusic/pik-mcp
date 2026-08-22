package main

import (
	"context"
	"os"

	"github.com/mustafaGlobal/pik-mcp/internal/adapter/in/cli"
	"github.com/mustafaGlobal/pik-mcp/internal/adapter/out/console"
	"github.com/mustafaGlobal/pik-mcp/internal/core/service"
)

// main is the composition root: wire adapters to the core via ports.
func main() {
	writer := console.NewWriter(os.Stdout)
	greeter := service.NewGreetingService(writer)
	app := cli.New(greeter)

	os.Exit(app.Run(context.Background(), os.Args))
}
