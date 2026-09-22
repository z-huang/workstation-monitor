// Package allowlist restricts HTTP access by client source IP.
package allowlist

import (
	"fmt"
	"net"
	"net/http"
	"strings"
)

// List is a set of allowed IP addresses and CIDR networks.
// An empty List allows all clients.
type List struct {
	nets []*net.IPNet
}

// Parse builds a List from a comma-separated string of IPs or CIDRs
// (e.g. "127.0.0.1,10.0.0.0/8,::1"). Empty or whitespace-only input
// yields an empty List that allows every client.
func Parse(spec string) (*List, error) {
	l := &List{}
	for _, part := range strings.Split(spec, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		if !strings.Contains(part, "/") {
			ip := net.ParseIP(part)
			if ip == nil {
				return nil, fmt.Errorf("invalid IP address %q", part)
			}
			bits := 32
			if ip.To4() == nil {
				bits = 128
			}
			part = fmt.Sprintf("%s/%d", part, bits)
		}
		_, ipNet, err := net.ParseCIDR(part)
		if err != nil {
			return nil, fmt.Errorf("invalid CIDR %q: %w", part, err)
		}
		l.nets = append(l.nets, ipNet)
	}
	return l, nil
}

// Empty reports whether the list has no entries (allow-all).
func (l *List) Empty() bool {
	return l == nil || len(l.nets) == 0
}

// Contains reports whether ip is allowed.
func (l *List) Contains(ip net.IP) bool {
	if l.Empty() {
		return true
	}
	if ip == nil {
		return false
	}
	for _, n := range l.nets {
		if n.Contains(ip) {
			return true
		}
	}
	return false
}

// Middleware rejects requests whose RemoteAddr is not in the list
// with HTTP 403. An empty list is a no-op.
func (l *List) Middleware(next http.Handler) http.Handler {
	if l.Empty() {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host, _, err := net.SplitHostPort(r.RemoteAddr)
		if err != nil {
			// RemoteAddr without port (rare); try as bare IP.
			host = r.RemoteAddr
		}
		ip := net.ParseIP(host)
		if !l.Contains(ip) {
			http.Error(w, "Forbidden", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}
