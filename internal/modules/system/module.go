package system

import (
	"context"
	"sync/atomic"

	"github.com/gofiber/fiber/v3"

	systemhttp "boot.dev/linko/internal/modules/system/delivery/http"
)

type ReadinessCheck = systemhttp.ReadinessCheck

type Module struct {
	handler *systemhttp.Handler
}

func NewModule(
	env string,
	cancel context.CancelFunc,
	authMiddleware fiber.Handler,
	readinessCheck ...ReadinessCheck,
) *Module {
	ready := &atomic.Bool{}
	ready.Store(true)

	var check ReadinessCheck
	if len(readinessCheck) > 0 {
		check = readinessCheck[0]
	}

	return &Module{
		handler: systemhttp.NewHandler(env, cancel, authMiddleware, ready, check),
	}
}

func (m *Module) RegisterRoutes(app *fiber.App) {
	m.handler.RegisterRoutes(app)
}

// MarkShuttingDown flips /readyz to 503 so orchestrators and load balancers
// stop routing traffic before the server begins shutting down.
func (m *Module) MarkShuttingDown() {
	m.handler.MarkShuttingDown()
}
