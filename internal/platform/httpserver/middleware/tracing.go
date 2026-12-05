package middleware

import (
	"strings"

	"github.com/gofiber/fiber/v3"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/trace"
)

func Tracing(tracer trace.Tracer, operationName string) fiber.Handler {
	if operationName == "" {
		operationName = "http.server"
	}

	return func(c fiber.Ctx) error {
		reqHeaders := make(propagation.MapCarrier)
		for k, vals := range c.GetReqHeaders() {
			if len(vals) > 0 {
				reqHeaders[strings.ToLower(k)] = vals[0]
			}
		}

		parentCtx := otel.GetTextMapPropagator().Extract(c.Context(), reqHeaders)

		method := strings.Clone(c.Method())
		path := strings.Clone(c.Path())

		spanCtx, span := tracer.Start(
			parentCtx,
			operationName,
			trace.WithSpanKind(trace.SpanKindServer),
			trace.WithAttributes(
				attribute.String("http.request.method", method),
				attribute.String("url.path", path),
			),
		)
		defer span.End()

		c.SetContext(spanCtx)

		err := c.Next()

		status := c.Response().StatusCode()
		span.SetAttributes(attribute.Int("http.response.status_code", status))
		if status >= 500 {
			span.SetStatus(codes.Error, "HTTP server error")
		}

		return err
	}
}
