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
	handler := WrapContextHandler(newNewRelicLogHandler(sink, slog.LevelInfo))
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

	// Context-carried request_id is injected automatically into usecase logs
	// alongside ReplaceAttr redaction.
	reqCtx := WithRequestID(context.Background(), "REQ-CTX-999")
	wrappedErr := errattr.WithAttrs(
		pkgerr.WithStack(errors.New("query failed")),
		slog.String("short_code", "ABC123"),
		slog.String("user", "frodo"),
	)
	logger.ErrorContext(
		reqCtx,
		"Successfully generated short code",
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
	if ev.Severity != "ERROR" || ev.Message != "Successfully generated short code" {
		t.Errorf("unexpected LogData header: severity=%q message=%q", ev.Severity, ev.Message)
	}
	if ev.Attributes["request_id"] != "REQ-CTX-999" {
		t.Errorf("request_id = %v, want REQ-CTX-999", ev.Attributes["request_id"])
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

	// WithGroup must keep request_id at the root level rather than nesting it.
	jsonBuf := &bytes.Buffer{}
	groupedLogger := slog.New(WrapContextHandler(slog.NewJSONHandler(jsonBuf, nil))).
		With(slog.String("env", "test")).
		WithGroup("db")
	groupedLogger.InfoContext(reqCtx, "query", slog.String("table", "users"))

	var groupedEntry map[string]any
	if err := json.Unmarshal(jsonBuf.Bytes(), &groupedEntry); err != nil {
		t.Fatalf("unmarshal grouped json: %v", err)
	}
	if groupedEntry["request_id"] != "REQ-CTX-999" {
		t.Errorf("root request_id = %v, want REQ-CTX-999 (full=%s)", groupedEntry["request_id"], jsonBuf.String())
	}
	dbGroup, _ := groupedEntry["db"].(map[string]any)
	if dbGroup["table"] != "users" {
		t.Errorf("db.table = %v, want users", dbGroup["table"])
	}
	if _, nested := dbGroup["request_id"]; nested {
		t.Errorf("request_id must not be nested inside group, got %s", jsonBuf.String())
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
	txnCtx := newrelic.NewContext(reqCtx, txn)

	logger.InfoContext(txnCtx, "Served request", slog.String("path", "/api/urls"))
	if len(sink.logs) != 1 {
		t.Errorf("expected transaction log to go to txn.RecordLog rather than app sink, sink len = %d", len(sink.logs))
	}
}

func TestToNewRelicErrorRedaction(t *testing.T) {
	baseErr := errors.New("bcrypt hash invalid")
	wrapped := errattr.WithAttrs(
		pkgerr.WithStack(baseErr),
		slog.String("short_code", "XYZ789"),
		slog.String("user", "frodo"),
		slog.String("password", "s3cret"),
		slog.String("target", "https://admin:topSecret@example.com/hook"),
	)

	nrErr := toNewRelicError(wrapped)
	if nrErr.Error() != "bcrypt hash invalid" {
		t.Errorf("Message = %q, want %q", nrErr.Error(), "bcrypt hash invalid")
	}
	if len(nrErr.StackTrace()) == 0 {
		t.Error("expected non-empty StackTrace converted from pkg/errors")
	}
	attrs := nrErr.ErrorAttributes()
	if got := attrs["short_code"]; got != "XYZ789" {
		t.Errorf("short_code attr = %v, want XYZ789", got)
	}
	if got := attrs["user"]; got != "[REDACTED]" {
		t.Errorf("user attr = %v, want [REDACTED]", got)
	}
	if got := attrs["password"]; got != "[REDACTED]" {
		t.Errorf("password attr = %v, want [REDACTED]", got)
	}
	if target, _ := attrs["target"].(string); !strings.Contains(target, "REDACTED") || strings.Contains(target, "topSecret") {
		t.Errorf("target URL credentials not redacted: %q", target)
	}
}
