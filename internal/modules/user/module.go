package user

import (
	"log/slog"

	"github.com/gofiber/fiber/v3"
	"go.opentelemetry.io/otel/trace"
	"gorm.io/gorm"

	userhttp "boot.dev/linko/internal/modules/user/delivery/http"
	"boot.dev/linko/internal/modules/user/domain"
	"boot.dev/linko/internal/modules/user/repository"
	"boot.dev/linko/internal/modules/user/usecase"
)

type Module struct {
	Usecase        usecase.AuthUsecase
	AuthMiddleware fiber.Handler
	handler        *userhttp.Handler
}

func NewModule(db *gorm.DB, hasher domain.PasswordHasher, logger *slog.Logger, tracer trace.Tracer) *Module {
	repo := repository.NewPostgresUserRepository(db, tracer)
	uc := usecase.NewAuthUsecase(repo, hasher, logger)
	return NewModuleFromUsecase(uc, tracer)
}

func NewModuleFromUsecase(uc usecase.AuthUsecase, tracer trace.Tracer) *Module {
	authMW := userhttp.BasicAuth(uc)
	return &Module{
		Usecase:        uc,
		AuthMiddleware: authMW,
		handler:        userhttp.NewHandler(authMW, tracer),
	}
}

func (m *Module) RegisterRoutes(app *fiber.App) {
	m.handler.RegisterRoutes(app)
}
