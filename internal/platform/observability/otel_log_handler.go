package observability

import (
	"context"
	"log/slog"
	"slices"
	"time"

	"go.opentelemetry.io/otel/attribute"
	otellog "go.opentelemetry.io/otel/log"
)

// otelLogSink abstracts otellog.Logger for unit testing without network I/O.
type otelLogSink interface {
	Emit(ctx context.Context, record otellog.Record)
}

// otelLogHandler forwards structured slog records (with ReplaceAttr PII
// redaction and automatic trace/span correlation from ctx) to OpenTelemetry Logs.
type otelLogHandler struct {
	sink        otelLogSink
	minLevel    slog.Level
	preAttrs    []attribute.KeyValue
	groupPrefix string
}

func newOTelLogHandler(sink otelLogSink, minLevel slog.Level) *otelLogHandler {
	return &otelLogHandler{
		sink:     sink,
		minLevel: minLevel,
	}
}

func (h *otelLogHandler) Enabled(ctx context.Context, level slog.Level) bool {
	if h.sink == nil || shouldSkipOTelLog(ctx) {
		return false
	}
	return level >= h.minLevel
}

func (h *otelLogHandler) Handle(ctx context.Context, r slog.Record) error {
	if !h.Enabled(ctx, r.Level) {
		return nil
	}
	if ctx == nil {
		ctx = context.Background()
	}

	attrs := make([]attribute.KeyValue, len(h.preAttrs), len(h.preAttrs)+r.NumAttrs())
	copy(attrs, h.preAttrs)
	r.Attrs(func(a slog.Attr) bool {
		collectRedactedOTelAttrs(&attrs, h.groupPrefix, a)
		return true
	})

	now := time.Now()
	ts := r.Time
	if ts.IsZero() {
		ts = now
	}

	var rec otellog.Record
	rec.SetTimestamp(ts)
	rec.SetObservedTimestamp(now)
	rec.SetSeverity(slogLevelToOTelSeverity(r.Level))
	rec.SetSeverityText(r.Level.String())
	rec.SetBody(attribute.StringValue(r.Message))
	if len(attrs) > 0 {
		rec.AddAttributes(attrs...)
	}

	h.sink.Emit(ctx, rec)
	return nil
}

func (h *otelLogHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	if len(attrs) == 0 {
		return h
	}
	nextAttrs := slices.Clone(h.preAttrs)
	for _, a := range attrs {
		collectRedactedOTelAttrs(&nextAttrs, h.groupPrefix, a)
	}
	return &otelLogHandler{
		sink:        h.sink,
		minLevel:    h.minLevel,
		preAttrs:    nextAttrs,
		groupPrefix: h.groupPrefix,
	}
}

func (h *otelLogHandler) WithGroup(name string) slog.Handler {
	if name == "" {
		return h
	}
	nextPrefix := name
	if h.groupPrefix != "" {
		nextPrefix = h.groupPrefix + "." + name
	}
	return &otelLogHandler{
		sink:        h.sink,
		minLevel:    h.minLevel,
		preAttrs:    slices.Clone(h.preAttrs),
		groupPrefix: nextPrefix,
	}
}

func slogLevelToOTelSeverity(level slog.Level) otellog.Severity {
	switch {
	case level >= slog.LevelError:
		return otellog.SeverityError
	case level >= slog.LevelWarn:
		return otellog.SeverityWarn
	case level >= slog.LevelInfo:
		return otellog.SeverityInfo
	default:
		return otellog.SeverityDebug
	}
}
