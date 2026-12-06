package observability

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/newrelic/go-agent/v3/newrelic"

	"boot.dev/linko/internal/pkg/errattr"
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

// NoticeError reports err to the active New Relic transaction in ctx (if any),
// preserving pkg/errors stack traces and applying ReplaceAttr PII redaction to
// attached errattr attributes.
func NoticeError(ctx context.Context, err error) {
	if ctx == nil || err == nil {
		return
	}
	txn := newrelic.FromContext(ctx)
	if txn == nil {
		return
	}
	txn.NoticeError(toNewRelicError(err))
}

func toNewRelicError(err error) newrelic.Error {
	nrErr := newrelic.Error{
		Message: err.Error(),
		Class:   fmt.Sprintf("%T", rootCause(err)),
	}

	if stackErr, ok := errors.AsType[stackTracer](err); ok {
		frames := stackErr.StackTrace()
		if len(frames) > 0 {
			pcs := make([]uintptr, len(frames))
			for i, f := range frames {
				pcs[i] = uintptr(f)
			}
			nrErr.Stack = pcs
		}
	}

	if attrs := errattr.Attrs(err); len(attrs) > 0 {
		attrMap := make(map[string]any, len(attrs))
		for _, a := range attrs {
			a.Value = a.Value.Resolve()
			if a.Equal(slog.Attr{}) || a.Value.Kind() == slog.KindGroup {
				continue
			}
			redacted := ReplaceAttr(nil, a)
			redacted.Value = redacted.Value.Resolve()
			if redacted.Key != "" {
				attrMap[redacted.Key] = slogValueForNRLog(redacted.Value)
			}
		}
		if len(attrMap) > 0 {
			nrErr.Attributes = attrMap
		}
	}

	return nrErr
}

func rootCause(err error) error {
	for {
		next := errors.Unwrap(err)
		if next == nil {
			return err
		}
		err = next
	}
}
