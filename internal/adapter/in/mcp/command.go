package mcp

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"time"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/mustafaGlobal/pik-mcp/internal/core/port"
)

// McpCmd serves the MCP protocol. Default transport is stdio (takes over
// stdin/stdout — nothing else may write to stdout while it runs). With
// --http it serves streamable HTTP, e.g. behind a tunnel for web clients.
type McpCmd struct {
	HTTP string `name:"http" help:"Serve streamable HTTP on this address (e.g. :8080) instead of stdio."`
}

func (c *McpCmd) Run(ctx context.Context, gateway port.OlxGateway) error {
	server := NewServer(gateway)

	if c.HTTP == "" {
		return server.Run(ctx, &mcpsdk.StdioTransport{})
	}

	// Stateless: no Mcp-Session-Id bookkeeping; the gateway holds no
	// per-session state anyway.
	handler := mcpsdk.NewStreamableHTTPHandler(
		func(*http.Request) *mcpsdk.Server { return server },
		&mcpsdk.StreamableHTTPOptions{Stateless: true},
	)
	srv := &http.Server{
		Addr:              c.HTTP,
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
	}
	go func() {
		<-ctx.Done()
		srv.Shutdown(context.Background()) //nolint:errcheck // shutdown on cancellation
	}()

	fmt.Fprintf(os.Stderr, "mcp: listening on %s\n", c.HTTP)
	if err := srv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
