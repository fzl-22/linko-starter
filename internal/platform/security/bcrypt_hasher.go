package security

import (
	"context"
	"errors"

	pkgerr "github.com/pkg/errors"
	"go.opentelemetry.io/otel/trace"
	"golang.org/x/crypto/bcrypt"
)

type BcryptHasher struct {
	tracer trace.Tracer
}

func NewBcryptHasher(tracer trace.Tracer) *BcryptHasher {
	return &BcryptHasher{tracer: tracer}
}

func (h *BcryptHasher) Compare(ctx context.Context, password, encodedHash string) (bool, error) {
	_, span := h.tracer.Start(ctx, "auth.validate_password")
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
