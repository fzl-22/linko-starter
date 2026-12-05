package usecase

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"

	"github.com/google/uuid"

	"boot.dev/linko/internal/modules/url/domain"
)

type memShortURLRepo struct {
	items map[string]domain.ShortURL
}

func (m *memShortURLRepo) Create(_ context.Context, s *domain.ShortURL) error {
	if _, exists := m.items[s.ShortCode]; exists {
		return domain.ErrDuplicateShortCode
	}
	if s.ID == uuid.Nil {
		s.ID = uuid.New()
	}
	m.items[s.ShortCode] = *s
	return nil
}

func (m *memShortURLRepo) GetByShortCode(_ context.Context, code string) (*domain.ShortURL, error) {
	item, ok := m.items[code]
	if !ok {
		return nil, domain.ErrNotFound
	}
	return &item, nil
}

func (m *memShortURLRepo) ListRecent(_ context.Context, limit int) ([]domain.ShortURL, error) {
	out := make([]domain.ShortURL, 0, len(m.items))
	for _, v := range m.items {
		out = append(out, v)
		if len(out) >= limit {
			break
		}
	}
	return out, nil
}

type memStatsRepo struct {
	stats domain.RedirectStats
}

func (m *memStatsRepo) RecordRedirect(_ context.Context, _ string, bytesSaved int64) error {
	m.stats.Redirects++
	m.stats.BytesSaved += bytesSaved
	return nil
}

func (m *memStatsRepo) GetStats(_ context.Context) (domain.RedirectStats, error) {
	return m.stats, nil
}

type configurableChecker struct {
	err error
}

func (c *configurableChecker) Verify(_ context.Context, _ string) error {
	return c.err
}

func TestURLUsecaseFlowAndValidation(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	urlRepo := &memShortURLRepo{items: make(map[string]domain.ShortURL)}
	statsRepo := &memStatsRepo{}
	checker := &configurableChecker{}

	uc := NewURLUsecase(urlRepo, statsRepo, checker, logger)
	frodoID := uuid.New()

	if _, err := uc.Shorten(context.Background(), uuid.Nil, "https://example.com"); !errors.Is(err, domain.ErrUnauthorized) {
		t.Errorf("empty user err = %v, want ErrUnauthorized", err)
	}

	var badReq *BadRequestError
	if _, err := uc.Shorten(context.Background(), frodoID, ""); !errors.As(err, &badReq) {
		t.Errorf("empty url err = %v, want BadRequestError", err)
	}
	if _, err := uc.Shorten(context.Background(), frodoID, "not-a-valid-url"); !errors.As(err, &badReq) {
		t.Errorf("schemeless url err = %v, want BadRequestError", err)
	}

	code, err := uc.Shorten(context.Background(), frodoID, "https://www.boot.dev/courses/learn-golang")
	if err != nil {
		t.Fatalf("Shorten failed: %v", err)
	}
	if len(code) != 6 {
		t.Fatalf("len(code) = %d, want 6", len(code))
	}
	if got := urlRepo.items[code].CreatedBy; got == nil || *got != frodoID {
		t.Errorf("CreatedBy = %v, want %v", got, frodoID)
	}

	resolved, err := uc.ResolveAndTrack(context.Background(), code)
	if err != nil {
		t.Fatalf("ResolveAndTrack failed: %v", err)
	}
	if resolved != "https://www.boot.dev/courses/learn-golang" {
		t.Errorf("resolved = %q, want original URL", resolved)
	}

	if _, err := uc.ResolveAndTrack(context.Background(), "MISSING"); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("missing code err = %v, want ErrNotFound", err)
	}

	checker.err = errors.New("connection refused")
	if _, err := uc.ResolveAndTrack(context.Background(), code); !errors.Is(err, domain.ErrDestinationUnavailable) {
		t.Errorf("down destination err = %v, want ErrDestinationUnavailable", err)
	}

	urls, err := uc.List(context.Background())
	if err != nil || len(urls) != 1 {
		t.Fatalf("List got len=%d err=%v, want len=1", len(urls), err)
	}

	stats, err := uc.GetStats(context.Background())
	if err != nil {
		t.Fatalf("GetStats failed: %v", err)
	}
	if stats.Redirects != 1 || stats.BytesSaved <= 0 {
		t.Errorf("unexpected stats: %+v", stats)
	}
}
