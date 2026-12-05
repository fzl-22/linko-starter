package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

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
	// A single shared deadline for the whole shutdown sequence (server +
	// tracing), configurable via SHUTDOWN_TIMEOUT. Previously each phase had
	// its own hard-coded 5s budget, which could add up to ~10s and exceed
	// Docker's default `docker stop` SIGKILL window (10s) mid-flush.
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
	logger, closeLogger, err := observability.NewLogger(cfg.LogFile, cfg.Env, cfg.Hostname)
	if err != nil {
		fmt.Fprintf(os.Stderr, "failed to initialize logger: %v\n", err)
		return 1
	}
	defer func() {
		if err := closeLogger(); err != nil {
			logger.Error("logger cleanup error", slog.Any("error", err))
		}
	}()

	tracer, tpShutdown, err := observability.InitTracing(ctx)
	if err != nil {
		logger.Error("failed to initialize tracing", slog.Any("error", err))
		return 1
	}
	tracerShutdownDone := false
	defer func() {
		// Safety net for early-return paths. The normal shutdown path below
		// flushes the tracer with the shared SHUTDOWN_TIMEOUT deadline, so
		// this only runs when we bail out before reaching it.
		if tracerShutdownDone {
			return
		}
		shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
		defer shutdownCancel()
		if err := tpShutdown(shutdownCtx); err != nil {
			logger.Error("trace provider shutdown error", slog.Any("error", err))
		}
	}()

	db, closeDB, err := database.NewPostgresDB(ctx, database.Config{
		DSN:             cfg.DatabaseDSN,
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
	passwordHasher := security.NewBcryptHasher(tracer)

	userMod := usermodule.NewModule(db, passwordHasher, logger, tracer)
	systemMod := system.NewModule(cfg.Env, cancel, userMod.AuthMiddleware, tracer)
	urlMod := urlmodule.NewModule(db, userMod.AuthMiddleware, logger, tracer)

	// Note: urlMod registers the catch-all GET /:shortCode route, so it is registered last.
	srv := httpserver.New(httpserver.ServerConfig{
		Port:   cfg.Port,
		Logger: logger,
		Tracer: tracer,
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

	// One shared deadline for server shutdown and the tracer flush; remaining
	// time carries over between phases instead of each getting its own budget.
	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
	defer shutdownCancel()

	logger.Debug("Linko is shutting down")
	if err := srv.Shutdown(shutdownCtx); err != nil {
		logger.Error("failed to shutdown server", slog.Any("error", err))
		return 1
	}

	if err := <-errCh; err != nil {
		logger.Error("server error", slog.Any("error", err))
		return 1
	}

	// Flush any buffered traces within the remaining shutdown budget.
	tracerShutdownDone = true
	if err := tpShutdown(shutdownCtx); err != nil {
		logger.Error("trace provider shutdown error", slog.Any("error", err))
	}

	return 0
}
