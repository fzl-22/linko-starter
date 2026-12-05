package usecase

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"

	"github.com/google/uuid"

	"boot.dev/linko/internal/modules/user/domain"
)

type stubUserRepo struct {
	users map[string]domain.User
}

func (s *stubUserRepo) GetByUsername(_ context.Context, username string) (*domain.User, error) {
	u, ok := s.users[username]
	if !ok {
		return nil, domain.ErrNotFound
	}
	return &u, nil
}

type stubHasher struct{}

func (stubHasher) Compare(_ context.Context, password, encodedHash string) (bool, error) {
	if encodedHash == "corrupt" {
		return false, errors.New("corrupt hash")
	}
	return password == encodedHash, nil
}

func TestAuthUsecase(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	repo := &stubUserRepo{
		users: map[string]domain.User{
			"frodo":   {ID: uuid.New(), Username: "frodo", PasswordHash: "secret"},
			"saruman": {ID: uuid.New(), Username: "saruman", PasswordHash: "corrupt"},
		},
	}

	uc := NewAuthUsecase(repo, stubHasher{}, logger)

	user, err := uc.Authenticate(context.Background(), "frodo", "secret")
	if err != nil || user.Username != "frodo" {
		t.Fatalf("expected valid login, got user=%v err=%v", user, err)
	}

	if _, err := uc.Authenticate(context.Background(), "frodo", "wrong"); !errors.Is(err, domain.ErrUnauthorized) {
		t.Errorf("wrong password err = %v, want ErrUnauthorized", err)
	}

	if _, err := uc.Authenticate(context.Background(), "gandalf", "secret"); !errors.Is(err, domain.ErrUnauthorized) {
		t.Errorf("missing user err = %v, want ErrUnauthorized", err)
	}

	if _, err := uc.Authenticate(context.Background(), "", ""); !errors.Is(err, domain.ErrUnauthorized) {
		t.Errorf("empty creds err = %v, want ErrUnauthorized", err)
	}

	if _, err := uc.Authenticate(context.Background(), "saruman", "secret"); err == nil || errors.Is(err, domain.ErrUnauthorized) {
		t.Errorf("corrupt hash err = %v, want internal error", err)
	}
}
