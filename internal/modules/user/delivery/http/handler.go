package http

import (
	"github.com/gofiber/fiber/v3"
	"github.com/newrelic/go-agent/v3/newrelic"
)

type Handler struct {
	authMiddleware fiber.Handler
}

func NewHandler(authMiddleware fiber.Handler) *Handler {
	return &Handler{
		authMiddleware: authMiddleware,
	}
}

func (h *Handler) RegisterRoutes(app *fiber.App) {
	app.Post("/api/login", h.authMiddleware, h.Login)
}

func (h *Handler) Login(c fiber.Ctx) error {
	if txn := newrelic.FromContext(c.Context()); txn != nil {
		defer txn.StartSegment("handler.login").End()
	}

	return c.Status(fiber.StatusOK).Send(nil)
}
