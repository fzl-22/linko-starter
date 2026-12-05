package usecase

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"boot.dev/linko/internal/modules/user/domain"
)

type AuthUsecase interface {
	Authenticate(ctx context.Context, username, password string) (*domain.User, error)
}

type authUsecase struct {
	userRepo domain.UserRepository
	hasher   domain.PasswordHasher
	logger   *slog.Logger
}

func NewAuthUsecase(
	userRepo domain.UserRepository,
	hasher domain.PasswordHasher,
	logger *slog.Logger,
) AuthUsecase {
	return &authUsecase{
		userRepo: userRepo,
		hasher:   hasher,
		logger:   logger,
	}
}

func (u *authUsecase) Authenticate(ctx context.Context, username, password string) (*domain.User, error) {
	if username == "" || password == "" {
		return nil, domain.ErrUnauthorized
	}

	user, err := u.userRepo.GetByUsername(ctx, username)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			return nil, domain.ErrUnauthorized
		}
		return nil, fmt.Errorf("failed to fetch user: %w", err)
	}

	ok, err := u.hasher.Compare(ctx, password, user.PasswordHash)
	if err != nil {
		u.logger.ErrorContext(ctx, "error validating password", slog.String("user", username), slog.Any("error", err))
		return nil, fmt.Errorf("Internal Server Error: %w", err)
	}
	if !ok {
		return nil, domain.ErrUnauthorized
	}

	return user, nil
}
