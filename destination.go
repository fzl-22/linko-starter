package main

import (
	"context"
	"fmt"
	"io"
	"net/http"

	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
)

func checkDestination(ctx context.Context, targetURL string) error {
	ctx, span := tracer.Start(ctx, "http.verify_destination")
	defer span.End()

	// Instrument the outbound HTTP client for distributed tracing:
	// - Records an "HTTP GET" client child span with URL, method, and status code attributes.
	// - Injects trace context headers (e.g., traceparent) into the request so downstream
	//   OpenTelemetry-enabled services link their spans to the same trace.
	client := http.Client{
		Transport: otelhttp.NewTransport(http.DefaultTransport),
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
	if err != nil {
		return fmt.Errorf("failed to create request: %w", err)
	}

	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("destination unreachable: %w", err)
	}
	defer resp.Body.Close()
	_, _ = io.ReadAll(resp.Body)
	if resp.StatusCode >= 400 {
		return fmt.Errorf("destination returned status %d", resp.StatusCode)
	}
	return nil
}
