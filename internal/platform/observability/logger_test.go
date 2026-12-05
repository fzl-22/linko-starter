package observability

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"testing"

	"github.com/newrelic/go-agent/v3/newrelic"
	pkgerr "github.com/pkg/errors"

	"boot.dev/linko/internal/pkg/errattr"
)

type fakeNRLogSink struct {
	logs []newrelic.LogData
}

func (f *fakeNRLogSink) RecordLog(ev newrelic.LogData) {
	f.logs = append(f.logs, ev)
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

func TestNewRelicLogHandlerForwardingAndRedaction(t *testing.T) {
	sink := &fakeNRLogSink{}
	handler := newNewRelicLogHandler(sink, slog.LevelInfo)
	logger := slog.New(handler).With(slog.String("env", "test"))

	// Debug logs below threshold must not be forwarded.
	logger.Debug("ignored debug message")
	if len(sink.logs) != 0 {
		t.Fatalf("expected 0 logs for Debug, got %d", len(sink.logs))
	}

	// Probe context with WithSkipNewRelicLog must not be forwarded.
	skipCtx := WithSkipNewRelicLog(context.Background())
	logger.InfoContext(skipCtx, "Served request", slog.String("path", "/healthz"))
	if len(sink.logs) != 0 {
		t.Fatalf("expected 0 logs when WithSkipNewRelicLog is set, got %d", len(sink.logs))
	}

	// App-level Info log is forwarded to sink with ReplaceAttr redaction applied.
	wrappedErr := errattr.WithAttrs(
		pkgerr.WithStack(errors.New("query failed")),
		slog.String("short_code", "ABC123"),
		slog.String("user", "frodo"),
	)
	logger.ErrorContext(
		context.Background(),
		"Served request",
		slog.String("user", "frodo"),
		slog.String("password", "ofTheNineFingers"),
		slog.String("long_url", "https://bugsBunny:secretPass@www.boot.dev/blog"),
		slog.Any("error", wrappedErr),
		slog.Attr{}, // empty attr should be ignored
	)

	if len(sink.logs) != 1 {
		t.Fatalf("expected 1 forwarded log, got %d", len(sink.logs))
	}

	ev := sink.logs[0]
	if ev.Severity != "ERROR" || ev.Message != "Served request" {
		t.Errorf("unexpected LogData header: severity=%q message=%q", ev.Severity, ev.Message)
	}
	if ev.Attributes["env"] != "test" {
		t.Errorf("env = %v, want test", ev.Attributes["env"])
	}
	if ev.Attributes["user"] != "[REDACTED]" {
		t.Errorf("user = %v, want [REDACTED]", ev.Attributes["user"])
	}
	if ev.Attributes["password"] != "[REDACTED]" {
		t.Errorf("password = %v, want [REDACTED]", ev.Attributes["password"])
	}
	if longURL, _ := ev.Attributes["long_url"].(string); !strings.Contains(longURL, "REDACTED") || strings.Contains(longURL, "secretPass") {
		t.Errorf("long_url not redacted: %q", longURL)
	}
	if ev.Attributes["error.short_code"] != "ABC123" {
		t.Errorf("error.short_code = %v, want ABC123", ev.Attributes["error.short_code"])
	}
	if ev.Attributes["error.user"] != "[REDACTED]" {
		t.Errorf("error.user = %v, want [REDACTED]", ev.Attributes["error.user"])
	}
	if stack, _ := ev.Attributes["error.stack_trace"].(string); stack == "" {
		t.Error("expected non-empty error.stack_trace")
	}

	// Transaction-scoped log routes through txn.RecordLog instead of app sink.
	nrApp, err := newrelic.NewApplication(
		newrelic.ConfigAppName("linko-test"),
		newrelic.ConfigLicense("0123456789abcdef0123456789abcdef01234567"),
		newrelic.ConfigEnabled(false),
	)
	if err != nil {
		t.Fatalf("newrelic.NewApplication: %v", err)
	}
	txn := nrApp.StartTransaction("GET /api/urls")
	defer txn.End()
	txnCtx := newrelic.NewContext(context.Background(), txn)

	logger.InfoContext(txnCtx, "Served request", slog.String("path", "/api/urls"))
	if len(sink.logs) != 1 {
		t.Errorf("expected transaction log to go to txn.RecordLog rather than app sink, sink len = %d", len(sink.logs))
	}
}
