package http

import (
	"github.com/gofiber/fiber/v3"

	"boot.dev/linko/internal/platform/observability"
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
	parentCtx := c.Context()
	spanCtx, span := observability.StartSpan(parentCtx, "handler.login")
	c.SetContext(spanCtx)
	defer func() {
		span.End()
		c.SetContext(parentCtx)
	}()

	return c.Status(fiber.StatusOK).Send(nil)
}
