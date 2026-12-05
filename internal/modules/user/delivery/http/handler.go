package http

import (
	"github.com/gofiber/fiber/v3"
	"go.opentelemetry.io/otel/trace"
)

type Handler struct {
	authMiddleware fiber.Handler
	tracer         trace.Tracer
}

func NewHandler(authMiddleware fiber.Handler, tracer trace.Tracer) *Handler {
	return &Handler{
		authMiddleware: authMiddleware,
		tracer:         tracer,
	}
}

func (h *Handler) RegisterRoutes(app *fiber.App) {
	app.Post("/api/login", h.authMiddleware, h.Login)
}

func (h *Handler) Login(c fiber.Ctx) error {
	_, span := h.tracer.Start(c.Context(), "handler.login")
	defer span.End()

	return c.Status(fiber.StatusOK).Send(nil)
}
