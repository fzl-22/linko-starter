package httpserver

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"time"

	"github.com/gofiber/fiber/v3"
	"go.opentelemetry.io/otel/trace"

	"boot.dev/linko/internal/platform/httpserver/middleware"
)

// RouteRegistrar is implemented by each feature module to register its HTTP routes.
type RouteRegistrar interface {
	RegisterRoutes(app *fiber.App)
}

type ServerConfig struct {
	Port    int
	Logger  *slog.Logger
	Tracer  trace.Tracer
	Modules []RouteRegistrar
}

type Server struct {
	app    *fiber.App
	port   int
	logger *slog.Logger
}

func New(cfg ServerConfig) *Server {
	app := fiber.New(fiber.Config{
		ReadTimeout: 60 * time.Second,
	})

	app.Use(middleware.Metrics(nil))
	app.Use(middleware.RequestID())
	app.Use(middleware.RequestLogger(cfg.Logger))
	app.Use(middleware.Tracing(cfg.Tracer, "http.server"))

	for _, mod := range cfg.Modules {
		mod.RegisterRoutes(app)
	}

	return &Server{
		app:    app,
		port:   cfg.Port,
		logger: cfg.Logger,
	}
}

func (s *Server) App() *fiber.App {
	return s.app
}

func (s *Server) Start() error {
	return s.app.Listen(fmt.Sprintf(":%d", s.port), fiber.ListenConfig{
		DisableStartupMessage: true,
		ListenerNetwork:       fiber.NetworkTCP,
		ListenerAddrFunc: func(addr net.Addr) {
			if tcpAddr, ok := addr.(*net.TCPAddr); ok {
				s.logger.Debug(fmt.Sprintf("Linko is running on http://localhost:%d", tcpAddr.Port))
			}
		},
	})
}

func (s *Server) Shutdown(ctx context.Context) error {
	return s.app.ShutdownWithContext(ctx)
}
