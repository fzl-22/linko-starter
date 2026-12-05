package http

import (
	"errors"
	"strings"

	"github.com/gofiber/fiber/v3"
	"go.opentelemetry.io/otel/trace"

	"boot.dev/linko/internal/modules/url/domain"
	"boot.dev/linko/internal/modules/url/usecase"
	"boot.dev/linko/internal/platform/httpserver/middleware"
)

type Handler struct {
	urlUsecase     usecase.URLUsecase
	authMiddleware fiber.Handler
	tracer         trace.Tracer
}

func NewHandler(urlUsecase usecase.URLUsecase, authMiddleware fiber.Handler, tracer trace.Tracer) *Handler {
	return &Handler{
		urlUsecase:     urlUsecase,
		authMiddleware: authMiddleware,
		tracer:         tracer,
	}
}

func (h *Handler) RegisterRoutes(app *fiber.App) {
	app.Post("/api/shorten", h.authMiddleware, h.ShortenLink)
	app.Get("/api/stats", h.authMiddleware, h.Stats)
	app.Get("/api/urls", h.authMiddleware, h.ListURLs)
	app.Get("/:shortCode", h.Redirect)
}

func (h *Handler) ShortenLink(c fiber.Ctx) error {
	ctx, span := h.tracer.Start(c.Context(), "handler.shorten_link")
	defer span.End()

	userID, _ := middleware.CurrentUserID(c)
	longURL := strings.Clone(c.FormValue("url"))
	if longURL == "" {
		longURL = strings.Clone(c.Query("url"))
	}

	shortCode, err := h.urlUsecase.Shorten(ctx, userID, longURL)
	if err != nil {
		if errors.Is(err, domain.ErrUnauthorized) {
			return middleware.HTTPError(c, fiber.StatusUnauthorized, err)
		}
		var badReqErr *usecase.BadRequestError
		if errors.As(err, &badReqErr) {
			return middleware.HTTPError(c, fiber.StatusBadRequest, badReqErr.Err)
		}
		return middleware.HTTPError(c, fiber.StatusInternalServerError, err)
	}

	c.Set(fiber.HeaderContentType, "text/plain")
	return c.Status(fiber.StatusCreated).SendString(shortCode)
}

func (h *Handler) Redirect(c fiber.Ctx) error {
	ctx, span := h.tracer.Start(c.Context(), "handler.redirect")
	defer span.End()

	shortCode := strings.Clone(c.Params("shortCode"))

	longURL, err := h.urlUsecase.ResolveAndTrack(ctx, shortCode)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			return middleware.HTTPError(c, fiber.StatusNotFound, domain.ErrNotFound)
		}
		if errors.Is(err, domain.ErrDestinationUnavailable) {
			return middleware.HTTPError(c, fiber.StatusBadGateway, err)
		}
		return middleware.HTTPError(c, fiber.StatusInternalServerError, err)
	}

	return c.Redirect().Status(fiber.StatusFound).To(longURL)
}

func (h *Handler) ListURLs(c fiber.Ctx) error {
	ctx, span := h.tracer.Start(c.Context(), "handler.list_urls")
	defer span.End()

	urls, err := h.urlUsecase.List(ctx)
	if err != nil {
		return middleware.HTTPError(c, fiber.StatusInternalServerError, err)
	}

	return c.Status(fiber.StatusOK).JSON(urls)
}

func (h *Handler) Stats(c fiber.Ctx) error {
	ctx, span := h.tracer.Start(c.Context(), "handler.stats")
	defer span.End()

	stats, err := h.urlUsecase.GetStats(ctx)
	if err != nil {
		return middleware.HTTPError(c, fiber.StatusInternalServerError, err)
	}

	return c.Status(fiber.StatusOK).JSON(stats)
}
