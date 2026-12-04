// Package observability is Billing's one boundary to tracing and log
// correlation (LLD §11.3, §11.4). All spans start through gincommon.StartSpan
// (platform-gincommon v2.9.0), attributes via gincommon.WithSpanAttribute,
// links via gincommon.WithSpanLink, and correlation fields via
// gincommon.SpanRefFromContext. No package imports OpenTelemetry or Prometheus
// directly (BIL-OPS-10, depguard rules observability + metrics).
package observability

import (
	"context"
	"encoding/hex"
	"strings"

	"github.com/BCBP-SOLUTIONS-FZC-LLC/commercial-billing-service/internal/app/port"
	"github.com/BCBP-SOLUTIONS-FZC-LLC/platform-gincommon/v2/pkg/gincommon"
)

// Tracer implements port.Tracer on gincommon's tracer, looked up per span
// so it is always the provider gincommon.InitTracingWithConfig installed.
type Tracer struct{ scope string }

var _ port.Tracer = Tracer{}

// NewTracer returns the tracer for scope (the service name).
func NewTracer(scope string) Tracer { return Tracer{scope: scope} }

// Start implements port.Tracer.
func (t Tracer) Start(ctx context.Context, name string, attrs ...port.Attr) (context.Context, func(error)) {
	return gincommon.StartSpan(ctx, t.scope, name, attrsToOpts(attrs)...)
}

// StartLinked implements port.Tracer: the link names the producer's trace
// (the envelope carries no span id, so the span id is derived from the
// message id — stable per message, rev 0.38).
func (t Tracer) StartLinked(ctx context.Context, name string, l port.TraceLink, attrs ...port.Attr) (context.Context, func(error)) {
	opts := attrsToOpts(attrs)
	if ref, ok := traceLinkRef(l); ok {
		opts = append(opts, gincommon.WithSpanLink(ref))
	}
	return gincommon.StartSpan(ctx, t.scope, name, opts...)
}

// LogFields implements port.Tracer (§11.4 trace_id, span_id).
func (Tracer) LogFields(ctx context.Context) map[string]any {
	ref, ok := gincommon.SpanRefFromContext(ctx)
	if !ok {
		return nil
	}
	return map[string]any{"trace_id": ref.TraceID, "span_id": ref.SpanID}
}

func attrsToOpts(attrs []port.Attr) []gincommon.SpanOption {
	opts := make([]gincommon.SpanOption, 0, len(attrs))
	for _, a := range attrs {
		if a.Value != "" {
			opts = append(opts, gincommon.WithSpanAttribute(a.Key, a.Value))
		}
	}
	return opts
}

// traceLinkRef derives a SpanRef from a port.TraceLink. The span id is
// derived from the last 8 bytes of the message id (stable per message so
// links are consistent across retries, rev 0.38). gincommon.WithSpanLink
// silently ignores a ref whose ids are not valid W3C hex.
func traceLinkRef(l port.TraceLink) (gincommon.SpanRef, bool) {
	if l.TraceID == "" {
		return gincommon.SpanRef{}, false
	}
	spanID := "0000000000000001" // non-zero fallback required by the spec
	if h := strings.ReplaceAll(l.MessageID, "-", ""); len(h) >= 16 {
		candidate := h[len(h)-16:]
		if b, err := hex.DecodeString(candidate); err == nil {
			allZero := true
			for _, bb := range b {
				if bb != 0 {
					allZero = false
					break
				}
			}
			if !allZero {
				spanID = candidate
			}
		}
	}
	return gincommon.SpanRef{TraceID: l.TraceID, SpanID: spanID}, true
}
