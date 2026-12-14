package observability

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"strings"
	"time"

	"go.opentelemetry.io/contrib/instrumentation/runtime"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/exporters/otlp/otlplog/otlploghttp"
	"go.opentelemetry.io/otel/exporters/otlp/otlpmetric/otlpmetrichttp"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp"
	otellog "go.opentelemetry.io/otel/log"
	"go.opentelemetry.io/otel/propagation"
	sdklog "go.opentelemetry.io/otel/sdk/log"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/trace"

	"boot.dev/linko/internal/build"
	"boot.dev/linko/internal/pkg/errattr"
)

const (
	InstrumentationName = "boot.dev/linko"
	metricExportPeriod  = 15 * time.Second
)

// TelemetryConfig configures Linko's vendor-neutral OpenTelemetry OTLP pipeline.
type TelemetryConfig struct {
	ServiceName          string
	Env                  string
	Hostname             string
	Endpoint             string
	Headers              map[string]string
	LogForwardingEnabled bool
	MetricsTemporality   string // "delta" or "cumulative"
}

// Telemetry holds the initialized OpenTelemetry SDK providers so main can flush
// and shut them down deterministically on SIGINT/SIGTERM.
type Telemetry struct {
	TracerProvider *sdktrace.TracerProvider
	MeterProvider  *sdkmetric.MeterProvider
	LoggerProvider *sdklog.LoggerProvider
}

// Enabled reports whether remote OTLP export is active.
func (t *Telemetry) Enabled() bool {
	return t != nil && t.TracerProvider != nil
}

// LogLogger returns an OpenTelemetry Logger backed by LoggerProvider when log
// forwarding is enabled, or nil when disabled.
func (t *Telemetry) LogLogger() otellog.Logger {
	if t == nil || t.LoggerProvider == nil {
		return nil
	}
	return t.LoggerProvider.Logger(InstrumentationName)
}

// Shutdown flushes and shuts down all active OpenTelemetry SDK providers.
func (t *Telemetry) Shutdown(ctx context.Context) error {
	if t == nil {
		return nil
	}
	var errs []error
	if t.LoggerProvider != nil {
		if err := t.LoggerProvider.Shutdown(ctx); err != nil {
			errs = append(errs, fmt.Errorf("shutdown otel logger provider: %w", err))
		}
	}
	if t.MeterProvider != nil {
		if err := t.MeterProvider.Shutdown(ctx); err != nil {
			errs = append(errs, fmt.Errorf("shutdown otel meter provider: %w", err))
		}
	}
	if t.TracerProvider != nil {
		if err := t.TracerProvider.Shutdown(ctx); err != nil {
			errs = append(errs, fmt.Errorf("shutdown otel tracer provider: %w", err))
		}
	}
	return errors.Join(errs...)
}

