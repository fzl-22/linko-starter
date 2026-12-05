package middleware

import (
	"log/slog"
	"strings"
	"time"

	"github.com/gofiber/fiber/v3"
)

func RequestLogger(logger *slog.Logger) fiber.Handler {
	return func(c fiber.Ctx) error {
		start := time.Now()

		logCtx := &LogContext{}
		c.Locals(LogContextLocalKey, logCtx)

		requestBodyBytes := len(c.BodyRaw())

		err := c.Next()

		var slogUsername slog.Attr
		if logCtx.Username != "" {
			slogUsername = slog.String("user", logCtx.Username)
		}

		var slogError slog.Attr
		if logCtx.Error != nil {
			slogError = slog.Any("error", logCtx.Error)
		}

		logger.InfoContext(
			c.Context(),
			"Served request",
			slog.String("method", strings.Clone(c.Method())),
			slog.String("path", strings.Clone(c.Path())),
			slog.String("client_ip", RedactIP(strings.Clone(c.IP()))),
			slog.Duration("duration", time.Since(start)),
			slog.Int("request_body_bytes", requestBodyBytes),
			slog.Int("response_status", c.Response().StatusCode()),
			slog.Int("response_body_bytes", len(c.Response().Body())),
			slogUsername,
			slogError,
			slog.String("request_id", strings.Clone(c.GetRespHeader(RequestIDHeader))),
		)

		return err
	}
}
