package observability

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"testing"

	pkgerr "github.com/pkg/errors"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	otellog "go.opentelemetry.io/otel/log"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"

	"boot.dev/linko/internal/pkg/errattr"
)

type capturedOTelLog struct {
	ctx  context.Context
	rec  otellog.Record
	attr map[string]string
}

type fakeOTelLogSink struct {
	logs []capturedOTelLog
}

func (f *fakeOTelLogSink) Emit(ctx context.Context, rec otellog.Record) {
	attrs := make(map[string]string, rec.AttributesLen())
	rec.WalkAttributes(func(kv attribute.KeyValue) bool {
		attrs[string(kv.Key)] = kv.Value.Emit()
		return true
	})
	f.logs = append(f.logs, capturedOTelLog{
		ctx:  ctx,
		rec:  rec.Clone(),
		attr: attrs,
	})
}

func TestNewLoggerEnvironmentFormatsAndLevels(t *testing.T) {
	// 1. Production defaults to JSON on stderr at INFO (suppressing DEBUG).
	prodBuf := &bytes.Buffer{}
	prodLogger, closeProd, err := NewLogger(LoggerConfig{
		Env:      "production",
		Hostname: "prod-node-1",
		Stderr:   prodBuf,
	})
	if err != nil {
		t.Fatalf("NewLogger(production) error = %v", err)
	}
	defer func() { _ = closeProd() }()

	prodLogger.Debug("debug-should-be-dropped")
	if prodBuf.Len() != 0 {
		t.Fatalf("expected DEBUG to be suppressed in production default, got %q", prodBuf.String())
	}

	reqCtx := WithRequestID(context.Background(), "REQ-PROD-1")
	prodLogger.InfoContext(reqCtx, "hello prod", slog.String("password", "secret123"))

	var prodEntry map[string]any
	if err := json.Unmarshal(prodBuf.Bytes(), &prodEntry); err != nil {
		t.Fatalf("expected JSON stderr in production, got %q: %v", prodBuf.String(), err)
	}
	if prodEntry["msg"] != "hello prod" || prodEntry["env"] != "production" || prodEntry["request_id"] != "REQ-PROD-1" {
		t.Errorf("unexpected production JSON entry: %v", prodEntry)
	}
	if prodEntry["password"] != "[REDACTED]" {
		t.Errorf("password = %v, want [REDACTED]", prodEntry["password"])
	}

	// 2. Development defaults to text at DEBUG, and honors explicit LOG_LEVEL=warn.
	devBuf := &bytes.Buffer{}
	devLogger, closeDev, err := NewLogger(LoggerConfig{
		Env:      "development",
		Level:    "warn",
		Hostname: "dev-box",
		Stderr:   devBuf,
	})
	if err != nil {
		t.Fatalf("NewLogger(development, warn) error = %v", err)
	}
	defer func() { _ = closeDev() }()

	devLogger.Info("info-should-be-dropped")
	if devBuf.Len() != 0 {
		t.Fatalf("expected INFO to be suppressed when Level=warn, got %q", devBuf.String())
	}
	devLogger.Warn("disk space low")
	if !strings.Contains(devBuf.String(), "WRN") || !strings.Contains(devBuf.String(), "disk space low") {
		t.Errorf("expected tint WRN text output in development, got %q", devBuf.String())
	}
}

func TestReplaceAttrRedactionAndErrors(t *testing.T) {
	buf := &bytes.Buffer{}
	logger := slog.New(slog.NewJSONHandler(buf, &slog.HandlerOptions{
		ReplaceAttr: ReplaceAttr,
	}))

	err := errattr.WithAttrs(pkgerr.WithStack(errors.New("db failed")), slog.String("short_code", "XYZ123"))
	logger.Info(
		"test log",
		slog.String("user", "frodo"),
		slog.String("password", "ofTheNineFingers"),
		slog.String("long_url", "https://bugsBunny:secretPass@www.boot.dev/blog"),
		slog.Any("error", err),
	)

	var entry map[string]any
	if err := json.Unmarshal(buf.Bytes(), &entry); err != nil {
		t.Fatalf("invalid json log: %v", err)
	}

	if entry["user"] != "[REDACTED]" {
		t.Errorf("user = %v, want [REDACTED]", entry["user"])
	}
	if entry["password"] != "[REDACTED]" {
		t.Errorf("password = %v, want [REDACTED]", entry["password"])
	}
	longURL, _ := entry["long_url"].(string)
	if !strings.Contains(longURL, "REDACTED") || strings.Contains(longURL, "secretPass") {
		t.Errorf("long_url not redacted properly: %q", longURL)
	}

	errGroup, ok := entry["error"].(map[string]any)
	if !ok {
		t.Fatalf("expected error group, got %T", entry["error"])
	}
	if errGroup["short_code"] != "XYZ123" {
		t.Errorf("error.short_code = %v, want XYZ123", errGroup["short_code"])
	}
	if stack, _ := errGroup["stack_trace"].(string); stack == "" {
		t.Error("expected non-empty stack_trace")
	}

	// Verify multiError handling
	buf.Reset()
	logger.Error("joined", slog.Any("error", errors.Join(errors.New("e1"), errors.New("e2"))))
	if !strings.Contains(buf.String(), `"errors"`) || !strings.Contains(buf.String(), `"error_2"`) {
		t.Errorf("expected multiError group in output, got: %s", buf.String())
	}
}

