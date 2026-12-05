package repository

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/google/uuid"
	"github.com/newrelic/go-agent/v3/newrelic"
	"gorm.io/gorm"

	"boot.dev/linko/internal/modules/url/domain"
	"boot.dev/linko/internal/pkg/audit"
	"boot.dev/linko/internal/pkg/errattr"
)

type RedirectEventModel struct {
	ID         uuid.UUID `gorm:"type:uuid;default:uuidv7();primaryKey;column:id"`
	ShortCode  string    `gorm:"column:short_code;index;not null"`
	BytesSaved int64     `gorm:"column:bytes_saved;not null"`
	audit.Columns
}

func (RedirectEventModel) TableName() string {
	return "redirect_events"
}

type PostgresStatsRepository struct {
	db *gorm.DB
}

func NewPostgresStatsRepository(db *gorm.DB) domain.StatsRepository {
	return &PostgresStatsRepository{
		db: db,
	}
}

func (r *PostgresStatsRepository) RecordRedirect(ctx context.Context, shortCode string, bytesSaved int64) error {
	if txn := newrelic.FromContext(ctx); txn != nil {
		defer txn.StartSegment("repo.stats.record_redirect").End()
	}

	event := RedirectEventModel{
		ShortCode:  shortCode,
		BytesSaved: bytesSaved,
	}
	if err := r.db.WithContext(ctx).Create(&event).Error; err != nil {
		return errattr.WithAttrs(
			fmt.Errorf("insert redirect_event: %w", err),
			slog.String("short_code", shortCode),
		)
	}
	return nil
}

func (r *PostgresStatsRepository) GetStats(ctx context.Context) (domain.RedirectStats, error) {
	if txn := newrelic.FromContext(ctx); txn != nil {
		defer txn.StartSegment("repo.stats.get").End()
	}

	var result struct {
		Redirects  int64 `gorm:"column:redirects"`
		BytesSaved int64 `gorm:"column:bytes_saved"`
	}

	err := r.db.WithContext(ctx).
		Model(&RedirectEventModel{}).
		Select("COUNT(*) AS redirects, COALESCE(SUM(bytes_saved), 0) AS bytes_saved").
		Scan(&result).Error
	if err != nil {
		return domain.RedirectStats{}, fmt.Errorf("aggregate redirect_events: %w", err)
	}

	return domain.RedirectStats{
		Redirects:  result.Redirects,
		BytesSaved: result.BytesSaved,
	}, nil
}
