package observability

import (
	"context"
	"log/slog"
	"slices"

	"go.opentelemetry.io/otel/trace"
)

type (
	requestIDContextKey   struct{}
	skipOTelLogContextKey struct{}
)

// WithRequestID attaches a request ID to ctx so slog handlers wrapped with
// WrapContextHandler (including loggers returned by NewLogger) automatically
// emit a top-level request_id attribute on every context-aware log call.
func WithRequestID(ctx context.Context, requestID string) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, requestIDContextKey{}, requestID)
}

// RequestIDFromContext returns the request ID stored in ctx, or "" if absent.
func RequestIDFromContext(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	id, _ := ctx.Value(requestIDContextKey{}).(string)
	return id
}

// WithSkipOTelLog returns a derived context that instructs the OpenTelemetry
// slog handler to skip forwarding logs emitted with this context (used for
// high-frequency probe endpoints like /healthz and /readyz).
func WithSkipOTelLog(ctx context.Context) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, skipOTelLogContextKey{}, true)
}

func shouldSkipOTelLog(ctx context.Context) bool {
	if ctx == nil {
		return false
	}
	skip, _ := ctx.Value(skipOTelLogContextKey{}).(bool)
	return skip
}

type handlerOp struct {
	group string
	attrs []slog.Attr
}

// contextHandler enriches slog records with context-carried correlation
// attributes (request_id, trace_id, span_id) at the root level before
// delegating to the underlying handler.
type contextHandler struct {
	base slog.Handler
	ops  []handlerOp
}

// WrapContextHandler wraps h so any log emitted with a context carrying a
// request ID (via WithRequestID) or an active OpenTelemetry span automatically
// includes root-level request_id, trace_id, and span_id attributes.
func WrapContextHandler(h slog.Handler) slog.Handler {
	if ch, ok := h.(*contextHandler); ok {
		return ch
	}
	return &contextHandler{base: h}
}

func (h *contextHandler) Enabled(ctx context.Context, level slog.Level) bool {
	return h.base.Enabled(ctx, level)
}

func (h *contextHandler) Handle(ctx context.Context, r slog.Record) error {
	var ctxAttrs []slog.Attr
	if reqID := RequestIDFromContext(ctx); reqID != "" {
		ctxAttrs = append(ctxAttrs, slog.String("request_id", reqID))
	}
	if ctx != nil {
		if sc := trace.SpanFromContext(ctx).SpanContext(); sc.IsValid() {
			ctxAttrs = append(ctxAttrs,
				slog.String("trace_id", sc.TraceID().String()),
				slog.String("span_id", sc.SpanID().String()),
			)
		}
	}

	if len(h.ops) == 0 {
		if len(ctxAttrs) > 0 {
			r = r.Clone()
			r.AddAttrs(ctxAttrs...)
		}
		return h.base.Handle(ctx, r)
	}

	target := h.base
	if len(ctxAttrs) > 0 {
		target = target.WithAttrs(ctxAttrs)
	}
	for _, op := range h.ops {
		if op.group != "" {
			target = target.WithGroup(op.group)
		} else if len(op.attrs) > 0 {
			target = target.WithAttrs(op.attrs)
		}
	}
	return target.Handle(ctx, r)
}

func (h *contextHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	if len(attrs) == 0 {
		return h
	}
	if len(h.ops) == 0 {
		return &contextHandler{base: h.base.WithAttrs(attrs)}
	}
	nextOps := slices.Clone(h.ops)
	nextOps = append(nextOps, handlerOp{attrs: slices.Clone(attrs)})
	return &contextHandler{base: h.base, ops: nextOps}
}

func (h *contextHandler) WithGroup(name string) slog.Handler {
	if name == "" {
		return h
	}
	nextOps := slices.Clone(h.ops)
	nextOps = append(nextOps, handlerOp{group: name})
	return &contextHandler{base: h.base, ops: nextOps}
}
