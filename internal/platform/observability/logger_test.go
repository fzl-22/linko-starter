package observability

import (
	"bytes"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"testing"

	pkgerr "github.com/pkg/errors"

	"boot.dev/linko/internal/pkg/errattr"
)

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
