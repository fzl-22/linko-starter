package middleware

import (
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gofiber/fiber/v3"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/trace"

	"boot.dev/linko/internal/platform/observability"
)

type fiberHeaderCarrier struct {
	c fiber.Ctx
}

func (fc fiberHeaderCarrier) Get(key string) string {
	return strings.Clone(fc.c.Get(key))
}

func (fc fiberHeaderCarrier) Set(key, val string) {
	fc.c.Set(key, val)
}

func (fc fiberHeaderCarrier) Keys() []string {
	reqHeaders := fc.c.GetReqHeaders()
	keys := make([]string, 0, len(reqHeaders))
	for k := range reqHeaders {
		keys = append(keys, strings.Clone(k))
	}
	return keys
}

// OTel instruments inbound Fiber HTTP requests with vendor-neutral OpenTelemetry
// server spans (W3C TraceContext propagation) and the standard
// http.server.request.duration histogram metric required by New Relic, Elastic,
// Grafana, and CloudWatch APM views.
// Health and readiness probes (/healthz, /readyz) are skipped so orchestrator
// polling never skews latency percentiles or burns ingest quota.
func OTel() fiber.Handler {
	var (
		histOnce sync.Once
		reqDur   metric.Float64Histogram
	)

	getHistogram := func() metric.Float64Histogram {
		histOnce.Do(func() {
			reqDur, _ = otel.Meter(observability.InstrumentationName).Float64Histogram(
				"http.server.request.duration",
				metric.WithUnit("s"),
				metric.WithDescription("Duration of HTTP server requests."),
			)
		})
		return reqDur
	}

	return func(c fiber.Ctx) error {
		if IsProbePath(c.Path()) {
			return c.Next()
		}

		start := time.Now()
		method := strings.Clone(c.Method())
		scheme := strings.Clone(c.Protocol())
		rawPath := strings.Clone(c.Path())

		parentCtx := otel.GetTextMapPropagator().Extract(c.Context(), fiberHeaderCarrier{c: c})
		spanCtx, span := observability.StartSpan(
			parentCtx,
			method,
			trace.WithSpanKind(trace.SpanKindServer),
		)
		defer span.End()

		c.SetContext(spanCtx)

		err := c.Next()

		elapsed := time.Since(start).Seconds()
		status := c.Response().StatusCode()

		route := "/*"
		if r := c.Route(); r != nil && r.Path != "" {
			if r.Path != "/" || rawPath == "/" {
				route = r.Path
			}
		}

		metricAttrs := make([]attribute.KeyValue, 0, 5)
		metricAttrs = append(metricAttrs,
			attribute.String("http.request.method", method),
			attribute.String("http.route", route),
			attribute.Int("http.response.status_code", status),
			attribute.String("url.scheme", scheme),
		)
		if status >= fiber.StatusInternalServerError {
			metricAttrs = append(metricAttrs, attribute.String("error.type", strconv.Itoa(status)))
		}

		if hist := getHistogram(); hist != nil {
			hist.Record(spanCtx, elapsed, metric.WithAttributes(metricAttrs...))
		}

		if span.IsRecording() {
			span.SetName(method + " " + route)
			span.SetAttributes(metricAttrs...)
			span.SetAttributes(
				attribute.String("url.path", rawPath),
				attribute.String("client.address", RedactIP(c.IP())),
			)
			if ua := strings.Clone(c.Get(fiber.HeaderUserAgent)); ua != "" {
				span.SetAttributes(attribute.String("user_agent.original", ua))
			}
			if status >= fiber.StatusInternalServerError {
				span.SetStatus(codes.Error, http.StatusText(status))
			}
		}

		return err
	}
}
