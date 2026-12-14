package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"boot.dev/linko/internal/config"
	"boot.dev/linko/internal/modules/system"
	urlmodule "boot.dev/linko/internal/modules/url"
	usermodule "boot.dev/linko/internal/modules/user"
	"boot.dev/linko/internal/platform/database"
	"boot.dev/linko/internal/platform/httpserver"
	"boot.dev/linko/internal/platform/observability"
	"boot.dev/linko/internal/platform/security"
	"boot.dev/linko/migrations"
)

func main() {
	// A single shared deadline for the whole shutdown sequence (pre-drain wait +
	// server drain + OpenTelemetry flush), configurable via SHUTDOWN_TIMEOUT.
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()

	cfg, err := config.Load(os.Args[1:])
	if err != nil {
		fmt.Fprintf(os.Stderr, "failed to load configuration: %v\n", err)
		os.Exit(1)
	}
	os.Exit(run(ctx, cancel, cfg))
}

func run(ctx context.Context, cancel context.CancelFunc, cfg config.Config) int {
	var (
		logger      *slog.Logger
		closeLogger observability.CloseFunc
	)
	// Deferred first so file-rotator cleanup runs last, after DB cleanup and
	// the OpenTelemetry flush.
	defer func() {
		if closeLogger == nil {
			return
		}
		if err := closeLogger(); err != nil && logger != nil {
			logger.Error("logger cleanup error", slog.Any("error", err))
		}
	}()

	otlpHeaders, headersErr := cfg.OTLPHeadersMap()

	// OpenTelemetry is initialized before the logger and database so slog records
	// can be forwarded via OTLP Logs when OTEL_LOG_FORWARDING_ENABLED is true and
	// GORM's metric instruments bind to the configured MeterProvider.
	// When OTEL_EXPORTER_OTLP_ENDPOINT is empty, OTLP export is disabled cleanly.
	var (
		telemetry *observability.Telemetry
		otelErr   error
	)
	if headersErr != nil {
		otelErr = headersErr
	} else {
		telemetry, otelErr = observability.InitTelemetry(ctx, observability.TelemetryConfig{
			ServiceName:          cfg.OTELServiceName,
			Env:                  cfg.Env,
			Hostname:             cfg.Hostname,
			Endpoint:             cfg.OTELExporterOTLPEndpoint,
			Headers:              otlpHeaders,
			LogForwardingEnabled: cfg.OTELLogForwardingEnabled,
			MetricsTemporality:   cfg.EffectiveOTELMetricsTemporality(),
		})
	}

	otelShutdownDone := false
	defer func() {
		// Safety net for early-return paths. The normal shutdown path below
		// flushes OpenTelemetry with the shared SHUTDOWN_TIMEOUT deadline, so
		// this only runs when we bail out before reaching it.
		if otelShutdownDone || telemetry == nil {
			return
		}
		flushCtx, flushCancel := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
		defer flushCancel()
		if err := telemetry.Shutdown(flushCtx); err != nil && logger != nil {
			logger.Error("opentelemetry cleanup error", slog.Any("error", err))
		}
	}()

	var err error
	logger, closeLogger, err = observability.NewLogger(observability.LoggerConfig{
		LogFile:    cfg.LogFile,
		Env:        cfg.Env,
		Level:      cfg.LogLevel,
		Hostname:   cfg.Hostname,
		OTelLogger: telemetry.LogLogger(),
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "failed to initialize logger: %v\n", err)
		return 1
	}
	if otelErr != nil {
		logger.Error("failed to initialize opentelemetry", slog.Any("error", otelErr))
		return 1
	}

	db, closeDB, err := database.NewPostgresDB(ctx, database.Config{
		DSN:             cfg.DatabaseURL(),
		SSLEnabled:      cfg.DBSSLEnabled,
		MaxOpenConns:    cfg.DBMaxOpenConns,
		MaxIdleConns:    cfg.DBMaxIdleConns,
		ConnMaxLifetime: cfg.DBConnMaxLifetime,
	})
	if err != nil {
		logger.Error("failed to connect to postgres", slog.Any("error", err))
		return 1
	}
	defer func() {
		if err := closeDB(); err != nil {
			logger.Error("database cleanup error", slog.Any("error", err))
		}
	}()

	if cfg.AutoMigrate {
		if err := database.RunMigrations(ctx, db, migrations.FS, logger); err != nil {
			logger.Error("failed to run database migrations", slog.Any("error", err))
			return 1
		}
	}

	// Feature Modules (Dependency Injection per bounded feature)
	passwordHasher := security.NewBcryptHasher()

	userMod := usermodule.NewModule(db, passwordHasher, logger)
	systemMod := system.NewModule(
		cfg.Env,
		cancel,
		userMod.AuthMiddleware,
		func(pingCtx context.Context) error {
			return database.Ping(pingCtx, db)
		},
	)
	urlMod := urlmodule.NewModule(db, userMod.AuthMiddleware, logger)

	// Note: urlMod registers the catch-all GET /:shortCode route, so it is registered last.
	srv := httpserver.New(httpserver.ServerConfig{
		Port:   cfg.Port,
		Logger: logger,
		Modules: []httpserver.RouteRegistrar{
			systemMod,
			userMod,
			urlMod,
		},
	})

	errCh := make(chan error, 1)
	go func() {
		errCh <- srv.Start()
	}()

	select {
	case err := <-errCh:
		if err != nil {
			logger.Error("server error", slog.Any("error", err))
			return 1
		}
		return 0
	case <-ctx.Done():
		// Unregister the signal handler so a second Ctrl+C / SIGTERM falls
		// through to the default behavior and force-quits the process
		// immediately instead of being swallowed during shutdown.
		cancel()
		systemMod.MarkShuttingDown()
	}

	// One shared deadline for pre-drain propagation, server shutdown, and the
	// OpenTelemetry flush; remaining time carries over between phases instead of
	// each getting its own unbounded budget.
	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
	defer shutdownCancel()

	logger.Info("Linko is shutting down",
		slog.Duration("drain_delay", cfg.ShutdownDrainDelay),
		slog.Duration("shutdown_timeout", cfg.ShutdownTimeout),
	)

	// Keep the HTTP listener open briefly after /readyz flips to 503 so load
	// balancers and orchestrator endpoints stop routing new connections before
	// the listener closes.
	if cfg.ShutdownDrainDelay > 0 {
		drainTimer := time.NewTimer(cfg.ShutdownDrainDelay)
		select {
		case <-drainTimer.C:
		case <-shutdownCtx.Done():
			drainTimer.Stop()
		}
	}

	if err := srv.Shutdown(shutdownCtx); err != nil {
		logger.Error("failed to shutdown server", slog.Any("error", err))
		return 1
	}

	if err := <-errCh; err != nil {
		logger.Error("server error", slog.Any("error", err))
		return 1
	}

	// Flush any buffered traces, metrics, and logs within the remaining shutdown budget.
	if telemetry != nil {
		otelShutdownDone = true
		if err := telemetry.Shutdown(shutdownCtx); err != nil {
			logger.Error("failed to flush opentelemetry providers", slog.Any("error", err))
		}
	}

	return 0
}
