package middleware

import (
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"

	"github.com/gofiber/fiber/v3"
	"github.com/google/uuid"
	"github.com/newrelic/go-agent/v3/newrelic"
	pkgerr "github.com/pkg/errors"

	"boot.dev/linko/internal/pkg/errattr"
)

type localKey string

const (
	UserIDLocalKey     localKey = "user_id"
	UsernameLocalKey   localKey = "username"
	LogContextLocalKey localKey = "log_context"
)

var redactedAttrKeys = []string{"password", "key", "apikey", "secret", "pin", "creditcardno", "user"}

type stackTracer interface {
	error
	StackTrace() pkgerr.StackTrace
}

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
		if txn := newrelic.FromContext(c.Context()); txn != nil {
			txn.NoticeError(toNewRelicError(err))
		}
	}

	msg := err.Error()
	switch status {
	case fiber.StatusUnauthorized, fiber.StatusForbidden, fiber.StatusInternalServerError:
		msg = http.StatusText(status)
	}

	return c.Status(status).Type("txt", "utf-8").SendString(msg + "\n")
}

// toNewRelicError converts a Go error into a newrelic.Error while preserving
// pkg/errors stack traces ([]pkgerr.Frame -> []uintptr) and safe errattr
// attributes.
func toNewRelicError(err error) newrelic.Error {
	nrErr := newrelic.Error{
		Message: err.Error(),
		Class:   fmt.Sprintf("%T", rootCause(err)),
	}

	if stackErr, ok := errors.AsType[stackTracer](err); ok {
		frames := stackErr.StackTrace()
		if len(frames) > 0 {
			pcs := make([]uintptr, len(frames))
			for i, f := range frames {
				pcs[i] = uintptr(f)
			}
			nrErr.Stack = pcs
		}
	}

	if attrs := errattr.Attrs(err); len(attrs) > 0 {
		attrMap := make(map[string]any, len(attrs))
		for _, a := range attrs {
			if slices.Contains(redactedAttrKeys, a.Key) {
				attrMap[a.Key] = "[REDACTED]"
				continue
			}
			if v, ok := slogValueToNRAttr(a.Value); ok {
				attrMap[a.Key] = v
			}
		}
		if len(attrMap) > 0 {
			nrErr.Attributes = attrMap
		}
	}

	return nrErr
}

func slogValueToNRAttr(v slog.Value) (any, bool) {
	v = v.Resolve()
	switch v.Kind() {
	case slog.KindString:
		return v.String(), true
	case slog.KindInt64:
		return v.Int64(), true
	case slog.KindUint64:
		return v.Uint64(), true
	case slog.KindFloat64:
		return v.Float64(), true
	case slog.KindBool:
		return v.Bool(), true
	case slog.KindDuration:
		return v.Duration().String(), true
	default:
		return nil, false
	}
}

func rootCause(err error) error {
	for {
		next := errors.Unwrap(err)
		if next == nil {
			return err
		}
		err = next
	}
}
