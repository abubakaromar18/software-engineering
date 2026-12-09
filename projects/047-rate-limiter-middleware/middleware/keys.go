package middleware

import (
	"errors"
	"fmt"
	"net"
	"net/http"
	"strings"
)

// KeyFunc extracts the identity a request is rate limited by.
type KeyFunc func(r *http.Request) (string, error)

// ErrNoKey means the request carried no usable identity.
var ErrNoKey = errors.New("no rate-limit key")

// ByClientIP keys requests by client IP address.
//
// When trustProxy is false the TCP peer address is used, which cannot be
// spoofed. Set trustProxy only when the service sits behind a reverse proxy
// you control that overwrites X-Forwarded-For; otherwise any client can
// claim to be anyone and dodge the limit by sending a fake header.
func ByClientIP(trustProxy bool) KeyFunc {
	return func(r *http.Request) (string, error) {
		if trustProxy {
			// The left-most entry is the original client as recorded by
			// the first proxy.
			if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
				first, _, _ := strings.Cut(xff, ",")
				if ip := net.ParseIP(strings.TrimSpace(first)); ip != nil {
					return "ip:" + ip.String(), nil
				}
			}
		}
		host, _, err := net.SplitHostPort(r.RemoteAddr)
		if err != nil {
			host = r.RemoteAddr // RemoteAddr without a port
		}
		ip := net.ParseIP(host)
		if ip == nil {
			return "", fmt.Errorf("%w: unparseable remote address %q", ErrNoKey, r.RemoteAddr)
		}
		return "ip:" + ip.String(), nil
	}
}

// ByHeader keys requests by the value of a header, typically an API key.
// Requests without the header are rejected with ErrNoKey.
func ByHeader(name string) KeyFunc {
	return func(r *http.Request) (string, error) {
		v := strings.TrimSpace(r.Header.Get(name))
		if v == "" {
			return "", fmt.Errorf("%w: missing %s header", ErrNoKey, name)
		}
		return "hdr:" + v, nil
	}
}
