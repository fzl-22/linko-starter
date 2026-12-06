package observability

import (
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"slices"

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
	Hostname              string
	NewRelic              *newrelic.Application
	NewRelicLogForwarding bool
}

// NewLogger builds a slog logger from cfg.
func NewLogger(cfg LoggerConfig) (*slog.Logger, CloseFunc, error) {
	debugHandler := tint.NewTextHandler(os.Stderr, &tint.Options{
		Level:       slog.LevelDebug,
		ReplaceAttr: ReplaceAttr,
		NoColor:     !(isatty.IsTerminal(os.Stderr.Fd()) || isatty.IsCygwinTerminal(os.Stderr.Fd())),
	})

	handlers := []slog.Handler{debugHandler}
	closeFn := func() error { return nil }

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

		infoHandler := slog.NewJSONHandler(rotator, &slog.HandlerOptions{
			Level:       slog.LevelInfo,
			ReplaceAttr: ReplaceAttr,
		})
		handlers = append(handlers, infoHandler)
	}

	if cfg.NewRelic != nil && cfg.NewRelicLogForwarding {
		handlers = append(handlers, newNewRelicLogHandler(cfg.NewRelic, slog.LevelInfo))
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
