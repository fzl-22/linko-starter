package usecase

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"strings"

	"github.com/google/uuid"

	"boot.dev/linko/internal/modules/url/domain"
	"boot.dev/linko/internal/pkg/audit"
)

const (
	shortCodeLen   = 6
	maxCreateRetry = 10
	maxListedURLs  = 10
	shortURLLen    = len("http://localhost:8080/") + shortCodeLen
)

type BadRequestError struct {
	Err error
}

func (e *BadRequestError) Error() string {
	return e.Err.Error()
}

func (e *BadRequestError) Unwrap() error {
	return e.Err
}

type URLUsecase interface {
	Shorten(ctx context.Context, userID uuid.UUID, longURL string) (string, error)
	ResolveAndTrack(ctx context.Context, shortCode string) (string, error)
	List(ctx context.Context) ([]domain.ShortURL, error)
	GetStats(ctx context.Context) (domain.RedirectStats, error)
}

type urlUsecase struct {
	shortURLRepo domain.ShortURLRepository
	statsRepo    domain.StatsRepository
	destChecker  domain.DestinationChecker
	logger       *slog.Logger
}

func NewURLUsecase(
	shortURLRepo domain.ShortURLRepository,
	statsRepo domain.StatsRepository,
	destChecker domain.DestinationChecker,
	logger *slog.Logger,
) URLUsecase {
	return &urlUsecase{
		shortURLRepo: shortURLRepo,
		statsRepo:    statsRepo,
		destChecker:  destChecker,
		logger:       logger,
	}
}

func (u *urlUsecase) Shorten(ctx context.Context, userID uuid.UUID, longURL string) (string, error) {
	if userID == uuid.Nil {
		return "", domain.ErrUnauthorized
	}
	if longURL == "" {
		return "", &BadRequestError{Err: domain.ErrMissingURL}
	}

	parsed, err := url.Parse(longURL)
	if err != nil {
		return "", &BadRequestError{Err: fmt.Errorf("invalid URL: %w", err)}
	}
	if (!strings.EqualFold(parsed.Scheme, "http") && !strings.EqualFold(parsed.Scheme, "https")) || parsed.Hostname() == "" {
		return "", &BadRequestError{Err: domain.ErrInvalidURL}
	}

	if err := u.destChecker.Verify(ctx, longURL); err != nil {
		return "", &BadRequestError{Err: fmt.Errorf("invalid target URL: %w", err)}
	}

	actorID := userID
	for range maxCreateRetry {
		shortCode := rand.Text()[:shortCodeLen]
		shortURL := &domain.ShortURL{
			ShortCode: shortCode,
			LongURL:   longURL,
			Fields: audit.Fields{
				CreatedBy: &actorID,
				UpdatedBy: &actorID,
			},
		}
		err := u.shortURLRepo.Create(ctx, shortURL)
		if err != nil {
			if errors.Is(err, domain.ErrDuplicateShortCode) {
				continue
			}
			return "", fmt.Errorf("failed to shorten URL: %w", err)
		}

		u.logger.InfoContext(
			ctx,
			"Successfully generated short code",
			slog.String("long_url", longURL),
			slog.String("short_code", shortCode),
		)
		return shortCode, nil
	}

	return "", fmt.Errorf("failed to shorten URL: %w", domain.ErrCodeGenerationFailed)
}

func (u *urlUsecase) ResolveAndTrack(ctx context.Context, shortCode string) (string, error) {
	shortURL, err := u.shortURLRepo.GetByShortCode(ctx, strings.ToUpper(shortCode))
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			return "", domain.ErrNotFound
		}
		u.logger.InfoContext(ctx, "failed to lookup URL", slog.Any("error", err))
		return "", fmt.Errorf("internal server error: %w", err)
	}

	if err := u.destChecker.Verify(ctx, shortURL.LongURL); err != nil {
		return "", fmt.Errorf("%w: %w", domain.ErrDestinationUnavailable, err)
	}

	bytesSaved := int64(len(shortURL.LongURL) - shortURLLen)
	if err := u.statsRepo.RecordRedirect(ctx, shortURL.ShortCode, bytesSaved); err != nil {
		u.logger.ErrorContext(ctx, "failed to record redirect stats", slog.Any("error", err))
	}

	return shortURL.LongURL, nil
}

func (u *urlUsecase) List(ctx context.Context) ([]domain.ShortURL, error) {
	urls, err := u.shortURLRepo.ListRecent(ctx, maxListedURLs)
	if err != nil {
		u.logger.ErrorContext(ctx, "failed to list URLs", slog.Any("error", err))
		return nil, fmt.Errorf("failed to list URLs: %w", err)
	}
	return urls, nil
}

func (u *urlUsecase) GetStats(ctx context.Context) (domain.RedirectStats, error) {
	stats, err := u.statsRepo.GetStats(ctx)
	if err != nil {
		u.logger.ErrorContext(ctx, "failed to get redirect stats", slog.Any("error", err))
		return domain.RedirectStats{}, fmt.Errorf("failed to get stats: %w", err)
	}
	return stats, nil
}
