package repository

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"syscall"
	"time"

	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"

	"boot.dev/linko/internal/modules/url/domain"
)

const (
	defaultDestinationTimeout = 10 * time.Second
	defaultDialTimeout        = 5 * time.Second
	defaultDialKeepAlive      = 30 * time.Second
	maxDestinationRedirects   = 5
	maxResponseDrainBytes     = 64 << 10 // 64 KiB cap so giant responses never cause OOM
)

// ErrBlockedDestinationIP is returned when a target URL resolves to a loopback,
// private, link-local, multicast, or reserved IP range (SSRF protection).
var ErrBlockedDestinationIP = errors.New("destination IP address is not allowed")

var blockedPrefixes = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),       // RFC 1122 "this host on this network"
	netip.MustParsePrefix("100.64.0.0/10"),   // RFC 6598 Carrier-Grade NAT / cloud metadata (e.g. 100.100.100.200)
	netip.MustParsePrefix("192.0.0.0/24"),    // RFC 6890 IETF protocol assignments
	netip.MustParsePrefix("192.0.2.0/24"),    // RFC 5737 TEST-NET-1
	netip.MustParsePrefix("198.18.0.0/15"),   // RFC 2544 benchmarking
	netip.MustParsePrefix("198.51.100.0/24"), // RFC 5737 TEST-NET-2
	netip.MustParsePrefix("203.0.113.0/24"),  // RFC 5737 TEST-NET-3
	netip.MustParsePrefix("240.0.0.0/4"),     // Reserved / broadcast
	netip.MustParsePrefix("100::/64"),        // RFC 6666 discard-only
	netip.MustParsePrefix("2001:db8::/32"),   // RFC 3849 documentation
	netip.MustParsePrefix("fec0::/10"),       // RFC 3879 deprecated site-local
}

type HTTPDestinationChecker struct {
	client *http.Client
}

func NewHTTPDestinationChecker() domain.DestinationChecker {
	return newHTTPDestinationChecker(false)
}

func newHTTPDestinationChecker(allowPrivateHosts bool) *HTTPDestinationChecker {
	var baseTransport *http.Transport
	if dt, ok := http.DefaultTransport.(*http.Transport); ok {
		baseTransport = dt.Clone()
	} else {
		baseTransport = &http.Transport{}
	}

	// Never route user-supplied destination checks through ambient HTTP_PROXY
	// environment variables, which could otherwise bypass Dialer.Control SSRF checks.
	baseTransport.Proxy = nil

	dialer := &net.Dialer{
		Timeout:   defaultDialTimeout,
		KeepAlive: defaultDialKeepAlive,
	}
	if !allowPrivateHosts {
		dialer.Control = blockNonPublicSocketAddr
	}
	baseTransport.DialContext = dialer.DialContext

	return &HTTPDestinationChecker{
		// otelhttp.NewTransport wraps the SSRF-hardened transport so every outbound
		// check emits OpenTelemetry client spans + http.client.request.duration metrics
		// and injects W3C traceparent headers.
		client: &http.Client{
			Timeout:   defaultDestinationTimeout,
			Transport: otelhttp.NewTransport(baseTransport),
			CheckRedirect: func(req *http.Request, via []*http.Request) error {
				if len(via) > maxDestinationRedirects {
					return fmt.Errorf("stopped after %d redirects", maxDestinationRedirects)
				}
				if !isAllowedScheme(req.URL.Scheme) {
					return fmt.Errorf("redirect to unsupported scheme %q", req.URL.Scheme)
				}
				return nil
			},
		},
	}
}

func (c *HTTPDestinationChecker) Verify(ctx context.Context, targetURL string) error {
	parsed, err := url.Parse(targetURL)
	if err != nil {
		return fmt.Errorf("invalid target URL: %w", err)
	}
	if !isAllowedScheme(parsed.Scheme) || parsed.Hostname() == "" {
		return fmt.Errorf("target URL must use http or https with a valid host")
	}

	// Bound total wall-clock time across HEAD + optional GET fallback.
	verifyCtx, cancel := context.WithTimeout(ctx, defaultDestinationTimeout)
	defer cancel()

	status, err := c.probe(verifyCtx, http.MethodHead, targetURL)
	if err != nil {
		return err
	}
	if status < http.StatusBadRequest {
		return nil
	}
	if !shouldFallbackToGet(status) {
		return fmt.Errorf("destination returned status %d", status)
	}

	status, err = c.probe(verifyCtx, http.MethodGet, targetURL)
	if err != nil {
		return err
	}
	if status >= http.StatusBadRequest {
		return fmt.Errorf("destination returned status %d", status)
	}
	return nil
}

func (c *HTTPDestinationChecker) probe(ctx context.Context, method, targetURL string) (int, error) {
	req, err := http.NewRequestWithContext(ctx, method, targetURL, nil)
	if err != nil {
		return 0, fmt.Errorf("failed to create request: %w", err)
	}

	resp, err := c.client.Do(req)
	if err != nil {
		return 0, fmt.Errorf("destination unreachable: %w", err)
	}
	defer resp.Body.Close()

	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxResponseDrainBytes))
	return resp.StatusCode, nil
}

func shouldFallbackToGet(headStatus int) bool {
	switch headStatus {
	case http.StatusBadRequest,
		http.StatusForbidden,
		http.StatusMethodNotAllowed,
		http.StatusNotImplemented:
		return true
	default:
		return false
	}
}

func isAllowedScheme(scheme string) bool {
	return strings.EqualFold(scheme, "http") || strings.EqualFold(scheme, "https")
}

// blockNonPublicSocketAddr runs on the resolved socket address right before
// connect(2), preventing both direct SSRF and DNS-rebinding / redirect SSRF.
func blockNonPublicSocketAddr(_, address string, _ syscall.RawConn) error {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrBlockedDestinationIP, err)
	}
	if zoneIdx := strings.IndexByte(host, '%'); zoneIdx >= 0 {
		host = host[:zoneIdx]
	}

	addr, err := netip.ParseAddr(host)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrBlockedDestinationIP, err)
	}
	if isBlockedAddr(addr) {
		return fmt.Errorf("%w: %s", ErrBlockedDestinationIP, addr)
	}
	return nil
}

func isBlockedAddr(addr netip.Addr) bool {
	addr = addr.Unmap()
	if !addr.IsValid() ||
		addr.IsUnspecified() ||
		addr.IsLoopback() ||
		addr.IsPrivate() ||
		addr.IsLinkLocalUnicast() ||
		addr.IsLinkLocalMulticast() ||
		addr.IsMulticast() {
		return true
	}
	for _, prefix := range blockedPrefixes {
		if prefix.Contains(addr) {
			return true
		}
	}
	return false
}