func TestOTelLogHandlerForwardingTraceCorrelationAndRedaction(t *testing.T) {
	sink := &fakeOTelLogSink{}
	handler := WrapContextHandler(newOTelLogHandler(sink, slog.LevelInfo))
	logger := slog.New(handler).With(slog.String("env", "test"))

	// Debug logs below threshold must not be forwarded.
	logger.Debug("ignored debug message")
	if len(sink.logs) != 0 {
		t.Fatalf("expected 0 logs for Debug, got %d", len(sink.logs))
	}

	// Probe context with WithSkipOTelLog must not be forwarded.
	skipCtx := WithSkipOTelLog(context.Background())
	logger.InfoContext(skipCtx, "Served request", slog.String("path", "/healthz"))
	if len(sink.logs) != 0 {
		t.Fatalf("expected 0 logs when WithSkipOTelLog is set, got %d", len(sink.logs))
	}

	// Start an active recording span to verify trace_id + span_id correlation.
	spanRecorder := tracetest.NewSpanRecorder()
	tp := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(spanRecorder))
	prevTP := otel.GetTracerProvider()
	otel.SetTracerProvider(tp)
	defer func() {
		otel.SetTracerProvider(prevTP)
		_ = tp.Shutdown(context.Background())
	}()

	reqCtx := WithRequestID(context.Background(), "REQ-CTX-999")
	spanCtx, span := StartSpan(reqCtx, "GET /api/urls")
	wantTraceID := span.SpanContext().TraceID().String()
	wantSpanID := span.SpanContext().SpanID().String()

	wrappedErr := errattr.WithAttrs(
		pkgerr.WithStack(errors.New("query failed")),
		slog.String("short_code", "ABC123"),
		slog.String("user", "frodo"),
	)
	logger.ErrorContext(
		spanCtx,
		"Successfully generated short code",
		slog.String("user", "frodo"),
		slog.String("password", "ofTheNineFingers"),
		slog.String("long_url", "https://bugsBunny:secretPass@www.boot.dev/blog"),
		slog.Any("error", wrappedErr),
		slog.Attr{}, // empty attr should be ignored
	)
	span.End()

	if len(sink.logs) != 1 {
		t.Fatalf("expected 1 forwarded log, got %d", len(sink.logs))
	}

	ev := sink.logs[0]
	if ev.rec.Severity() != otellog.SeverityError || ev.rec.Body().AsString() != "Successfully generated short code" {
		t.Errorf("unexpected OTel LogRecord header: severity=%v body=%q", ev.rec.Severity(), ev.rec.Body().AsString())
	}
	if ev.attr["request_id"] != "REQ-CTX-999" {
		t.Errorf("request_id = %q, want REQ-CTX-999", ev.attr["request_id"])
	}
	if ev.attr["trace_id"] != wantTraceID || ev.attr["span_id"] != wantSpanID {
		t.Errorf("trace/span = (%q, %q), want (%q, %q)", ev.attr["trace_id"], ev.attr["span_id"], wantTraceID, wantSpanID)
	}
	if ev.attr["env"] != "test" {
		t.Errorf("env = %q, want test", ev.attr["env"])
	}
	if ev.attr["user"] != "[REDACTED]" {
		t.Errorf("user = %q, want [REDACTED]", ev.attr["user"])
	}
	if ev.attr["password"] != "[REDACTED]" {
		t.Errorf("password = %q, want [REDACTED]", ev.attr["password"])
	}
	if longURL := ev.attr["long_url"]; !strings.Contains(longURL, "REDACTED") || strings.Contains(longURL, "secretPass") {
		t.Errorf("long_url not redacted: %q", longURL)
	}
	if ev.attr["error.short_code"] != "ABC123" {
		t.Errorf("error.short_code = %q, want ABC123", ev.attr["error.short_code"])
	}
	if ev.attr["error.user"] != "[REDACTED]" {
		t.Errorf("error.user = %q, want [REDACTED]", ev.attr["error.user"])
	}
	if ev.attr["error.stack_trace"] == "" {
		t.Error("expected non-empty error.stack_trace")
	}

	// WithGroup must keep request_id, trace_id, and span_id at the root level.
	jsonBuf := &bytes.Buffer{}
	groupedLogger := slog.New(WrapContextHandler(slog.NewJSONHandler(jsonBuf, nil))).
		With(slog.String("env", "test")).
		WithGroup("db")
	groupedCtx, groupedSpan := StartSpan(reqCtx, "db.query")
	groupedLogger.InfoContext(groupedCtx, "query", slog.String("table", "users"))
	groupedSpan.End()

	var groupedEntry map[string]any
	if err := json.Unmarshal(jsonBuf.Bytes(), &groupedEntry); err != nil {
		t.Fatalf("unmarshal grouped json: %v", err)
	}
	if groupedEntry["request_id"] != "REQ-CTX-999" || groupedEntry["trace_id"] == nil || groupedEntry["span_id"] == nil {
		t.Errorf("expected root request_id/trace_id/span_id, got %s", jsonBuf.String())
	}
	dbGroup, _ := groupedEntry["db"].(map[string]any)
	if dbGroup["table"] != "users" {
		t.Errorf("db.table = %v, want users", dbGroup["table"])
	}
	if _, nested := dbGroup["request_id"]; nested {
		t.Errorf("request_id must not be nested inside group, got %s", jsonBuf.String())
	}
}

