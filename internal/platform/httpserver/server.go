package httpserver

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"time"

	newrelicmw "github.com/gofiber/contrib/v3/newrelic"
	"github.com/gofiber/fiber/v3"
	"github.com/newrelic/go-agent/v3/newrelic"

	"boot.dev/linko/internal/platform/httpserver/middleware"
)

// RouteRegistrar is implemented by each feature module to register its HTTP routes.
type RouteRegistrar interface {
	RegisterRoutes(app *fiber.App)
}

type ServerConfig struct {
	Port     int
	Logger   *slog.Logger
	NewRelic *newrelic.Application
	Modules  []RouteRegistrar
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
	// The New Relic middleware starts a transaction per request and puts it in
	// the request context (via newrelic.NewContext), where handlers and
	// repositories pick it up with newrelic.FromContext. Probe and scrape
	// endpoints are skipped so they don't skew APM metrics or burn quota.
	if cfg.NewRelic != nil {
		app.Use(newrelicmw.New(newrelicmw.Config{
			Application: cfg.NewRelic,
			Next:        shouldSkipNewRelic,
		}))
	}

	for _, mod := range cfg.Modules {
		mod.RegisterRoutes(app)
	}

	return &Server{
		app:    app,
		port:   cfg.Port,
		logger: cfg.Logger,
	}
}

func shouldSkipNewRelic(c fiber.Ctx) bool {
	switch c.Path() {
	case "/healthz", "/readyz", "/metrics":
		return true
	default:
		return false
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
