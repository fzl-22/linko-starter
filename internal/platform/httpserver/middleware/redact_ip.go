package middleware

import (
	"net"
	"net/netip"
	"strings"
)

func RedactIP(address string) string {
	host := address
	if h, _, err := net.SplitHostPort(address); err == nil {
		host = h
	}

	addr, err := netip.ParseAddr(host)
	if err != nil {
		return host
	}
	addr = addr.Unmap()

	if addr.Is4() {
		octets := strings.Split(addr.String(), ".")
		octets[len(octets)-1] = "x"
		return strings.Join(octets, ".")
	}

	parts := strings.Split(addr.String(), ":")
	parts[len(parts)-1] = "x"
	return strings.Join(parts, ":")
}
