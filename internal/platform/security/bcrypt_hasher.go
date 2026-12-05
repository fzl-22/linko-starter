package security

import (
	"context"
	"errors"

	"github.com/newrelic/go-agent/v3/newrelic"
	pkgerr "github.com/pkg/errors"
	"golang.org/x/crypto/bcrypt"
)

type BcryptHasher struct{}

func NewBcryptHasher() *BcryptHasher {
	return &BcryptHasher{}
}

func (h *BcryptHasher) Compare(ctx context.Context, password, encodedHash string) (bool, error) {
	if txn := newrelic.FromContext(ctx); txn != nil {
		defer txn.StartSegment("auth.validate_password").End()
	}

	err := bcrypt.CompareHashAndPassword([]byte(encodedHash), []byte(password))
	if errors.Is(err, bcrypt.ErrMismatchedHashAndPassword) {
		return false, nil
	}
	if err != nil {
		return false, pkgerr.WithStack(err)
	}
	return true, nil
}
