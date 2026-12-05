package observability

import (
	"context"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/newrelic/go-agent/v3/newrelic"
)

type skipNRLogContextKey struct{}

// WithSkipNewRelicLog returns a derived context that instructs the New Relic
// slog handler to skip forwarding logs emitted with this context (used for
// high-frequency probe endpoints like /healthz, /readyz, and /metrics).
func WithSkipNewRelicLog(ctx context.Context) context.Context {
	return context.WithValue(ctx, skipNRLogContextKey{}, true)
}

func shouldSkipNewRelicLog(ctx context.Context) bool {
	if ctx == nil {
		return false
	}
	skip, _ := ctx.Value(skipNRLogContextKey{}).(bool)
	return skip
}

// nrLogSink abstracts *newrelic.Application.RecordLog for unit testing.
type nrLogSink interface {
	RecordLog(logEvent newrelic.LogData)
}

// newRelicLogHandler forwards slog records (Info and above) to the New Relic
// Go agent. When an active *newrelic.Transaction is in ctx, txn.RecordLog is
// used so New Relic automatically attaches trace.id and span.id (Logs in
// Context); otherwise logs are recorded against the application via sink.
type newRelicLogHandler struct {
	sink      nrLogSink
	minLevel  slog.Level
	groups    []string
	baseAttrs map[string]any
}

func newNewRelicLogHandler(sink nrLogSink, minLevel slog.Level) *newRelicLogHandler {
	return &newRelicLogHandler{
		sink:     sink,
		minLevel: minLevel,
	}
}

func (h *newRelicLogHandler) Enabled(ctx context.Context, level slog.Level) bool {
	if h.sink == nil || shouldSkipNewRelicLog(ctx) {
		return false
	}
	return level >= h.minLevel
}

func (h *newRelicLogHandler) Handle(ctx context.Context, r slog.Record) error {
	if h.sink == nil || shouldSkipNewRelicLog(ctx) {
		return nil
	}

	attrs := make(map[string]any, len(h.baseAttrs)+r.NumAttrs())
	maps.Copy(attrs, h.baseAttrs)

	r.Attrs(func(a slog.Attr) bool {
		collectRedactedAttr(attrs, h.groups, a)
		return true
	})

	var ts int64
	if !r.Time.IsZero() {
		ts = r.Time.UnixMilli()
	}

	var attrsOut map[string]any
	if len(attrs) > 0 {
		attrsOut = attrs
	}

	logData := newrelic.LogData{
		Timestamp:  ts,
		Severity:   r.Level.String(),
		Message:    r.Message,
		Attributes: attrsOut,
	}

	if ctx != nil {
		if txn := newrelic.FromContext(ctx); txn != nil {
			txn.RecordLog(logData)
			return nil
		}
	}

	h.sink.RecordLog(logData)
	return nil
}

func (h *newRelicLogHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	if len(attrs) == 0 {
		return h
	}
	merged := make(map[string]any, len(h.baseAttrs)+len(attrs))
	maps.Copy(merged, h.baseAttrs)
	for _, a := range attrs {
		collectRedactedAttr(merged, h.groups, a)
	}
	return &newRelicLogHandler{
		sink:      h.sink,
		minLevel:  h.minLevel,
		groups:    slices.Clone(h.groups),
		baseAttrs: merged,
	}
}

func (h *newRelicLogHandler) WithGroup(name string) slog.Handler {
	if name == "" {
		return h
	}
	nextGroups := make([]string, len(h.groups)+1)
	copy(nextGroups, h.groups)
	nextGroups[len(h.groups)] = name
	return &newRelicLogHandler{
		sink:      h.sink,
		minLevel:  h.minLevel,
		groups:    nextGroups,
		baseAttrs: maps.Clone(h.baseAttrs),
	}
}

// collectRedactedAttr applies ReplaceAttr (preserving Linko's PII redaction and
// error unpacking) and flattens nested slog groups into dot-delimited keys for
// New Relic Logs.
func collectRedactedAttr(dst map[string]any, groups []string, a slog.Attr) {
	a.Value = a.Value.Resolve()
	if a.Equal(slog.Attr{}) {
		return
	}

	if a.Value.Kind() != slog.KindGroup {
		a = ReplaceAttr(groups, a)
		a.Value = a.Value.Resolve()
		if a.Equal(slog.Attr{}) {
			return
		}
	}

	if a.Value.Kind() == slog.KindGroup {
		subAttrs := a.Value.Group()
		if len(subAttrs) == 0 {
			return
		}
		nextGroups := groups
		if a.Key != "" {
			nextGroups = make([]string, len(groups)+1)
			copy(nextGroups, groups)
			nextGroups[len(groups)] = a.Key
		}
		for _, sub := range subAttrs {
			collectRedactedAttr(dst, nextGroups, sub)
		}
		return
	}

	key := a.Key
	if len(groups) > 0 {
		prefix := strings.Join(groups, ".")
		if key != "" {
			key = prefix + "." + key
		} else {
			key = prefix
		}
	}
	if key == "" {
		return
	}

	dst[key] = slogValueForNRLog(a.Value)
}

func slogValueForNRLog(v slog.Value) any {
	switch v.Kind() {
	case slog.KindString:
		return v.String()
	case slog.KindInt64:
		return v.Int64()
	case slog.KindUint64:
		return v.Uint64()
	case slog.KindFloat64:
		return v.Float64()
	case slog.KindBool:
		return v.Bool()
	case slog.KindDuration:
		return v.Duration().String()
	case slog.KindTime:
		return v.Time().UTC().Format(time.RFC3339Nano)
	default:
		return fmt.Sprint(v.Any())
	}
}
