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
	"boot.dev/linko/internal/platform/observability"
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

	app.Use(markProbeContext())
	// Registered before RequestID and RequestLogger so the active New Relic
	// transaction is in c.Context() when RequestID attaches request_id and when
	// RequestLogger emits its access log (Logs in Context). Health/readiness
	// probes are skipped so they don't skew APM metrics or burn ingest quota.
	if cfg.NewRelic != nil {
		app.Use(newrelicmw.New(newrelicmw.Config{
			Application: cfg.NewRelic,
			Next: func(c fiber.Ctx) bool {
				return isProbePath(c.Path())
			},
		}))
	}
	app.Use(middleware.RequestID())
	app.Use(middleware.RequestLogger(cfg.Logger))

	for _, mod := range cfg.Modules {
		mod.RegisterRoutes(app)
	}

	return &Server{
		app:    app,
		port:   cfg.Port,
		logger: cfg.Logger,
	}
}

func markProbeContext() fiber.Handler {
	return func(c fiber.Ctx) error {
		if isProbePath(c.Path()) {
			c.SetContext(observability.WithSkipNewRelicLog(c.Context()))
		}
		return c.Next()
	}
}

func isProbePath(path string) bool {
	switch path {
	case "/healthz", "/readyz":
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
