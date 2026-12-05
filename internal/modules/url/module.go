package url

import (
	"log/slog"

	"github.com/gofiber/fiber/v3"
	"go.opentelemetry.io/otel/trace"
	"gorm.io/gorm"

	urlhttp "boot.dev/linko/internal/modules/url/delivery/http"
	"boot.dev/linko/internal/modules/url/repository"
	"boot.dev/linko/internal/modules/url/usecase"
)

type Module struct {
	Usecase usecase.URLUsecase
	handler *urlhttp.Handler
}

func NewModule(db *gorm.DB, authMiddleware fiber.Handler, logger *slog.Logger, tracer trace.Tracer) *Module {
	shortURLRepo := repository.NewPostgresShortURLRepository(db, tracer)
	statsRepo := repository.NewPostgresStatsRepository(db, tracer)
	destChecker := repository.NewHTTPDestinationChecker(tracer)
	uc := usecase.NewURLUsecase(shortURLRepo, statsRepo, destChecker, logger)
	return NewModuleFromUsecase(uc, authMiddleware, tracer)
}

func NewModuleFromUsecase(uc usecase.URLUsecase, authMiddleware fiber.Handler, tracer trace.Tracer) *Module {
	return &Module{
		Usecase: uc,
		handler: urlhttp.NewHandler(uc, authMiddleware, tracer),
	}
}

func (m *Module) RegisterRoutes(app *fiber.App) {
	m.handler.RegisterRoutes(app)
}
