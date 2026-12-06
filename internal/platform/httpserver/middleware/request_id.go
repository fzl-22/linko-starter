package middleware

import (
	"crypto/rand"
	"strings"
	"unicode"

	"github.com/gofiber/fiber/v3"
	"github.com/newrelic/go-agent/v3/newrelic"

	"boot.dev/linko/internal/platform/observability"
)

const (
	RequestIDHeader = "X-Request-ID"
	maxRequestIDLen = 128
)

func RequestID() fiber.Handler {
	return func(c fiber.Ctx) error {
		// Clone off fasthttp's pooled buffer because Fiber response headers,
		// request context values, and New Relic transaction attributes outlive
		// the handler call.
		requestID := strings.Clone(strings.TrimSpace(c.Get(RequestIDHeader)))
		if !isValidRequestID(requestID) {
			requestID = rand.Text()
		}

		c.Set(RequestIDHeader, requestID)
		c.SetContext(observability.WithRequestID(c.Context(), requestID))
		if txn := newrelic.FromContext(c.Context()); txn != nil {
			txn.AddAttribute("request_id", requestID)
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
