package httpserver_test

import (
	"context"
	"encoding/base64"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"
	"go.opentelemetry.io/otel/trace/noop"

	"boot.dev/linko/internal/modules/system"
	urlmodule "boot.dev/linko/internal/modules/url"
	urldomain "boot.dev/linko/internal/modules/url/domain"
	usermodule "boot.dev/linko/internal/modules/user"
	userdomain "boot.dev/linko/internal/modules/user/domain"
	"boot.dev/linko/internal/platform/httpserver"
)

var testFrodoID = uuid.MustParse("01939b9e-7890-7000-8000-000000000001")

type fakeAuthUC struct{}

func (fakeAuthUC) Authenticate(_ context.Context, username, password string) (*userdomain.User, error) {
	if username == "frodo" && password == "ofTheNineFingers" {
		return &userdomain.User{ID: testFrodoID, Username: "frodo"}, nil
	}
	return nil, userdomain.ErrUnauthorized
}

type fakeURLUC struct {
	urls map[string]string
}

func (f *fakeURLUC) Shorten(_ context.Context, userID uuid.UUID, longURL string) (string, error) {
	if userID == uuid.Nil {
		return "", urldomain.ErrUnauthorized
	}
	f.urls["ABC123"] = longURL
	return "ABC123", nil
}

func (f *fakeURLUC) ResolveAndTrack(_ context.Context, shortCode string) (string, error) {
	u, ok := f.urls[strings.ToUpper(shortCode)]
	if !ok {
		return "", urldomain.ErrNotFound
	}
	return u, nil
}

func (f *fakeURLUC) List(_ context.Context) ([]urldomain.ShortURL, error) {
	out := make([]urldomain.ShortURL, 0, len(f.urls))
	for k, v := range f.urls {
		out = append(out, urldomain.ShortURL{ShortCode: k, LongURL: v})
	}
	return out, nil
}

func (f *fakeURLUC) GetStats(_ context.Context) (urldomain.RedirectStats, error) {
	return urldomain.RedirectStats{Redirects: 3, BytesSaved: 42}, nil
}

func TestServerModulesIntegration(t *testing.T) {
	tracer := noop.NewTracerProvider().Tracer("test")
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	urlUC := &fakeURLUC{urls: make(map[string]string)}

	var shutdownCalled atomic.Bool
	userMod := usermodule.NewModuleFromUsecase(fakeAuthUC{}, tracer)
	systemMod := system.NewModule("development", func() { shutdownCalled.Store(true) }, userMod.AuthMiddleware, tracer)
	urlMod := urlmodule.NewModuleFromUsecase(urlUC, userMod.AuthMiddleware, tracer)

	srv := httpserver.New(httpserver.ServerConfig{
		Port:   0,
		Logger: logger,
		Tracer: tracer,
		Modules: []httpserver.RouteRegistrar{
			systemMod,
			userMod,
			urlMod,
		},
	})
	app := srv.App()

	authHeader := "Basic " + base64.StdEncoding.EncodeToString([]byte("frodo:ofTheNineFingers"))

	// 1. GET /
	resp, err := app.Test(httptest.NewRequest(http.MethodGet, "/", nil))
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("GET / status=%v err=%v", resp.StatusCode, err)
	}

	// 2. GET /metrics
	resp, err = app.Test(httptest.NewRequest(http.MethodGet, "/metrics", nil))
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /metrics status=%v err=%v", resp.StatusCode, err)
	}

	// 2a. GET /healthz and /readyz
	resp, err = app.Test(httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /healthz status=%v err=%v", resp.StatusCode, err)
	}
	resp, err = app.Test(httptest.NewRequest(http.MethodGet, "/readyz", nil))
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /readyz status=%v err=%v", resp.StatusCode, err)
	}

	// 3. POST /api/login unauthorized vs authorized
	resp, _ = app.Test(httptest.NewRequest(http.MethodPost, "/api/login", nil))
	if resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("unauthenticated /api/login status = %d, want 401", resp.StatusCode)
	}

	loginReq := httptest.NewRequest(http.MethodPost, "/api/login", nil)
	loginReq.Header.Set("Authorization", authHeader)
	resp, _ = app.Test(loginReq)
	if resp.StatusCode != http.StatusOK {
		t.Errorf("authenticated /api/login status = %d, want 200", resp.StatusCode)
	}

	// 4. POST /api/shorten
	shortenReq := httptest.NewRequest(http.MethodPost, "/api/shorten", strings.NewReader("url=https://example.com"))
	shortenReq.Header.Set("Authorization", authHeader)
	shortenReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, _ = app.Test(shortenReq)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("POST /api/shorten status = %d, want 201", resp.StatusCode)
	}
	codeBytes, _ := io.ReadAll(resp.Body)
	if string(codeBytes) != "ABC123" {
		t.Errorf("shortCode = %q, want ABC123", string(codeBytes))
	}

	// 5. GET /abc123 redirect
	resp, _ = app.Test(httptest.NewRequest(http.MethodGet, "/abc123", nil))
	if resp.StatusCode != http.StatusFound || resp.Header.Get("Location") != "https://example.com" {
		t.Errorf("redirect status=%d location=%q", resp.StatusCode, resp.Header.Get("Location"))
	}

	// 6. GET /api/urls and GET /api/stats
	urlsReq := httptest.NewRequest(http.MethodGet, "/api/urls", nil)
	urlsReq.Header.Set("Authorization", authHeader)
	resp, _ = app.Test(urlsReq)
	if resp.StatusCode != http.StatusOK {
		t.Errorf("GET /api/urls status = %d, want 200", resp.StatusCode)
	}

	statsReq := httptest.NewRequest(http.MethodGet, "/api/stats", nil)
	statsReq.Header.Set("Authorization", authHeader)
	resp, _ = app.Test(statsReq)
	if resp.StatusCode != http.StatusOK {
		t.Errorf("GET /api/stats status = %d, want 200", resp.StatusCode)
	}

	// 7. POST /debug/shutdown (requires auth + non-production env)
	resp, _ = app.Test(httptest.NewRequest(http.MethodPost, "/debug/shutdown", nil))
	if resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("unauthenticated POST /debug/shutdown status = %d, want 401", resp.StatusCode)
	}

	shutdownReq := httptest.NewRequest(http.MethodPost, "/debug/shutdown", nil)
	shutdownReq.Header.Set("Authorization", authHeader)
	resp, _ = app.Test(shutdownReq)
	if resp.StatusCode != http.StatusOK {
		t.Errorf("authenticated POST /debug/shutdown status = %d, want 200", resp.StatusCode)
	}

	// 8. /readyz flips to 503 once shutdown has been signaled
	systemMod.MarkShuttingDown()
	resp, _ = app.Test(httptest.NewRequest(http.MethodGet, "/readyz", nil))
	if resp.StatusCode != http.StatusServiceUnavailable {
		t.Errorf("GET /readyz after shutdown status = %d, want 503", resp.StatusCode)
	}
	// /healthz stays 200 while the process is still up
	resp, _ = app.Test(httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if resp.StatusCode != http.StatusOK {
		t.Errorf("GET /healthz after shutdown status = %d, want 200", resp.StatusCode)
	}
}
