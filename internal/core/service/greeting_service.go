package service

import (
	"context"

	"github.com/mustafaGlobal/pik-mcp/internal/core/domain"
	"github.com/mustafaGlobal/pik-mcp/internal/core/port"
)

// GreetingService implements the inbound Greeter port and depends only
// on the outbound MessageWriter port — never on concrete adapters.
type GreetingService struct {
	out port.MessageWriter
}

func NewGreetingService(out port.MessageWriter) *GreetingService {
	return &GreetingService{out: out}
}

func (s *GreetingService) Greet(ctx context.Context) (domain.Greeting, error) {
	g := domain.NewGreeting("hello from olx cli")
	if err := s.out.Write(ctx, g.Text); err != nil {
		return domain.Greeting{}, err
	}
	return g, nil
}

// Compile-time check that the service satisfies the inbound port.
var _ port.Greeter = (*GreetingService)(nil)
