// Package security guards the loopback dashboard against
// DNS-rebinding and cross-origin browser requests.
package security

import (
	"net"
	"net/http"
	"net/url"
	"strings"
)

// LocalOnly protects the privileged loopback dashboard from
// DNS-rebinding and cross-origin browser requests. The listener is
// already bound to 127.0.0.1; Host, Fetch Metadata, and Origin
// checks together add the browser boundary around the control API.
// Fetch Metadata alone is not the protection: it is one signal,
// Origin validation pins scheme/host/port when present, and the
// loopback bind + Host check stop LAN/DNS-rebinding entry.
//
// Fetch Metadata policy: only "same-origin" and "none" (direct
// navigation: typed address, bookmark) are permitted. "same-site"
// is rejected — another port on 127.0.0.1 is same-site but
// cross-origin, and a hostile page there (including the isolated
// CybermanServer proxy origin, should its content ever be
// compromised) must not reach settings/device APIs. "cross-site"
// and unrecognized values are likewise rejected.
//
// Missing-metadata policy (explicit): a request with neither
// Sec-Fetch-Site nor Origin is allowed. That is how curl and other
// non-browser local diagnostics present, and any local process
// could call the loopback API directly anyway — the boundary here
// is against browser pages, and browsers that send Fetch Metadata
// or Origin are checked strictly above. Tradeoff: a browser too
// old to send either header could issue a blind cross-origin GET
// (it still cannot read the response, same-origin policy), and
// state-changing POSTs from such a browser carry an Origin, which
// is validated. A missing Origin is never treated as trust when
// Fetch Metadata says same-site/cross-site.
func LocalOnly(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !isLoopbackRequestHost(r.Host) {
			http.Error(w, "invalid Host header", http.StatusForbidden)
			return
		}
		// No navigation exception: proxied CybermanServer content
		// lives on its own isolated origin now, so nothing on this
		// privileged origin needs same-site/cross-site entry.
		switch site := strings.ToLower(strings.TrimSpace(r.Header.Get("Sec-Fetch-Site"))); site {
		case "", "same-origin", "none":
		case "same-site":
			http.Error(w, "same-site request blocked", http.StatusForbidden)
			return
		case "cross-site":
			http.Error(w, "cross-site request blocked", http.StatusForbidden)
			return
		default:
			http.Error(w, "unrecognized fetch metadata blocked", http.StatusForbidden)
			return
		}
		if origin := r.Header.Get("Origin"); origin != "" {
			u, err := url.Parse(origin)
			if err != nil || u.User != nil || !strings.EqualFold(u.Scheme, "http") ||
				u.Host == "" || u.Path != "" || u.RawQuery != "" ||
				u.Fragment != "" || u.Opaque != "" ||
				!strings.EqualFold(u.Host, r.Host) ||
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
