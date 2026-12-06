package http

import (
	"context"
	"net/http/pprof"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gofiber/fiber/v3"
	"github.com/gofiber/fiber/v3/middleware/adaptor"
	"github.com/newrelic/go-agent/v3/newrelic"

	"boot.dev/linko/internal/platform/httpserver/middleware"
	"boot.dev/linko/web"
)

const readinessCheckTimeout = 2 * time.Second

// ReadinessCheck verifies that required backing dependencies (e.g. PostgreSQL)
// are reachable before the instance reports ready to receive traffic.
type ReadinessCheck func(ctx context.Context) error

type inflightPing struct {
	done chan struct{}
	err  error
}

type Handler struct {
	env            string
	cancel         context.CancelFunc
	authMiddleware fiber.Handler
	ready          *atomic.Bool
	readinessCheck ReadinessCheck

	pingMu   sync.Mutex
	inflight *inflightPing
}

func NewHandler(
	env string,
	cancel context.CancelFunc,
	authMiddleware fiber.Handler,
	ready *atomic.Bool,
	readinessCheck ReadinessCheck,
) *Handler {
	return &Handler{
		env:            env,
		cancel:         cancel,
		authMiddleware: authMiddleware,
		ready:          ready,
		readinessCheck: readinessCheck,
	}
}

func (h *Handler) RegisterRoutes(app *fiber.App) {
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
		txn.Ignore()
	}

	return c.SendStatus(fiber.StatusOK)
}

// Readyz reports readiness. It returns 503 once shutdown has begun or when a
// backing dependency check (such as PostgreSQL PingContext) fails, so load
// balancers and orchestrators stop routing traffic to unhealthy instances.
func (h *Handler) Readyz(c fiber.Ctx) error {
	if txn := newrelic.FromContext(c.Context()); txn != nil {
		txn.Ignore()
	}

	if h.ready != nil && !h.ready.Load() {
		return c.SendStatus(fiber.StatusServiceUnavailable)
	}

	if h.readinessCheck != nil {
		if err := h.checkReadiness(c.Context()); err != nil {
			if logCtx := middleware.GetLogContext(c); logCtx != nil {
				logCtx.Error = err
			}
			return c.SendStatus(fiber.StatusServiceUnavailable)
		}
	}

	return c.SendStatus(fiber.StatusOK)
}

// checkReadiness deduplicates concurrent readiness pings so a burst of /readyz
// requests only uses a single database connection at a time.
func (h *Handler) checkReadiness(reqCtx context.Context) error {
	h.pingMu.Lock()
	if call := h.inflight; call != nil {
		h.pingMu.Unlock()
		select {
		case <-call.done:
			return call.err
		case <-reqCtx.Done():
			return reqCtx.Err()
		}
	}

	call := &inflightPing{done: make(chan struct{})}
	h.inflight = call
	h.pingMu.Unlock()

	pingCtx, cancel := context.WithTimeout(context.WithoutCancel(reqCtx), readinessCheckTimeout)
	defer cancel()

	call.err = h.readinessCheck(pingCtx)

	h.pingMu.Lock()
	h.inflight = nil
	close(call.done)
	h.pingMu.Unlock()

	return call.err
}

// MarkShuttingDown flips readiness to not-ready. It is called by the
// composition root once the shutdown sequence begins.
func (h *Handler) MarkShuttingDown() {
	if h.ready != nil {
		h.ready.Store(false)
	}
}
