package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"os/signal"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/lmittmann/tint"
	"github.com/mattn/go-isatty"
	pkgerr "github.com/pkg/errors"
	"gopkg.in/natefinch/lumberjack.v2"

	"boot.dev/linko/internal/build"
	"boot.dev/linko/internal/linkoerr"
	"boot.dev/linko/internal/store"
)

func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)

	httpPort := flag.Int("port", 8899, "port to listen on")
	dataDir := flag.String("data", "./data", "directory to store data")
	flag.Parse()

	status := run(ctx, cancel, *httpPort, *dataDir)
	cancel()
	os.Exit(status)
}

type closeFunc func() error

func initializeLogger(logFile string) (*slog.Logger, closeFunc, error) {
	debugHandler := tint.NewTextHandler(os.Stderr, &tint.Options{
		Level:       slog.LevelDebug,
		ReplaceAttr: replaceAttr,
		NoColor:     !(isatty.IsTerminal(os.Stderr.Fd()) || isatty.IsCygwinTerminal(os.Stderr.Fd())),
	})
	if len(logFile) > 0 {
		logger := &lumberjack.Logger{
			Filename:   logFile,
			MaxSize:    1,
			MaxAge:     28,
			MaxBackups: 10,
			LocalTime:  false,
			Compress:   true,
		}
		// 		file, err := os.OpenFile(logFile, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0644)
		// 		bufferedFile := bufio.NewWriterSize(file, 8192)
		// 		if err != nil {
		// 			return nil, nil, fmt.Errorf("failed to open log file: %w", err)
		// 		}
		//
		// 		// multiWriter := io.MultiWriter(os.Stderr, bufferedFile)
		closeFunc := func() error {
			return logger.Close()
		}

		infoHandler := slog.NewJSONHandler(logger, &slog.HandlerOptions{
			Level:       slog.LevelInfo,
			ReplaceAttr: replaceAttr,
		})

		multiHandler := slog.NewMultiHandler(
			debugHandler,
			infoHandler,
		)
		return slog.New(multiHandler), closeFunc, nil
	}

	closeFunc := func() error {
		return nil
	}
	return slog.New(debugHandler), closeFunc, nil
}

type stackTracer interface {
	error
	StackTrace() pkgerr.StackTrace
}

func errorAttrs(err error) []slog.Attr {
	attrs := []slog.Attr{
		slog.String("message", err.Error()),
	}
	if stackErr, ok := errors.AsType[stackTracer](err); ok {
		attrs = append(attrs, slog.String("stack_trace", fmt.Sprintf("%+v",
			stackErr.StackTrace())))
	}
	attrs = append(attrs, linkoerr.Attrs(err)...)
	return attrs
}

type multiError interface {
	error
	Unwrap() []error
}

func replaceAttr(groups []string, a slog.Attr) slog.Attr {
	redactedKeys := []string{"password", "key", "apikey", "secret", "pin", "creditcardno", "user"}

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

func run(ctx context.Context, cancel context.CancelFunc, httpPort int, dataDir string) int {
	env := os.Getenv("ENV")

	hostname, err := os.Hostname()
	if err != nil {
		hostname = "unknown"
	}

	tpShutdown, err := initTracing(context.Background())

	logFile := strings.TrimSpace(os.Getenv("LINKO_LOG_FILE"))
	logger, closeLogger, err := initializeLogger(logFile)
	if err != nil {
		fmt.Fprintf(os.Stderr, "failed to initialize logger: %v\n", err)
		return 1
	}

	logger = logger.With(
		slog.String("git_sha", build.GitSHA),
		slog.String("build_time", build.BuildTime),
		slog.String("env", env),
		slog.String("hostname", hostname),
	)

	defer func() {
		err := closeLogger()
		if err != nil {
			logger.Error("logger cleanup error", slog.Any("error", err))
		}
	}()
	defer func() {
		err := tpShutdown(ctx)
		if err != nil {
			logger.Error("trace provider shutdown error", slog.Any("error", err))
		}
	}()

	st, err := store.New(dataDir, logger)
	if err != nil {
		logger.Error("failed to create store", slog.Any("error", err))
		return 1
	}
	s := newServer(*st, httpPort, cancel, logger)
	var serverErr error
	go func() {
		serverErr = s.start()
	}()

	<-ctx.Done()
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	logger.Debug("Linko is shutting down")
	if err := s.shutdown(shutdownCtx); err != nil {
		logger.Error("failed to shutdown server", slog.Any("error", err))
		return 1
	}
	if serverErr != nil {
		logger.Error("server error", slog.Any("error", serverErr))
		return 1
	}
	return 0
}
