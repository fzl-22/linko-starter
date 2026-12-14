package middleware

import (
	"crypto/rand"
	"strings"
	"unicode"

	"github.com/gofiber/fiber/v3"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"

	"boot.dev/linko/internal/platform/observability"
)

const (
	RequestIDHeader = "X-Request-ID"
	maxRequestIDLen = 128
)

func RequestID() fiber.Handler {
	return func(c fiber.Ctx) error {
		// Clone off fasthttp's pooled buffer because Fiber response headers,
		// request context values, and OpenTelemetry span attributes outlive
		// the handler call.
		requestID := strings.Clone(strings.TrimSpace(c.Get(RequestIDHeader)))
		if !isValidRequestID(requestID) {
			requestID = rand.Text()
		}

		c.Set(RequestIDHeader, requestID)
		c.SetContext(observability.WithRequestID(c.Context(), requestID))
		if span := trace.SpanFromContext(c.Context()); span.IsRecording() {
			span.SetAttributes(attribute.String("request_id", requestID))
		}

		return c.Next()
	}
}

func isValidRequestID(id string) bool {
	if id == "" || len(id) > maxRequestIDLen {
		return false
	}
	return strings.IndexFunc(id, unicode.IsControl) == -1
}
