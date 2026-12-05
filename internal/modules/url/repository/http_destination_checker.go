package repository

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/newrelic/go-agent/v3/newrelic"

	"boot.dev/linko/internal/modules/url/domain"
)

const defaultDestinationTimeout = 10 * time.Second

type HTTPDestinationChecker struct {
	client *http.Client
}

func NewHTTPDestinationChecker() domain.DestinationChecker {
	return &HTTPDestinationChecker{
		// newrelic.NewRoundTripper automatically starts an ExternalSegment,
		// injects distributed-tracing headers, records resp.StatusCode via
		// seg.Response, and ends the segment when a Transaction is in ctx.
		client: &http.Client{
			Timeout:   defaultDestinationTimeout,
			Transport: newrelic.NewRoundTripper(nil),
		},
	}
}

func (c *HTTPDestinationChecker) Verify(ctx context.Context, targetURL string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
	if err != nil {
		return fmt.Errorf("failed to create request: %w", err)
	}

	resp, err := c.client.Do(req)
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
