package middleware

import (
	"log/slog"
	"strings"
	"time"

	"github.com/gofiber/fiber/v3"
)

// IsProbePath reports whether path is an orchestrator liveness or readiness probe.
func IsProbePath(path string) bool {
	switch path {
	case "/healthz", "/readyz":
		return true
	default:
		return false
	}
}

func RequestLogger(logger *slog.Logger) fiber.Handler {
	return func(c fiber.Ctx) error {
		start := time.Now()

		logCtx := &LogContext{}
		c.Locals(LogContextLocalKey, logCtx)

		requestBodyBytes := len(c.BodyRaw())

		err := c.Next()

		path := strings.Clone(c.Path())
		status := c.Response().StatusCode()

		level := slog.LevelInfo
		if IsProbePath(path) {
			switch {
			case logCtx.Error != nil || err != nil:
				level = slog.LevelWarn
			case status >= fiber.StatusBadRequest:
				level = slog.LevelDebug
			default:
				// Skip routine 2xx /healthz and /readyz polls so container stderr
				// and rotating files stay focused on real application traffic.
				return err
			}
		}

		attrs := make([]slog.Attr, 0, 9)
		attrs = append(attrs,
			slog.String("method", strings.Clone(c.Method())),
			slog.String("path", path),
			slog.String("client_ip", RedactIP(strings.Clone(c.IP()))),
			slog.Duration("duration", time.Since(start)),
			slog.Int("request_body_bytes", requestBodyBytes),
			slog.Int("response_status", status),
			slog.Int("response_body_bytes", len(c.Response().Body())),
		)
		if logCtx.Username != "" {
			attrs = append(attrs, slog.String("user", logCtx.Username))
		}
		if logCtx.Error != nil {
			attrs = append(attrs, slog.Any("error", logCtx.Error))
		}

		logger.LogAttrs(c.Context(), level, "Served request", attrs...)

		return err
	}
}
