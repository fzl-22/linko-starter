package observability

import (
	"fmt"

	"github.com/newrelic/go-agent/v3/newrelic"
)

// NewRelicConfig carries the agent settings that Linko owns and reads through
// its own configuration (Viper), so they work from .env, environment
// variables, or CLI flags.
type NewRelicConfig struct {
	LicenseKey                           string
	AppName                              string
	AppLogForwardingEnabled              bool
	AIMonitoringEnabled                  bool
	CustomInsightsEventsMaxSamplesStored int
}

// InitNewRelic builds a New Relic application from cfg.
//
// It returns (nil, nil) when no license key is set so local development and
// tests run without New Relic instead of failing startup. Configuration
// options are applied in order, so ConfigFromEnvironment picks up the rest of
// the standard NEW_RELIC_* settings (e.g. NEW_RELIC_ENABLED) and the explicit
// options below override whatever it read.
func InitNewRelic(cfg NewRelicConfig) (*newrelic.Application, error) {
	if cfg.LicenseKey == "" {
		return nil, nil
	}

	opts := []newrelic.ConfigOption{
		newrelic.ConfigFromEnvironment(),
		newrelic.ConfigLicense(cfg.LicenseKey),
		newrelic.ConfigAppName(cfg.AppName),
		newrelic.ConfigAppLogForwardingEnabled(cfg.AppLogForwardingEnabled),
		newrelic.ConfigAIMonitoringEnabled(cfg.AIMonitoringEnabled),
		newrelic.ConfigCustomInsightsEventsMaxSamplesStored(cfg.CustomInsightsEventsMaxSamplesStored),
	}

	app, err := newrelic.NewApplication(opts...)
	if err != nil {
		return nil, fmt.Errorf("initialize new relic application: %w", err)
	}
	return app, nil
}
