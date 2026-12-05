package user

import (
	"log/slog"

	"github.com/gofiber/fiber/v3"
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

func NewModule(db *gorm.DB, hasher domain.PasswordHasher, logger *slog.Logger) *Module {
	repo := repository.NewPostgresUserRepository(db)
	uc := usecase.NewAuthUsecase(repo, hasher, logger)
	return NewModuleFromUsecase(uc)
}

func NewModuleFromUsecase(uc usecase.AuthUsecase) *Module {
	authMW := userhttp.BasicAuth(uc)
	return &Module{
		Usecase:        uc,
		AuthMiddleware: authMW,
		handler:        userhttp.NewHandler(authMW),
	}
}

func (m *Module) RegisterRoutes(app *fiber.App) {
	m.handler.RegisterRoutes(app)
}
