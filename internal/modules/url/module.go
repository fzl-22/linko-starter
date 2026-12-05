package url

import (
	"log/slog"

	"github.com/gofiber/fiber/v3"
	"gorm.io/gorm"

	urlhttp "boot.dev/linko/internal/modules/url/delivery/http"
	"boot.dev/linko/internal/modules/url/repository"
	"boot.dev/linko/internal/modules/url/usecase"
)

type Module struct {
	Usecase usecase.URLUsecase
	handler *urlhttp.Handler
}

func NewModule(db *gorm.DB, authMiddleware fiber.Handler, logger *slog.Logger) *Module {
	shortURLRepo := repository.NewPostgresShortURLRepository(db)
	statsRepo := repository.NewPostgresStatsRepository(db)
	destChecker := repository.NewHTTPDestinationChecker()
	uc := usecase.NewURLUsecase(shortURLRepo, statsRepo, destChecker, logger)
	return NewModuleFromUsecase(uc, authMiddleware)
}

func NewModuleFromUsecase(uc usecase.URLUsecase, authMiddleware fiber.Handler) *Module {
	return &Module{
		Usecase: uc,
		handler: urlhttp.NewHandler(uc, authMiddleware),
	}
}

func (m *Module) RegisterRoutes(app *fiber.App) {
	m.handler.RegisterRoutes(app)
}
