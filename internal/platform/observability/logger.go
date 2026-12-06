package observability

import (
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/url"
	"os"
	"slices"
	"strings"

	"github.com/lmittmann/tint"
	"github.com/mattn/go-isatty"
	"github.com/newrelic/go-agent/v3/newrelic"
	pkgerr "github.com/pkg/errors"
	"gopkg.in/natefinch/lumberjack.v2"

	"boot.dev/linko/internal/build"
	"boot.dev/linko/internal/pkg/errattr"
)

type CloseFunc func() error

// LoggerConfig carries the logger settings that Linko owns and reads through
// its own configuration (Viper), so they work from .env, environment
// variables, or CLI flags.
type LoggerConfig struct {
	LogFile               string
	Env                   string
	Level                 string
	Hostname              string
	NewRelic              *newrelic.Application
	NewRelicLogForwarding bool
	Stderr                io.Writer // optional; defaults to os.Stderr
}

// ParseLogLevel resolves the configured log level string, defaulting to INFO in
// production and DEBUG in non-production environments when level is empty.
func ParseLogLevel(level, env string) (slog.Level, error) {
	normalized := strings.ToLower(strings.TrimSpace(level))
	if normalized == "" {
		if strings.EqualFold(strings.TrimSpace(env), "production") {
			return slog.LevelInfo, nil
		}
		return slog.LevelDebug, nil
	}

	switch normalized {
	case "debug":
		return slog.LevelDebug, nil
	case "info":
		return slog.LevelInfo, nil
	case "warn", "warning":
		return slog.LevelWarn, nil
	case "error":
		return slog.LevelError, nil
	default:
		return slog.LevelInfo, fmt.Errorf("unsupported log level %q", level)
	}
}

// NewLogger builds a slog logger from cfg.
// In production (Env == "production"), console output writes single-line JSON
// to stderr for container log collectors; otherwise it writes human-readable
// tint text.
func NewLogger(cfg LoggerConfig) (*slog.Logger, CloseFunc, error) {
	consoleLevel, err := ParseLogLevel(cfg.Level, cfg.Env)
	if err != nil {
		return nil, nil, err
	}

	stderrWriter := cfg.Stderr
	if stderrWriter == nil {
		stderrWriter = os.Stderr
	}

	var consoleHandler slog.Handler
	if strings.EqualFold(strings.TrimSpace(cfg.Env), "production") {
		consoleHandler = slog.NewJSONHandler(stderrWriter, &slog.HandlerOptions{
			Level:       consoleLevel,
			ReplaceAttr: ReplaceAttr,
		})
	} else {
		noColor := true
		if f, ok := stderrWriter.(*os.File); ok {
			noColor = !(isatty.IsTerminal(f.Fd()) || isatty.IsCygwinTerminal(f.Fd()))
		}
		consoleHandler = tint.NewTextHandler(stderrWriter, &tint.Options{
			Level:       consoleLevel,
			ReplaceAttr: ReplaceAttr,
			NoColor:     noColor,
		})
	}

	handlers := []slog.Handler{consoleHandler}
	closeFn := func() error { return nil }

	// File and New Relic sinks never drop below INFO (so DEBUG logs stay on local
	// stderr), while honoring stricter operator thresholds like WARN or ERROR.
	sinkLevel := max(slog.LevelInfo, consoleLevel)

	if len(cfg.LogFile) > 0 {
		rotator := &lumberjack.Logger{
			Filename:   cfg.LogFile,
			MaxSize:    1,
			MaxAge:     28,
			MaxBackups: 10,
			LocalTime:  false,
			Compress:   true,
		}
		closeFn = rotator.Close

		fileHandler := slog.NewJSONHandler(rotator, &slog.HandlerOptions{
			Level:       sinkLevel,
			ReplaceAttr: ReplaceAttr,
		})
		handlers = append(handlers, fileHandler)
	}

	if cfg.NewRelic != nil && cfg.NewRelicLogForwarding {
		handlers = append(handlers, newNewRelicLogHandler(cfg.NewRelic, sinkLevel))
	}

	var rootHandler slog.Handler
	if len(handlers) == 1 {
		rootHandler = handlers[0]
	} else {
		rootHandler = slog.NewMultiHandler(handlers...)
	}

	enriched := slog.New(WrapContextHandler(rootHandler)).With(
		slog.String("git_sha", build.GitSHA),
		slog.String("build_time", build.BuildTime),
		slog.String("env", cfg.Env),
		slog.String("hostname", cfg.Hostname),
	)

	return enriched, closeFn, nil
}

type stackTracer interface {
	error
	StackTrace() pkgerr.StackTrace
}

type multiError interface {
	error
	Unwrap() []error
}

var redactedKeys = []string{"password", "key", "apikey", "secret", "pin", "creditcardno", "user"}

func errorAttrs(err error) []slog.Attr {
	attrs := []slog.Attr{
		slog.String("message", err.Error()),
	}
	if stackErr, ok := errors.AsType[stackTracer](err); ok {
		attrs = append(attrs, slog.String("stack_trace", fmt.Sprintf("%+v", stackErr.StackTrace())))
	}
	attrs = append(attrs, errattr.Attrs(err)...)
	return attrs
}

func ReplaceAttr(_ []string, a slog.Attr) slog.Attr {
	if slices.Contains(redactedKeys, a.Key) {
		return slog.String(a.Key, "[REDACTED]")
	}

	if a.Value.Kind() == slog.KindString {
		if u, err := url.Parse(a.Value.String()); err == nil && u.User != nil {
			if _, hasPassword := u.User.Password(); hasPassword {
				u.User = url.UserPassword(u.User.Username(), "REDACTED")
				return slog.String(a.Key, u.String())
			}
		}
	}

	if a.Key != "error" {
		return a
	}
	err, ok := a.Value.Any().(error)
	if !ok {
		return a
	}

	if multiErr, ok := errors.AsType[multiError](err); ok {
		unwrapped := multiErr.Unwrap()
		groupAttrs := make([]slog.Attr, 0, len(unwrapped))
		for i, subErr := range unwrapped {
			groupAttrs = append(groupAttrs, slog.GroupAttrs(
				fmt.Sprintf("error_%d", i+1),
				errorAttrs(subErr)...,
			))
		}
		return slog.GroupAttrs("errors", groupAttrs...)
	}

	return slog.GroupAttrs("error", errorAttrs(err)...)
}
