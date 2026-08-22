package port

import (
	"context"

	"github.com/mustafaGlobal/pik-mcp/internal/core/domain"
)

// Greeter is an inbound (driving) port: how the outside world uses the core.
type Greeter interface {
	Greet(ctx context.Context) (domain.Greeting, error)
}

// MessageWriter is an outbound (driven) port: how the core talks out.
type MessageWriter interface {
	Write(ctx context.Context, message string) error
}
