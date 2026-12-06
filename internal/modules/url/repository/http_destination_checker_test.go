package repository

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
)

func TestIsBlockedAddr(t *testing.T) {
	tests := []struct {
		ip      string
		blocked bool
	}{
		// Blocked non-public addresses
		{"127.0.0.1", true},
		{"127.255.255.254", true},
		{"::1", true},
		{"::ffff:127.0.0.1", true},
		{"0.0.0.0", true},
		{"0.1.2.3", true},
		{"::", true},
		{"10.0.0.1", true},
		{"172.16.0.1", true},
		{"172.31.255.254", true},
		{"192.168.1.1", true},
		{"169.254.169.254", true}, // Cloud metadata
		{"::ffff:169.254.169.254", true},
		{"100.64.0.1", true},      // Carrier-grade NAT
		{"100.100.100.200", true}, // Alibaba Cloud metadata
		{"fc00::1", true},
		{"fe80::1", true},
		{"224.0.0.1", true},
		{"255.255.255.255", true},
		{"2001:db8::1", true},

		// Allowed public addresses
		{"1.1.1.1", false},
		{"8.8.8.8", false},
		{"93.184.216.34", false},
		{"2606:4700:4700::1111", false},
	}

	for _, tc := range tests {
		addr := netip.MustParseAddr(tc.ip)
		if got := isBlockedAddr(addr); got != tc.blocked {
			t.Errorf("isBlockedAddr(%s) = %v, want %v", tc.ip, got, tc.blocked)
		}
	}
}

func TestHTTPDestinationCheckerSSRFAndSchemeProtection(t *testing.T) {
	localSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer localSrv.Close()

	checker := NewHTTPDestinationChecker()

	// Loopback server must be blocked at socket dial time.
	err := checker.Verify(context.Background(), localSrv.URL)
	if !errors.Is(err, ErrBlockedDestinationIP) {
		t.Fatalf("Verify(loopback %s) err = %v, want ErrBlockedDestinationIP", localSrv.URL, err)
	}

	// Non-HTTP schemes and missing hosts must be rejected before dialing.
	for _, badURL := range []string{
		"file:///etc/passwd",
		"ftp://example.com/file",
		"gopher://127.0.0.1:6379/_INFO",
		"javascript:alert(1)",
		"http://",
	} {
		if err := checker.Verify(context.Background(), badURL); err == nil {
			t.Errorf("Verify(%q) = nil, expected error", badURL)
		}
	}
}

func TestHTTPDestinationCheckerHeadFallbackBodyLimitAndRedirects(t *testing.T) {
	var (
		headCalls atomic.Int32
		getCalls  atomic.Int32
		bytesSent atomic.Int64
	)

	mux := http.NewServeMux()
	mux.HandleFunc("/ok-head", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodHead {
			headCalls.Add(1)
			w.WriteHeader(http.StatusOK)
			return
		}
		getCalls.Add(1)
		w.WriteHeader(http.StatusOK)
	})
	mux.HandleFunc("/head-405", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodHead {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok via get"))
	})
	mux.HandleFunc("/not-found", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			getCalls.Add(1)
		}
		w.WriteHeader(http.StatusNotFound)
	})
	mux.HandleFunc("/huge-stream", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodHead {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		w.WriteHeader(http.StatusOK)
		chunk := []byte(strings.Repeat("x", 32<<10))
		// Attempt to stream 8 MiB; checker must abort well before reading all of it.
		for range 256 {
			n, err := w.Write(chunk)
			bytesSent.Add(int64(n))
			if flusher, ok := w.(http.Flusher); ok {
				flusher.Flush()
			}
			if err != nil {
				return
			}
		}
	})
	mux.HandleFunc("/redirect/", func(w http.ResponseWriter, r *http.Request) {
		stepStr := strings.TrimPrefix(r.URL.Path, "/redirect/")
		step, _ := strconv.Atoi(stepStr)
		if step <= 0 {
			w.WriteHeader(http.StatusOK)
			return
		}
		http.Redirect(w, r, "/redirect/"+strconv.Itoa(step-1), http.StatusFound)
	})
	mux.HandleFunc("/redirect-bad-scheme", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "file:///etc/passwd", http.StatusFound)
	})

	srv := httptest.NewServer(mux)
	defer srv.Close()

	checker := newHTTPDestinationChecker(true)

	// 1. HEAD 200 fast path does not issue GET.
	if err := checker.Verify(context.Background(), srv.URL+"/ok-head"); err != nil {
		t.Fatalf("Verify(/ok-head) error = %v", err)
	}
	if headCalls.Load() != 1 || getCalls.Load() != 0 {
		t.Errorf("expected 1 HEAD and 0 GET calls, got head=%d get=%d", headCalls.Load(), getCalls.Load())
	}

	// 2. HEAD 405 falls back to GET 200.
	if err := checker.Verify(context.Background(), srv.URL+"/head-405"); err != nil {
		t.Fatalf("Verify(/head-405) error = %v", err)
	}

	// 3. HEAD 404 fails fast without issuing GET.
	getCalls.Store(0)
	if err := checker.Verify(context.Background(), srv.URL+"/not-found"); err == nil {
		t.Fatal("Verify(/not-found) = nil, want error")
	}
	if getCalls.Load() != 0 {
		t.Errorf("expected 404 on HEAD not to fall back to GET, got %d GET calls", getCalls.Load())
	}

	// 4. Huge response stream is capped instead of reading the entire 8 MiB payload.
	if err := checker.Verify(context.Background(), srv.URL+"/huge-stream"); err != nil {
		t.Fatalf("Verify(/huge-stream) error = %v", err)
	}
	if sent := bytesSent.Load(); sent >= 4<<20 {
		t.Errorf("expected bounded read to close stream early, server wrote %d bytes", sent)
	}

	// 5. Redirects <= 5 succeed; > 5 fail; redirect to non-HTTP scheme fails.
	if err := checker.Verify(context.Background(), srv.URL+"/redirect/5"); err != nil {
		t.Errorf("Verify(5 redirects) error = %v, want nil", err)
	}
	if err := checker.Verify(context.Background(), srv.URL+"/redirect/6"); err == nil {
		t.Error("Verify(6 redirects) = nil, expected redirect limit error")
	}
	if err := checker.Verify(context.Background(), srv.URL+"/redirect-bad-scheme"); err == nil {
		t.Error("Verify(redirect to file://) = nil, expected scheme error")
	}
}
