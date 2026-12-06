package middleware

import (
	"net/http"

	"github.com/gofiber/fiber/v3"
	"github.com/google/uuid"

	"boot.dev/linko/internal/platform/observability"
)

type localKey string

const (
	UserIDLocalKey     localKey = "user_id"
	UsernameLocalKey   localKey = "username"
	LogContextLocalKey localKey = "log_context"
)

type LogContext struct {
	Username string
	Error    error
}

func GetLogContext(c fiber.Ctx) *LogContext {
	if logCtx, ok := c.Locals(LogContextLocalKey).(*LogContext); ok {
		return logCtx
	}
	return nil
}

func SetCurrentUser(c fiber.Ctx, userID uuid.UUID, username string) {
	if logCtx := GetLogContext(c); logCtx != nil {
		logCtx.Username = username
	}
	c.Locals(UserIDLocalKey, userID)
	c.Locals(UsernameLocalKey, username)
}

func CurrentUserID(c fiber.Ctx) (uuid.UUID, bool) {
	id, ok := c.Locals(UserIDLocalKey).(uuid.UUID)
	if !ok || id == uuid.Nil {
		return uuid.Nil, false
	}
	return id, true
}

func CurrentUsername(c fiber.Ctx) string {
	user, _ := c.Locals(UsernameLocalKey).(string)
	return user
}

func HTTPError(c fiber.Ctx, status int, err error) error {
	if logCtx := GetLogContext(c); logCtx != nil {
		logCtx.Error = err
	}

	if status >= fiber.StatusInternalServerError && err != nil {
		observability.NoticeError(c.Context(), err)
	}

	msg := err.Error()
	switch status {
	case fiber.StatusUnauthorized, fiber.StatusForbidden, fiber.StatusInternalServerError:
		msg = http.StatusText(status)
	}

	return c.Status(status).Type("txt", "utf-8").SendString(msg + "\n")
}
