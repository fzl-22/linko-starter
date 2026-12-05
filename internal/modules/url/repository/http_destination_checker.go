package repository

import (
	"context"
	"fmt"
	"io"
	"net/http"

	"github.com/newrelic/go-agent/v3/newrelic"

	"boot.dev/linko/internal/modules/url/domain"
)

type HTTPDestinationChecker struct {
	client *http.Client
}

func NewHTTPDestinationChecker() domain.DestinationChecker {
	return &HTTPDestinationChecker{
		client: &http.Client{},
	}
}

func (c *HTTPDestinationChecker) Verify(ctx context.Context, targetURL string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
	if err != nil {
		return fmt.Errorf("failed to create request: %w", err)
	}

	// Record the outbound call as an external segment and inject New Relic
	// distributed-tracing headers so downstream services can link their
	// transactions to the same trace.
	if txn := newrelic.FromContext(ctx); txn != nil {
		defer newrelic.StartExternalSegment(txn, req).End()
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
