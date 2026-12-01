package mcp

import (
	"context"
	"fmt"
	"sync"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/mustafaGlobal/pik-mcp/internal/core/service"
)

type progressReporterKey struct{}

// progressReporter emits MCP notifications/progress updates for a single tool
// call when the client supplied _meta.progressToken. A nil *progressReporter is
// a safe no-op with zero overhead.
type progressReporter struct {
	session *mcpsdk.ServerSession
	token   any

	mu   sync.Mutex
	last float64
}

// newProgressReporter inspects req for _meta.progressToken and returns a
// reporter bound to req.Session. Returns nil when no progressToken was supplied
// or the request has no active session.
func newProgressReporter(req *mcpsdk.CallToolRequest) *progressReporter {
	if req == nil || req.Session == nil || req.Params == nil {
		return nil
	}
	token := req.Params.GetProgressToken()
	if token == nil {
		return nil
	}
	return &progressReporter{
		session: req.Session,
		token:   token,
	}
}

// withProgressReporter attaches p to ctx when p is non-nil.
func withProgressReporter(ctx context.Context, p *progressReporter) context.Context {
	if p == nil {
		return ctx
	}
	return context.WithValue(ctx, progressReporterKey{}, p)
}

// progressFromContext retrieves a progressReporter from ctx, or nil if absent.
func progressFromContext(ctx context.Context) *progressReporter {
	if ctx == nil {
		return nil
	}
	p, _ := ctx.Value(progressReporterKey{}).(*progressReporter)
	return p
}

// Enabled reports whether progress notifications are active for this call.
func (p *progressReporter) Enabled() bool {
	return p != nil
}

// Current returns the last emitted progress value (0 if none emitted yet).
func (p *progressReporter) Current() float64 {
	if p == nil {
		return 0
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.last
}

// Report emits a progress notification if progress is strictly greater than
// the last emitted value. Total should be 0 when unknown. Transport errors are
// ignored so progress reporting never fails a tool call.
func (p *progressReporter) Report(ctx context.Context, progress, total float64, message string) {
	if p == nil {
		return
	}
	if ctx != nil && ctx.Err() != nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if progress <= p.last {
		return
	}
	if total > 0 && progress > total {
		total = progress
	}
	p.last = progress
	_ = p.session.NotifyProgress(ctx, &mcpsdk.ProgressNotificationParams{
		ProgressToken: p.token,
		Progress:      progress,
		Total:         total,
		Message:       message,
	})
}

// Step atomically increments progress by 1 and emits a progress notification.
// Safe for concurrent callers (e.g. worker pools).
func (p *progressReporter) Step(ctx context.Context, total float64, message string) float64 {
	if p == nil {
		return 0
	}
	if ctx != nil && ctx.Err() != nil {
		return 0
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.last++
	progress := p.last
	if total > 0 && progress > total {
		total = progress
	}
	_ = p.session.NotifyProgress(ctx, &mcpsdk.ProgressNotificationParams{
		ProgressToken: p.token,
		Progress:      progress,
		Total:         total,
		Message:       message,
	})
	return progress
}

// StepFunc atomically increments progress by 1, formats the message using the
// new monotonic step value, and emits a progress notification.
func (p *progressReporter) StepFunc(ctx context.Context, total float64, msgFn func(step float64) string) float64 {
	if p == nil {
		return 0
	}
	if ctx != nil && ctx.Err() != nil {
		return 0
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.last++
	progress := p.last
	if total > 0 && progress > total {
		total = progress
	}
	var msg string
	if msgFn != nil {
		msg = msgFn(progress)
	}
	_ = p.session.NotifyProgress(ctx, &mcpsdk.ProgressNotificationParams{
		ProgressToken: p.token,
		Progress:      progress,
		Total:         total,
		Message:       msg,
	})
	return progress
}

// bulkProgressCallback returns a per-item progress hook for bulk seller tools,
// or nil when progress reporting is disabled.
func bulkProgressCallback(ctx context.Context, p *progressReporter, op string) func(done, total int, item service.BulkItemResult) {
	if !p.Enabled() {
		return nil
	}
	return func(done, total int, item service.BulkItemResult) {
		msg := fmt.Sprintf("%s %d/%d: listing %d (%s)", op, done, total, item.ListingID, item.Status)
		if item.ListingID == 0 {
			msg = fmt.Sprintf("%s %d/%d (%s)", op, done, total, item.Status)
		}
		p.Report(ctx, float64(done), float64(total), msg)
	}
}

func autoRefreshProgressCallback(ctx context.Context, p *progressReporter) func(done, total int, item service.AutoRefreshOutcome) {
	if !p.Enabled() {
		return nil
	}
	return func(done, total int, item service.AutoRefreshOutcome) {
		msg := fmt.Sprintf("auto_refresh %d/%d: listing %d (%s)", done, total, item.ListingID, item.Status)
		p.Report(ctx, float64(done), float64(total), msg)
	}
}
