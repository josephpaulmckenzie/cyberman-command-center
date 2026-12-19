package app

// Origin isolation for the CybermanServer browser proxy.
//
// Proxied upstream HTML is untrusted content. Serving it from the
// privileged dashboard origin (127.0.0.1:<uiPort>) would let any
// script in it call same-origin settings/device APIs. Instead the
// proxy gets its own listener bound to 127.0.0.1 on an ephemeral
// port: a genuinely separate browser origin (scheme+host+port)
// where ONLY the allowlisted proxy handler is registered — no
// settings, phone, Mac, camera, or clipboard routes exist here.
// The dashboard learns the origin from /api/ui/status
// (serverProxyOrigin) and points Open dashboard/lights at it.
// Ephemeral port also means the origin is not a fixed target other
// local pages can hard-code; it changes every restart.
//
// Defense in depth on this listener:
//   - Host must be exactly the bound 127.0.0.1:<port> (DNS-rebinding
//     / Host-substitution refusal).
//   - Origin, when present, must be this origin. Sole exception:
//     the literal "null" a browser sends for a navigational form
//     POST from a no-referrer document, accepted only when Fetch
//     Metadata independently says same-origin (a forbidden header
//     no page can forge). Referrer-Policy below is same-origin,
//     not no-referrer, precisely so our own pages' form POSTs
//     (lights, file upload) carry their real Origin instead of
//     "null" — no-referrer nulls Origin on form POSTs and the
//     guard then refuses the proxy's own pages.
//   - Fetch metadata: only top-level GET/HEAD navigation (the
//     dashboard links, user-visible) may arrive cross-site /
//     same-site; every other request (fetch/XHR, iframe, form or
//     API POST) must be same-origin, so neither a random website
//     nor the privileged dashboard origin can drive lights/upload
//     through here, and proxied pages cannot be framed.
//   - Strict CSP + frame denial on every response (server_proxy.go
//     sets the same headers on proxied content).
//   - No cookies are set or forwarded in either direction.

import (
	"fmt"
	"net"
	"net/http"
	"strings"
	"sync/atomic"
	"time"
)

// proxyHost is the exact Host of the isolated listener
// ("127.0.0.1:<port>"), "" until startProxyListener succeeds.
// Atomic: set once at startup, read by status + middleware.
type proxyState struct{ host atomic.Value } // string

func (s *server) proxyOrigin() string {
	if s.proxy == nil {
		return ""
	}
	h, _ := s.proxy.host.Load().(string)
	if h == "" {
		return ""
	}
	return "http://" + h
}

// proxyHandler is the complete route table of the isolated origin:
// the allowlisted proxy and nothing else.
func (s *server) proxyHandler() http.Handler {
	// No ServeMux: its path cleaning would 301-redirect shapes
	// like //host/x instead of letting the allowlist refuse them.
	return s.isolatedOnly(http.HandlerFunc(s.handleServerProxy))
}

func (s *server) isolatedOnly(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Security-Policy", proxyCSP)
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "no-store")
		// same-origin, NOT no-referrer: no-referrer makes the
		// browser send Origin: null on navigational form POSTs,
		// which the Origin guard below would (rightly) refuse.
		// same-origin still sends no Referer cross-origin.
		w.Header().Set("Referrer-Policy", "same-origin")

		wantHost := ""
		if s.proxy != nil {
			wantHost, _ = s.proxy.host.Load().(string)
		}
		if wantHost != "" {
			if !strings.EqualFold(r.Host, wantHost) {
				http.Error(w, "invalid Host header", http.StatusForbidden)
				return
			}
		} else if !isLoopbackHost(r.Host) {
			http.Error(w, "invalid Host header", http.StatusForbidden)
			return
		}
		site := strings.ToLower(strings.TrimSpace(r.Header.Get("Sec-Fetch-Site")))
		if origin := strings.TrimSpace(r.Header.Get("Origin")); origin != "" &&
			!strings.EqualFold(origin, "http://"+r.Host) &&
			!(origin == "null" && site == "same-origin") {
			// "null" alone is never trust: sandboxed/data-URL
			// hostile forms send it too. It passes only with
			// Fetch Metadata confirming same-origin, which a
			// cross-site/same-site page cannot produce.
			http.Error(w, "cross-origin request blocked", http.StatusForbidden)
			return
		}
		switch site {
		case "", "same-origin", "none":
			// Same-origin page, direct navigation/bookmark, or a
			// non-browser local client (Origin already checked).
		default: // cross-site, same-site (incl. privileged origin)
			if !isTopLevelNavigation(r) {
				http.Error(w, "cross-site request blocked", http.StatusForbidden)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

// isTopLevelNavigation: user-visible page load only. GET/HEAD
// through the proxy allowlist is read-only (pages/status/file
// reads); all state-changing proxy actions are POST and therefore
// never exempt.
func isTopLevelNavigation(r *http.Request) bool {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		return false
	}
	if !strings.EqualFold(r.Header.Get("Sec-Fetch-Mode"), "navigate") {
		return false
	}
	switch strings.ToLower(r.Header.Get("Sec-Fetch-Dest")) {
	case "document", "":
		return true
	}
	return false
}

func isLoopbackHost(raw string) bool {
	host := raw
	if h, _, err := net.SplitHostPort(raw); err == nil {
		host = h
	}
	host = strings.Trim(strings.TrimSpace(host), "[]")
	if strings.EqualFold(strings.TrimSuffix(host, "."), "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// startProxyListener binds the isolated origin on 127.0.0.1 with an
// ephemeral port and serves it in the background. On failure the
// proxy is simply unavailable (dashboard links stay disabled);
// there is deliberately NO fallback to serving proxied content
// from the privileged dashboard origin.
func (s *server) startProxyListener() (string, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", err
	}
	if s.proxy == nil {
		s.proxy = &proxyState{}
	}
	s.proxy.host.Store(ln.Addr().String())
	srv := &http.Server{
		Handler:           s.proxyHandler(),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
		// Generous write window for 100 MB file downloads on
		// loopback; handler timeouts bound upstream work.
		WriteTimeout: 180 * time.Second,
	}
	go func() {
		if err := srv.Serve(ln); err != nil && err != http.ErrServerClosed {
			fmt.Println("CybermanServer proxy listener stopped:", err)
		}
	}()
	return "http://" + ln.Addr().String(), nil
}
