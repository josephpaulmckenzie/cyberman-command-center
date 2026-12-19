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
		if strings.EqualFold(r.Header.Get("Sec-Fetch-Site"), "cross-site") &&
			!isProxyTopLevelNavigation(r) {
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

// isProxyTopLevelNavigation reports whether r is a browser top-level
// navigation (new tab/window) to the CybermanServer proxy pages.
//
// Why this exists: the dashboard's "Open dashboard"/"Open lights"
// links use target="_blank" rel="noopener". With noopener the new
// tab has an opaque initiator, so browsers label even this
// same-origin navigation Sec-Fetch-Site: cross-site, and the blanket
// cross-site block above 403'd the links.
//
// Why it is safe to exempt ONLY this shape:
//   - Method is GET or HEAD: no state change is possible through the
//     proxy allowlist for these methods (dashboard/lights/files pages
//     and read-only status/file reads; every lights/upload action in
//     the allowlist is POST-only, and POSTs remain blocked
//     cross-site). Verified against proxyTarget in server_proxy.go.
//   - Sec-Fetch-Mode: navigate + Sec-Fetch-Dest: document (or empty
//     on older browsers) means a user-visible top-level page load,
//     not a subresource, fetch/XHR, iframe, or form POST an attacker
//     page could fire silently.
//   - Path is restricted to the proxy prefix, so no other dashboard
//     or API GET gains a cross-site exemption.
//   - The loopback Host check above and the Origin check below still
//     apply unchanged; a foreign Origin is still 403.
func isProxyTopLevelNavigation(r *http.Request) bool {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		return false
	}
	if !strings.EqualFold(r.Header.Get("Sec-Fetch-Mode"), "navigate") {
		return false
	}
	switch strings.ToLower(r.Header.Get("Sec-Fetch-Dest")) {
	case "document", "":
	default:
		return false
	}
	p := r.URL.Path
	return p == "/api/ui/server/proxy" ||
		strings.HasPrefix(p, "/api/ui/server/proxy/")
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
