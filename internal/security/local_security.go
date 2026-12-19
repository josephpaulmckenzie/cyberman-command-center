// Package security guards the loopback dashboard against
// DNS-rebinding and cross-origin browser requests.
package security

import (
	"net"
	"net/http"
	"net/url"
	"strings"
)

// LocalOnly protects the loopback dashboard from DNS-rebinding and
// cross-origin browser requests. The listener is already bound to
// 127.0.0.1; checking Host and browser fetch metadata adds a second
// boundary around the control API.
func LocalOnly(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !isLoopbackRequestHost(r.Host) {
			http.Error(w, "invalid Host header", http.StatusForbidden)
			return
		}
		// No navigation exception: proxied CybermanServer content
		// lives on its own isolated origin now, so nothing on this
		// privileged origin needs cross-site entry.
		if strings.EqualFold(r.Header.Get("Sec-Fetch-Site"), "cross-site") {
			http.Error(w, "cross-site request blocked", http.StatusForbidden)
			return
		}
		if origin := r.Header.Get("Origin"); origin != "" {
			u, err := url.Parse(origin)
			if err != nil || u.User != nil || u.Scheme != "http" ||
				u.Host == "" || u.Path != "" || u.RawQuery != "" ||
				u.Fragment != "" || !strings.EqualFold(u.Host, r.Host) ||
				!isLoopbackRequestHost(u.Hostname()) {
				http.Error(w, "cross-origin request blocked", http.StatusForbidden)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

// MethodOnly rejects unsupported HTTP methods before a handler can
// perform an action. Allow is included for predictable client behavior.
func MethodOnly(method string, next http.HandlerFunc) http.HandlerFunc {
	return MethodsOnly([]string{method}, next)
}

func MethodsOnly(methods []string, next http.HandlerFunc) http.HandlerFunc {
	allowed := strings.Join(methods, ", ")
	return func(w http.ResponseWriter, r *http.Request) {
		for _, method := range methods {
			if r.Method == method {
				next(w, r)
				return
			}
		}
		w.Header().Set("Allow", allowed)
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func isLoopbackRequestHost(raw string) bool {
	host := raw
	if parsed, _, err := net.SplitHostPort(raw); err == nil {
		host = parsed
	}
	host = strings.Trim(strings.TrimSpace(host), "[]")
	if strings.EqualFold(strings.TrimSuffix(host, "."), "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}