// InitTelemetry configures global W3C TraceContext + Baggage propagation and,
// when cfg.Endpoint is non-empty, initializes OTLP/HTTP trace, metric (including
// Go runtime metrics), and optional log exporters.
// When cfg.Endpoint is empty, OTLP export is disabled cleanly (no-op providers).
func InitTelemetry(ctx context.Context, cfg TelemetryConfig) (*Telemetry, error) {
	otel.SetTextMapPropagator(propagation.NewCompositeTextMapPropagator(
		propagation.TraceContext{},
		propagation.Baggage{},
	))

	if strings.TrimSpace(cfg.Endpoint) == "" {
		return &Telemetry{}, nil
	}

	serviceName := strings.TrimSpace(cfg.ServiceName)
	if serviceName == "" {
		serviceName = "linko"
	}

	res, err := resource.New(
		ctx,
		resource.WithTelemetrySDK(),
		resource.WithProcessRuntimeDescription(),
		resource.WithAttributes(
			attribute.String("service.name", serviceName),
			attribute.String("service.version", build.GitSHA),
			attribute.String("deployment.environment.name", cfg.Env),
			attribute.String("deployment.environment", cfg.Env),
			attribute.String("host.name", cfg.Hostname),
		),
	)
	if err != nil {
		return nil, fmt.Errorf("build otel resource: %w", err)
	}

	traceURL, err := signalEndpointURL(cfg.Endpoint, "/v1/traces")
	if err != nil {
		return nil, fmt.Errorf("build otlp traces url: %w", err)
	}
	traceOpts := []otlptracehttp.Option{otlptracehttp.WithEndpointURL(traceURL)}
	if len(cfg.Headers) > 0 {
		traceOpts = append(traceOpts, otlptracehttp.WithHeaders(cfg.Headers))
	}
	traceExp, err := otlptracehttp.New(ctx, traceOpts...)
	if err != nil {
		return nil, fmt.Errorf("create otlp trace exporter: %w", err)
	}
	tp := sdktrace.NewTracerProvider(
		sdktrace.WithBatcher(traceExp),
		sdktrace.WithResource(res),
	)

	metricURL, err := signalEndpointURL(cfg.Endpoint, "/v1/metrics")
	if err != nil {
		_ = tp.Shutdown(ctx)
		return nil, fmt.Errorf("build otlp metrics url: %w", err)
	}
	metricOpts := []otlpmetrichttp.Option{otlpmetrichttp.WithEndpointURL(metricURL)}
	if len(cfg.Headers) > 0 {
		metricOpts = append(metricOpts, otlpmetrichttp.WithHeaders(cfg.Headers))
	}
	if strings.EqualFold(cfg.MetricsTemporality, "delta") {
		metricOpts = append(metricOpts, otlpmetrichttp.WithTemporalitySelector(deltaTemporalitySelector))
	}
	metricExp, err := otlpmetrichttp.New(ctx, metricOpts...)
	if err != nil {
		_ = tp.Shutdown(ctx)
		return nil, fmt.Errorf("create otlp metric exporter: %w", err)
	}
	mp := sdkmetric.NewMeterProvider(
		sdkmetric.WithReader(sdkmetric.NewPeriodicReader(metricExp, sdkmetric.WithInterval(metricExportPeriod))),
		sdkmetric.WithResource(res),
	)

	if err := runtime.Start(
		runtime.WithMeterProvider(mp),
		runtime.WithMinimumReadMemStatsInterval(metricExportPeriod),
	); err != nil {
		_ = mp.Shutdown(ctx)
		_ = tp.Shutdown(ctx)
		return nil, fmt.Errorf("start go runtime otel metrics: %w", err)
	}

	var lp *sdklog.LoggerProvider
	if cfg.LogForwardingEnabled {
		logURL, err := signalEndpointURL(cfg.Endpoint, "/v1/logs")
		if err != nil {
			_ = mp.Shutdown(ctx)
			_ = tp.Shutdown(ctx)
			return nil, fmt.Errorf("build otlp logs url: %w", err)
		}
		logOpts := []otlploghttp.Option{otlploghttp.WithEndpointURL(logURL)}
		if len(cfg.Headers) > 0 {
			logOpts = append(logOpts, otlploghttp.WithHeaders(cfg.Headers))
		}
		logExp, err := otlploghttp.New(ctx, logOpts...)
		if err != nil {
			_ = mp.Shutdown(ctx)
			_ = tp.Shutdown(ctx)
			return nil, fmt.Errorf("create otlp log exporter: %w", err)
		}
		lp = sdklog.NewLoggerProvider(
			sdklog.WithProcessor(sdklog.NewBatchProcessor(logExp)),
			sdklog.WithResource(res),
		)
	}

	otel.SetTracerProvider(tp)
	otel.SetMeterProvider(mp)

	return &Telemetry{
		TracerProvider: tp,
		MeterProvider:  mp,
		LoggerProvider: lp,
	}, nil
}

// signalEndpointURL appends the signal-specific path (/v1/traces, /v1/metrics,
// /v1/logs) to a base OTLP endpoint URL, because otlp*http.WithEndpointURL
// treats the URL path literally rather than appending /v1/<signal>.
func signalEndpointURL(baseEndpoint, signalPath string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(baseEndpoint))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
		return "", fmt.Errorf("invalid OTLP base endpoint %q", baseEndpoint)
	}
	trimmedPath := strings.TrimRight(u.Path, "/")
	if !strings.HasSuffix(trimmedPath, signalPath) {
		u.Path = trimmedPath + signalPath
	} else {
		u.Path = trimmedPath
	}
	u.RawPath = ""
	return u.String(), nil
}

// deltaTemporalitySelector implements New Relic's recommended OTLP temporality
// preference: Delta for monotonic counters and histograms, Cumulative for
// gauges and up-down counters.
func deltaTemporalitySelector(kind sdkmetric.InstrumentKind) metricdata.Temporality {
	switch kind {
	case sdkmetric.InstrumentKindCounter,
		sdkmetric.InstrumentKindObservableCounter,
		sdkmetric.InstrumentKindHistogram:
		return metricdata.DeltaTemporality
	default:
		return metricdata.CumulativeTemporality
	}
}