func TestRecordErrorRedactionAndSignalEndpointURL(t *testing.T) {
	spanRecorder := tracetest.NewSpanRecorder()
	tp := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(spanRecorder))
	prevTP := otel.GetTracerProvider()
	otel.SetTracerProvider(tp)
	defer func() {
		otel.SetTracerProvider(prevTP)
		_ = tp.Shutdown(context.Background())
	}()

	ctx, span := StartSpan(context.Background(), "POST /api/shorten")
	baseErr := errors.New("bcrypt hash invalid")
	wrapped := errattr.WithAttrs(
		pkgerr.WithStack(baseErr),
		slog.String("short_code", "XYZ789"),
		slog.String("user", "frodo"),
		slog.String("password", "s3cret"),
		slog.String("target", "https://admin:topSecret@example.com/hook"),
	)
	RecordError(ctx, wrapped)
	span.End()

	ended := spanRecorder.Ended()
	if len(ended) != 1 {
		t.Fatalf("expected 1 ended span, got %d", len(ended))
	}
	recorded := ended[0]
	if recorded.Status().Code != codes.Error || recorded.Status().Description != "bcrypt hash invalid" {
		t.Errorf("span status = %+v, want Error(bcrypt hash invalid)", recorded.Status())
	}
	if len(recorded.Events()) != 1 || recorded.Events()[0].Name != "exception" {
		t.Fatalf("expected 1 exception event, got %+v", recorded.Events())
	}

	evAttrs := make(map[string]string)
	for _, kv := range recorded.Events()[0].Attributes {
		evAttrs[string(kv.Key)] = kv.Value.Emit()
	}
	if evAttrs["exception.message"] != "bcrypt hash invalid" {
		t.Errorf("exception.message = %q, want bcrypt hash invalid", evAttrs["exception.message"])
	}
	if evAttrs["exception.stacktrace"] == "" {
		t.Error("expected non-empty exception.stacktrace from pkg/errors")
	}
	if evAttrs["short_code"] != "XYZ789" {
		t.Errorf("short_code = %q, want XYZ789", evAttrs["short_code"])
	}
	if evAttrs["user"] != "[REDACTED]" {
		t.Errorf("user = %q, want [REDACTED]", evAttrs["user"])
	}
	if evAttrs["password"] != "[REDACTED]" {
		t.Errorf("password = %q, want [REDACTED]", evAttrs["password"])
	}
	if target := evAttrs["target"]; !strings.Contains(target, "REDACTED") || strings.Contains(target, "topSecret") {
		t.Errorf("target URL credentials not redacted: %q", target)
	}

	// Verify signalEndpointURL appends /v1/<signal> cleanly.
	gotTraces, err := signalEndpointURL("https://otlp.nr-data.net", "/v1/traces")
	if err != nil || gotTraces != "https://otlp.nr-data.net/v1/traces" {
		t.Errorf("signalEndpointURL(nr) = (%q, %v), want https://otlp.nr-data.net/v1/traces", gotTraces, err)
	}
	gotPrefixed, err := signalEndpointURL("http://collector.local:4318/otel/", "/v1/metrics")
	if err != nil || gotPrefixed != "http://collector.local:4318/otel/v1/metrics" {
		t.Errorf("signalEndpointURL(prefixed) = (%q, %v), want http://collector.local:4318/otel/v1/metrics", gotPrefixed, err)
	}
}
