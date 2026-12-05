package http

import (
	"context"
	"net/http/pprof"
	"sync/atomic"

	"github.com/gofiber/fiber/v3"
	"github.com/gofiber/fiber/v3/middleware/adaptor"
	"github.com/newrelic/go-agent/v3/newrelic"
	"github.com/prometheus/client_golang/prometheus/promhttp"

	"boot.dev/linko/web"
)

type Handler struct {
	env            string
	cancel         context.CancelFunc
	authMiddleware fiber.Handler
	ready          *atomic.Bool
}

func NewHandler(env string, cancel context.CancelFunc, authMiddleware fiber.Handler, ready *atomic.Bool) *Handler {
	return &Handler{
		env:            env,
		cancel:         cancel,
		authMiddleware: authMiddleware,
		ready:          ready,
	}
}

func (h *Handler) RegisterRoutes(app *fiber.App) {
	app.Get("/metrics", adaptor.HTTPHandler(promhttp.Handler()))
	app.Get("/healthz", h.Healthz)
	app.Get("/readyz", h.Readyz)
	app.Get("/", h.Index)

	debug := app.Group("/debug", h.authMiddleware)
	debug.Post("/shutdown", h.Shutdown)
	debug.Get("/pprof/", adaptor.HTTPHandlerFunc(pprof.Index))
	debug.Get("/pprof/cmdline", adaptor.HTTPHandlerFunc(pprof.Cmdline))
	debug.Get("/pprof/profile", adaptor.HTTPHandlerFunc(pprof.Profile))
	debug.Get("/pprof/symbol", adaptor.HTTPHandlerFunc(pprof.Symbol))
	debug.Get("/pprof/trace", adaptor.HTTPHandlerFunc(pprof.Trace))
	debug.Get("/pprof/:profile", adaptor.HTTPHandlerFunc(pprof.Index))
}

func (h *Handler) Index(c fiber.Ctx) error {
	if txn := newrelic.FromContext(c.Context()); txn != nil {
		defer txn.StartSegment("handler.index").End()
	}

	c.Set(fiber.HeaderContentType, "text/html")
	return c.Status(fiber.StatusOK).SendString(web.IndexHTML)
}

func (h *Handler) Shutdown(c fiber.Ctx) error {
	if txn := newrelic.FromContext(c.Context()); txn != nil {
		defer txn.StartSegment("handler.shutdown").End()
	}

	if h.env == "production" {
		return c.Status(fiber.StatusNotFound).Type("txt", "utf-8").SendString("404 page not found\n")
	}

	if h.cancel != nil {
		go h.cancel()
	}
	return c.Status(fiber.StatusOK).Send(nil)
}

// Healthz reports liveness. It returns 200 as long as the process is running.
func (h *Handler) Healthz(c fiber.Ctx) error {
	if txn := newrelic.FromContext(c.Context()); txn != nil {
		defer txn.StartSegment("handler.healthz").End()
	}

	return c.SendStatus(fiber.StatusOK)
}

// Readyz reports readiness. It returns 503 once shutdown has begun so load
// balancers and orchestrators stop routing traffic before the server goes down.
func (h *Handler) Readyz(c fiber.Ctx) error {
	if txn := newrelic.FromContext(c.Context()); txn != nil {
		defer txn.StartSegment("handler.readyz").End()
	}

	if h.ready == nil || h.ready.Load() {
		return c.SendStatus(fiber.StatusOK)
	}
	return c.SendStatus(fiber.StatusServiceUnavailable)
}

// MarkShuttingDown flips readiness to not-ready. It is called by the
// composition root once the shutdown sequence begins.
func (h *Handler) MarkShuttingDown() {
	if h.ready != nil {
		h.ready.Store(false)
	}
}
