package security

import (
	"context"
	"errors"

	pkgerr "github.com/pkg/errors"
	"golang.org/x/crypto/bcrypt"

	"boot.dev/linko/internal/platform/observability"
)

type BcryptHasher struct{}

func NewBcryptHasher() *BcryptHasher {
	return &BcryptHasher{}
}

func (h *BcryptHasher) Compare(ctx context.Context, password, encodedHash string) (bool, error) {
	_, span := observability.StartSpan(ctx, "auth.validate_password")
	defer span.End()

	err := bcrypt.CompareHashAndPassword([]byte(encodedHash), []byte(password))
	if errors.Is(err, bcrypt.ErrMismatchedHashAndPassword) {
		return false, nil
	}
	if err != nil {
		return false, pkgerr.WithStack(err)
	}
	return true, nil
}
