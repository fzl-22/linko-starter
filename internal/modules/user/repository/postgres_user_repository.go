package repository

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/google/uuid"
	"github.com/newrelic/go-agent/v3/newrelic"
	"gorm.io/gorm"

	"boot.dev/linko/internal/modules/user/domain"
	"boot.dev/linko/internal/pkg/audit"
	"boot.dev/linko/internal/pkg/errattr"
)

type UserModel struct {
	ID           uuid.UUID `gorm:"type:uuid;default:uuidv7();primaryKey;column:id"`
	Username     string    `gorm:"column:username;uniqueIndex;not null"`
	PasswordHash string    `gorm:"column:password_hash;not null"`
	audit.Columns
}

func (UserModel) TableName() string {
	return "users"
}

type PostgresUserRepository struct {
	db *gorm.DB
}

func NewPostgresUserRepository(db *gorm.DB) domain.UserRepository {
	return &PostgresUserRepository{
		db: db,
	}
}

func (r *PostgresUserRepository) GetByUsername(ctx context.Context, username string) (*domain.User, error) {
	if txn := newrelic.FromContext(ctx); txn != nil {
		defer txn.StartSegment("repo.user.get_by_username").End()
	}

	var model UserModel
	err := r.db.WithContext(ctx).Where("username = ?", username).First(&model).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, domain.ErrNotFound
		}
		return nil, errattr.WithAttrs(fmt.Errorf("query user: %w", err), slog.String("user", username))
	}

	return &domain.User{
		ID:           model.ID,
		Username:     model.Username,
		PasswordHash: model.PasswordHash,
		Fields:       audit.ToFields(model.Columns),
	}, nil
}
