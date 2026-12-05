package security

import (
	"context"
	"testing"

	"go.opentelemetry.io/otel/trace/noop"
	"golang.org/x/crypto/bcrypt"
)

func TestBcryptHasher(t *testing.T) {
	hasher := NewBcryptHasher(noop.NewTracerProvider().Tracer("test"))

	hash, err := bcrypt.GenerateFromPassword([]byte("ofTheNineFingers"), bcrypt.MinCost)
	if err != nil {
		t.Fatalf("GenerateFromPassword: %v", err)
	}

	ok, err := hasher.Compare(context.Background(), "ofTheNineFingers", string(hash))
	if err != nil || !ok {
		t.Fatalf("expected match, got ok=%v err=%v", ok, err)
	}

	ok, err = hasher.Compare(context.Background(), "wrongPassword", string(hash))
	if err != nil || ok {
		t.Fatalf("expected mismatch without error, got ok=%v err=%v", ok, err)
	}

	_, err = hasher.Compare(context.Background(), "anything", "invalidFormat")
	if err == nil {
		t.Fatal("expected error for malformed bcrypt hash")
	}
}
