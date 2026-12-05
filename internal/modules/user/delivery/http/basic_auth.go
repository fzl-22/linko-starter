package http

import (
	"encoding/base64"
	"errors"
	"strings"

	"github.com/gofiber/fiber/v3"

	"boot.dev/linko/internal/modules/user/domain"
	"boot.dev/linko/internal/modules/user/usecase"
	"boot.dev/linko/internal/platform/httpserver/middleware"
)

func BasicAuth(authUsecase usecase.AuthUsecase) fiber.Handler {
	return func(c fiber.Ctx) error {
		username, password, ok := parseBasicAuth(c.Get(fiber.HeaderAuthorization))
		if !ok {
			return middleware.HTTPError(c, fiber.StatusUnauthorized, domain.ErrUnauthorized)
		}

		user, err := authUsecase.Authenticate(c.Context(), username, password)
		if err != nil {
			if errors.Is(err, domain.ErrUnauthorized) {
				return middleware.HTTPError(c, fiber.StatusUnauthorized, domain.ErrUnauthorized)
			}
			return middleware.HTTPError(c, fiber.StatusInternalServerError, err)
		}

		middleware.SetCurrentUser(c, user.ID, user.Username)
		return c.Next()
	}
}

func parseBasicAuth(auth string) (username, password string, ok bool) {
	const prefix = "Basic "
	if len(auth) < len(prefix) || !strings.EqualFold(auth[:len(prefix)], prefix) {
		return "", "", false
	}
	decoded, err := base64.StdEncoding.DecodeString(auth[len(prefix):])
	if err != nil {
		return "", "", false
	}
	username, password, ok = strings.Cut(string(decoded), ":")
	if !ok {
		return "", "", false
	}
	return username, password, true
}
