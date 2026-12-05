package errattr

import (
	"errors"
	"fmt"
	"log/slog"
	"testing"
)

func TestWithAttrsAndAttrs(t *testing.T) {
	if WithAttrs(nil, "k", "v") != nil {
		t.Fatal("expected nil error to stay nil")
	}

	base := errors.New("boom")
	inner := WithAttrs(base, slog.String("short_code", "ABC123"))
	outer := fmt.Errorf("wrapped: %w", WithAttrs(inner, "attempt", 2, "dangling"))

	if !errors.Is(outer, base) {
		t.Fatal("expected errors.Is to match base error")
	}

	attrs := Attrs(outer)
	if len(attrs) != 3 {
		t.Fatalf("len(attrs) = %d, want 3 (%v)", len(attrs), attrs)
	}
	if attrs[0].Key != "attempt" || attrs[0].Value.Int64() != 2 {
		t.Errorf("unexpected attrs[0]: %v", attrs[0])
	}
	if attrs[1].Key != "!BADKEY" || attrs[1].Value.String() != "dangling" {
		t.Errorf("unexpected attrs[1]: %v", attrs[1])
	}
	if attrs[2].Key != "short_code" || attrs[2].Value.String() != "ABC123" {
		t.Errorf("unexpected attrs[2]: %v", attrs[2])
	}
}
