package domain

import (
	"context"
	"errors"

	"github.com/google/uuid"

	"boot.dev/linko/internal/pkg/audit"
)

var (
	ErrNotFound               = errors.New("not found")
	ErrUnauthorized           = errors.New("unauthorized")
	ErrMissingURL             = errors.New("missing url parameter")
	ErrInvalidURL             = errors.New("invalid URL: must include scheme (http/https) and host")
	ErrDestinationUnavailable = errors.New("destination unavailable")
	ErrDuplicateShortCode     = errors.New("short code already exists")
	ErrCodeGenerationFailed   = errors.New("failed to generate unique short code")
)

type ShortURL struct {
	ID        uuid.UUID `json:"-"`
	ShortCode string    `json:"short_code"`
	LongURL   string    `json:"long_url"`
	audit.Fields
}

type RedirectStats struct {
	Redirects  int64 `json:"redirects"`
	BytesSaved int64 `json:"bytes_saved"`
}

type ShortURLRepository interface {
	Create(ctx context.Context, shortURL *ShortURL) error
	GetByShortCode(ctx context.Context, shortCode string) (*ShortURL, error)
	ListRecent(ctx context.Context, limit int) ([]ShortURL, error)
}

type StatsRepository interface {
	RecordRedirect(ctx context.Context, shortCode string, bytesSaved int64) error
	GetStats(ctx context.Context) (RedirectStats, error)
}

type DestinationChecker interface {
	Verify(ctx context.Context, targetURL string) error
}
