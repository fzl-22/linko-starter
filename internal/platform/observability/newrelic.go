package observability

import (
	"fmt"

	"github.com/newrelic/go-agent/v3/newrelic"
)

// InitNewRelic builds a New Relic application from the license key and app
// name provided by configuration (see internal/config).
//
// It returns (nil, nil) when no license key is set so local development and
// tests run without New Relic instead of failing startup. Configuration
// options are applied in order, so ConfigFromEnvironment picks up the rest of
// the standard NEW_RELIC_* settings (e.g. NEW_RELIC_ENABLED) and the explicit
// license key and app name override whatever it read.
func InitNewRelic(licenseKey, appName string) (*newrelic.Application, error) {
	if licenseKey == "" {
		return nil, nil
	}

	app, err := newrelic.NewApplication(
		newrelic.ConfigFromEnvironment(),
		newrelic.ConfigLicense(licenseKey),
		newrelic.ConfigAppName(appName),
	)
	if err != nil {
		return nil, fmt.Errorf("initialize new relic application: %w", err)
	}
	return app, nil
}