// StartSpan starts a child OpenTelemetry span using Linko's tracer and returns
// the derived context alongside the span. When tracing is disabled, Start returns
// a zero-allocation no-op span.
func StartSpan(ctx context.Context, name string, opts ...trace.SpanStartOption) (context.Context, trace.Span) {
	if ctx == nil {
		ctx = context.Background()
	}
	return otel.Tracer(InstrumentationName).Start(ctx, name, opts...)
}

// RecordError records err on the active OpenTelemetry span in ctx (if recording),
// applying Linko's ReplaceAttr PII redaction to structured errattr fields,
// attaching pkg/errors stack traces when available, and marking the span status
// as codes.Error so APM backends (New Relic Errors Inbox, Elastic APM, Jaeger)
// surface the failure.
func RecordError(ctx context.Context, err error) {
	if ctx == nil || err == nil {
		return
	}
	span := trace.SpanFromContext(ctx)
	if !span.IsRecording() {
		return
	}

	attrs, hasPkgStack := buildRedactedErrorAttributes(err)
	opts := []trace.EventOption{trace.WithAttributes(attrs...)}
	if !hasPkgStack {
		opts = append(opts, trace.WithStackTrace(true))
	}
	span.RecordError(err, opts...)
	span.SetStatus(codes.Error, err.Error())
}

func buildRedactedErrorAttributes(err error) ([]attribute.KeyValue, bool) {
	var out []attribute.KeyValue
	hasPkgStack := false

	if stackErr, ok := errors.AsType[stackTracer](err); ok {
		if st := stackErr.StackTrace(); len(st) > 0 {
			out = append(out, attribute.String("exception.stacktrace", fmt.Sprintf("%+v", st)))
			hasPkgStack = true
		}
	}

	rawAttrs := errattr.Attrs(err)
	for _, a := range rawAttrs {
		collectRedactedOTelAttrs(&out, "", a)
	}

	return out, hasPkgStack
}

func collectRedactedOTelAttrs(dst *[]attribute.KeyValue, prefix string, a slog.Attr) {
	a.Value = a.Value.Resolve()
	if a.Equal(slog.Attr{}) {
		return
	}

	if a.Value.Kind() == slog.KindGroup {
		nextPrefix := prefix
		if a.Key != "" {
			if prefix == "" {
				nextPrefix = a.Key
			} else {
				nextPrefix = prefix + "." + a.Key
			}
		}
		for _, sub := range a.Value.Group() {
			collectRedactedOTelAttrs(dst, nextPrefix, sub)
		}
		return
	}

	redacted := ReplaceAttr(nil, a)
	redacted.Value = redacted.Value.Resolve()
	if redacted.Equal(slog.Attr{}) {
		return
	}
	if redacted.Value.Kind() == slog.KindGroup {
		nextPrefix := prefix
		if redacted.Key != "" {
			if prefix == "" {
				nextPrefix = redacted.Key
			} else {
				nextPrefix = prefix + "." + redacted.Key
			}
		}
		for _, sub := range redacted.Value.Group() {
			collectRedactedOTelAttrs(dst, nextPrefix, sub)
		}
		return
	}

	key := redacted.Key
	if prefix != "" && key != "" {
		key = prefix + "." + key
	}
	if key == "" {
		return
	}
	*dst = append(*dst, slogValueToOTelKeyValue(key, redacted.Value))
}

func slogValueToOTelKeyValue(key string, v slog.Value) attribute.KeyValue {
	switch v.Kind() {
	case slog.KindString:
		return attribute.String(key, v.String())
	case slog.KindInt64:
		return attribute.Int64(key, v.Int64())
	case slog.KindUint64:
		u := v.Uint64()
		if u <= 1<<63-1 {
			return attribute.Int64(key, int64(u))
		}
		return attribute.String(key, fmt.Sprintf("%d", u))
	case slog.KindFloat64:
		return attribute.Float64(key, v.Float64())
	case slog.KindBool:
		return attribute.Bool(key, v.Bool())
	case slog.KindDuration:
		return attribute.String(key, v.Duration().String())
	case slog.KindTime:
		return attribute.String(key, v.Time().UTC().Format(time.RFC3339Nano))
	default:
		return attribute.String(key, fmt.Sprint(v.Any()))
	}
}
