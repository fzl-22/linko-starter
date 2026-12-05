package middleware

import (
	"crypto/rand"

	"github.com/gofiber/fiber/v3"
)

const RequestIDHeader = "X-Request-ID"

func RequestID() fiber.Handler {
	return func(c fiber.Ctx) error {
		requestID := c.Get(RequestIDHeader)
		if requestID == "" {
			requestID = rand.Text()
		}
		c.Set(RequestIDHeader, requestID)
		return c.Next()
	}
}
