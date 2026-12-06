package middleware

import (
	"bytes"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gofiber/fiber/v3"
	"github.com/newrelic/go-agent/v3/newrelic"
	pkgerr "github.com/pkg/errors"

	"boot.dev/linko/internal/pkg/errattr"
	"boot.dev/linko/internal/platform/observability"
)

func TestRedactIP(t *testing.T) {
	tests := []struct {
		input string
		want  string
	}{
		{"192.0.2.1:1234", "192.0.2.x"},
		{"127.0.0.1", "127.0.0.x"},
		{"[::1]:8899", "::x"},
		{"2001:db8::1", "2001:db8::x"},
	}

	for _, tc := range tests {
		if got := RedactIP(tc.input); got != tc.want {
			t.Errorf("RedactIP(%q) = %q, want %q", tc.input, got, tc.want)
		}
	}
}

func TestRequestLoggerAndHTTPError(t *testing.T) {
	logBuf := &bytes.Buffer{}
	logger := slog.New(observability.WrapContextHandler(slog.NewJSONHandler(logBuf, nil)))

	nrApp, err := newrelic.NewApplication(
		newrelic.ConfigAppName("linko-test"),
		newrelic.ConfigLicense("0123456789abcdef0123456789abcdef01234567"),
		newrelic.ConfigEnabled(false),
	)
	if err != nil {
		t.Fatalf("newrelic.NewApplication failed: %v", err)
	}

	app := fiber.New()
	app.Use(func(c fiber.Ctx) error {
		txn := nrApp.StartTransaction(c.Method() + " " + c.Path())
		defer txn.End()
		c.SetContext(newrelic.NewContext(c.Context(), txn))
		return c.Next()
	})
	app.Use(RequestID())
	app.Use(RequestLogger(logger))

	app.Get("/healthz", func(c fiber.Ctx) error {
		return c.SendStatus(fiber.StatusOK)
	})
	var readyErr error
	app.Get("/readyz", func(c fiber.Ctx) error {
		if readyErr != nil {
			if logCtx := GetLogContext(c); logCtx != nil {
				logCtx.Error = readyErr
			}
			return c.SendStatus(fiber.StatusServiceUnavailable)
		}
		return c.SendStatus(fiber.StatusOK)
	})
	app.Get("/api/stats", func(c fiber.Ctx) error {
		return c.Status(fiber.StatusOK).SendString(`{"redirects":1}`)
	})
	app.Get("/secret", func(c fiber.Ctx) error {
		wrapped := errattr.WithAttrs(
			pkgerr.WithStack(errors.New("db password leaked")),
			slog.String("short_code", "ABC123"),
			slog.String("user", "frodo"),
		)
		return HTTPError(c, fiber.StatusInternalServerError, wrapped)
	})
	app.Get("/bad", func(c fiber.Ctx) error {
		return HTTPError(c, fiber.StatusBadRequest, errors.New("missing url parameter"))
	})

	// 1. Healthy /healthz and /readyz probes must not spam access logs.
	if resp, err := app.Test(httptest.NewRequest(http.MethodGet, "/healthz", nil)); err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /healthz status=%d err=%v", resp.StatusCode, err)
	}
	if resp, err := app.Test(httptest.NewRequest(http.MethodGet, "/readyz", nil)); err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /readyz status=%d err=%v", resp.StatusCode, err)
	}
	if logBuf.Len() != 0 {
		t.Errorf("expected healthy probes to emit no access logs, got %s", logBuf.String())
	}

	// 2. Unhealthy /readyz with a dependency error must be logged at WARN.
	readyErr = errors.New("postgres connection refused")
	if resp, err := app.Test(httptest.NewRequest(http.MethodGet, "/readyz", nil)); err != nil || resp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("unhealthy GET /readyz status=%d err=%v", resp.StatusCode, err)
	}
	if !strings.Contains(logBuf.String(), `"level":"WARN"`) || !strings.Contains(logBuf.String(), "postgres connection refused") {
		t.Errorf("expected WARN log for failed /readyz dependency check, got %s", logBuf.String())
	}
	readyErr = nil
	logBuf.Reset()

	// 3. Normal /api/stats request logs with request_id.
	req := httptest.NewRequest(http.MethodGet, "/api/stats", nil)
	req.Header.Set(RequestIDHeader, "REQ-123")
	resp, err := app.Test(req)
	if err != nil {
		t.Fatalf("app.Test failed: %v", err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	if got := resp.Header.Get(RequestIDHeader); got != "REQ-123" {
		t.Errorf("X-Request-ID = %q, want REQ-123", got)
	}
	if !strings.Contains(logBuf.String(), `"request_id":"REQ-123"`) {
		t.Errorf("expected request_id in log, got %s", logBuf.String())
	}

	// 4. Malformed/oversized X-Request-ID is replaced with a fresh safe ID.
	badIDReq := httptest.NewRequest(http.MethodGet, "/api/stats", nil)
	badIDReq.Header.Set(RequestIDHeader, strings.Repeat("a", 200))
	badIDResp, err := app.Test(badIDReq)
	if err != nil {
		t.Fatalf("app.Test bad request ID failed: %v", err)
	}
	if got := badIDResp.Header.Get(RequestIDHeader); got == "" || len(got) > maxRequestIDLen {
		t.Errorf("oversized X-Request-ID not replaced properly, got len=%d", len(got))
	}

	// 5. Verify 500 masks internal error in response body while logging it.
	logBuf.Reset()
	resp500, err := app.Test(httptest.NewRequest(http.MethodGet, "/secret", nil))
	if err != nil {
		t.Fatalf("app.Test /secret failed: %v", err)
	}
	body500, _ := io.ReadAll(resp500.Body)
	if strings.TrimSpace(string(body500)) != "Internal Server Error" {
		t.Errorf("500 body = %q, want %q", string(body500), "Internal Server Error")
	}
	if !strings.Contains(logBuf.String(), "db password leaked") {
		t.Errorf("expected raw error in log context, got %s", logBuf.String())
	}

	// 6. Verify 400 preserves original error message.
	resp400, err := app.Test(httptest.NewRequest(http.MethodGet, "/bad", nil))
	if err != nil {
		t.Fatalf("app.Test /bad failed: %v", err)
	}
	body400, _ := io.ReadAll(resp400.Body)
	if strings.TrimSpace(string(body400)) != "missing url parameter" {
		t.Errorf("400 body = %q, want %q", string(body400), "missing url parameter")
	}
}
