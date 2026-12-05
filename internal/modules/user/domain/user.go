package domain

import (
	"context"
	"errors"

	"github.com/google/uuid"

	"boot.dev/linko/internal/pkg/audit"
)

var (
	ErrNotFound     = errors.New("user not found")
	ErrUnauthorized = errors.New("unauthorized")
)

type User struct {
	ID           uuid.UUID
	Username     string
	PasswordHash string
	audit.Fields
}

type UserRepository interface {
	GetByUsername(ctx context.Context, username string) (*User, error)
}

type PasswordHasher interface {
	Compare(ctx context.Context, password, encodedHash string) (bool, error)
}
