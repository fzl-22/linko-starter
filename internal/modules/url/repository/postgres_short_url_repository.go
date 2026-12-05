package repository

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/newrelic/go-agent/v3/newrelic"
	"gorm.io/gorm"

	"boot.dev/linko/internal/modules/url/domain"
	"boot.dev/linko/internal/pkg/audit"
	"boot.dev/linko/internal/pkg/errattr"
)

type ShortURLModel struct {
	ID        uuid.UUID `gorm:"type:uuid;default:uuidv7();primaryKey;column:id"`
	ShortCode string    `gorm:"column:short_code;uniqueIndex;not null"`
	LongURL   string    `gorm:"column:long_url;not null"`
	audit.Columns
}

func (ShortURLModel) TableName() string {
	return "short_urls"
}

type PostgresShortURLRepository struct {
	db *gorm.DB
}

func NewPostgresShortURLRepository(db *gorm.DB) domain.ShortURLRepository {
	return &PostgresShortURLRepository{
		db: db,
	}
}

func (r *PostgresShortURLRepository) Create(ctx context.Context, shortURL *domain.ShortURL) error {
	if txn := newrelic.FromContext(ctx); txn != nil {
		defer txn.StartSegment("repo.short_url.create").End()
	}

	actor := audit.CloneUUID(shortURL.CreatedBy)
	updatedBy := audit.CloneUUID(shortURL.UpdatedBy)
	if updatedBy == nil {
		updatedBy = actor
	}

	model := ShortURLModel{
		ShortCode: shortURL.ShortCode,
		LongURL:   shortURL.LongURL,
		Columns: audit.Columns{
			CreatedBy: actor,
			UpdatedBy: updatedBy,
		},
	}

	err := r.db.WithContext(ctx).Create(&model).Error
	if err != nil {
		if isUniqueViolation(err) {
			return domain.ErrDuplicateShortCode
		}
		return errattr.WithAttrs(
			fmt.Errorf("insert short_url: %w", err),
			slog.String("short_code", shortURL.ShortCode),
		)
	}

	shortURL.ID = model.ID
	shortURL.CreatedAt = model.CreatedAt
	shortURL.UpdatedAt = model.UpdatedAt
	return nil
}

func (r *PostgresShortURLRepository) GetByShortCode(ctx context.Context, shortCode string) (*domain.ShortURL, error) {
	if txn := newrelic.FromContext(ctx); txn != nil {
		defer txn.StartSegment("repo.short_url.get_by_code").End()
	}

	var model ShortURLModel
	err := r.db.WithContext(ctx).Where("short_code = ?", shortCode).First(&model).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, domain.ErrNotFound
		}
		return nil, errattr.WithAttrs(
			fmt.Errorf("query short_url: %w", err),
			slog.String("short_code", shortCode),
		)
	}

	return toShortURLEntity(model), nil
}

func (r *PostgresShortURLRepository) ListRecent(ctx context.Context, limit int) ([]domain.ShortURL, error) {
	if txn := newrelic.FromContext(ctx); txn != nil {
		defer txn.StartSegment("repo.short_url.list_recent").End()
	}

	var models []ShortURLModel
	err := r.db.WithContext(ctx).
		Order("created_at DESC, id DESC").
		Limit(limit).
		Find(&models).Error
	if err != nil {
		return nil, fmt.Errorf("list short_urls: %w", err)
	}

	urls := make([]domain.ShortURL, 0, len(models))
	for _, m := range models {
		urls = append(urls, *toShortURLEntity(m))
	}
	return urls, nil
}

func toShortURLEntity(m ShortURLModel) *domain.ShortURL {
	return &domain.ShortURL{
		ID:        m.ID,
		ShortCode: m.ShortCode,
		LongURL:   m.LongURL,
		Fields:    audit.ToFields(m.Columns),
	}
}

func isUniqueViolation(err error) bool {
	if errors.Is(err, gorm.ErrDuplicatedKey) {
		return true
	}
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}
