package security

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestLocalOnlyRejectsUntrustedHosts(t *testing.T) {
	handler := LocalOnly(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	for _, host := range []string{
		"attacker.example", "localhost.attacker.example",
		"192.0.2.10:8771", "127.0.0.1.attacker.example",
	} {
		t.Run(host, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "http://"+host+"/", nil)
			req.Host = host
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			if rec.Code != http.StatusForbidden {
				t.Fatalf("Host %q: status=%d, want 403", host, rec.Code)
			}
		})
	}
}

func TestLocalOnlyAllowsLoopbackAndSameOrigin(t *testing.T) {
	handler := LocalOnly(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	for _, host := range []string{"127.0.0.1:8771", "localhost:8771", "[::1]:8771"} {
		t.Run(host, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8771/", nil)
			req.Host = host
			req.Header.Set("Origin", "http://"+host)
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			if rec.Code != http.StatusNoContent {
				t.Fatalf("Host %q: status=%d body=%q", host, rec.Code, rec.Body.String())
			}
		})
	}
}

func TestLocalOnlyRejectsCrossOriginAndCrossSite(t *testing.T) {
	handler := LocalOnly(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	tests := []struct {
		name   string
		origin string
		fetch  string
	}{
		{name: "foreign origin", origin: "http://attacker.example"},
		{name: "different local port", origin: "http://127.0.0.1:9999"},
		{name: "cross-site fetch metadata", fetch: "cross-site"},
		{name: "opaque origin", origin: "null"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8771/api/ui/settings", nil)
			req.Host = "127.0.0.1:8771"
			if tt.origin != "" {
				req.Header.Set("Origin", tt.origin)
			}
			if tt.fetch != "" {
				req.Header.Set("Sec-Fetch-Site", tt.fetch)
			}
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			if rec.Code != http.StatusForbidden {
				t.Fatalf("status=%d, want 403", rec.Code)
			}
		})
	}
}

func TestMethodOnlyRejectsUnsupportedMethods(t *testing.T) {
	called := false
	handler := MethodOnly(http.MethodPost, func(w http.ResponseWriter, r *http.Request) {
		called = true
		w.WriteHeader(http.StatusNoContent)
	})
	req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8771/api/ui/settings", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusMethodNotAllowed || rec.Header().Get("Allow") != http.MethodPost {
		t.Fatalf("status=%d Allow=%q", rec.Code, rec.Header().Get("Allow"))
	}
	if called {
		t.Fatal("handler ran for unsupported method")
	}
}

func TestLocalOnlyAllowsNonBrowserLoopbackClients(t *testing.T) {
	handler := LocalOnly(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8771/api/ui/status", nil)
	req.Host = "127.0.0.1:8771"
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("status=%d body=%q", rec.Code, rec.Body.String())
	}
}

func TestLocalOnlyProxyNavigation(t *testing.T) {
	handler := LocalOnly(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	tests := []struct {
		name, method, path, mode, dest, origin string
		want                                   int
	}{
		{"cross-site navigate dashboard", "GET", "/api/ui/server/proxy/", "navigate", "document", "", 403},
		{"cross-site navigate lights empty dest", "GET", "/api/ui/server/proxy/lights/", "navigate", "", "", 403},
		{"cross-site navigate head", "HEAD", "/api/ui/server/proxy/", "navigate", "document", "", 403},
		{"cross-site fetch blocked", "GET", "/api/ui/server/proxy/", "cors", "empty", "", 403},
		{"cross-site iframe blocked", "GET", "/api/ui/server/proxy/", "navigate", "iframe", "", 403},
		{"cross-site post blocked", "POST", "/api/ui/server/proxy/lights/", "navigate", "document", "", 403},
		{"cross-site navigate non-proxy blocked", "GET", "/api/ui/status", "navigate", "document", "", 403},
		{"cross-site navigate proxy-lookalike blocked", "GET", "/api/ui/server/proxyevil/", "navigate", "document", "", 403},
		{"evil origin still blocked", "GET", "/api/ui/server/proxy/", "navigate", "document", "http://attacker.example", 403},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(tt.method, "http://127.0.0.1:8771"+tt.path, nil)
			req.Host = "127.0.0.1:8771"
			req.Header.Set("Sec-Fetch-Site", "cross-site")
			req.Header.Set("Sec-Fetch-Mode", tt.mode)
			if tt.dest != "" {
				req.Header.Set("Sec-Fetch-Dest", tt.dest)
			}
			if tt.origin != "" {
				req.Header.Set("Origin", tt.origin)
			}
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			if rec.Code != tt.want {
				t.Fatalf("status=%d want %d body=%q", rec.Code, tt.want, rec.Body.String())
			}
		})
	}
	// Normal same-origin request still 204.
	req := httptest.NewRequest("GET", "http://127.0.0.1:8771/api/ui/server/proxy/", nil)
	req.Host = "127.0.0.1:8771"
	req.Header.Set("Sec-Fetch-Site", "same-origin")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("normal status=%d", rec.Code)
	}
}

func TestLocalOnlySameSiteHardening(t *testing.T) {
	handler := LocalOnly(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	tests := []struct {
		name, method, host, site, origin string
		want                             int
	}{
		{"same-origin GET", "GET", "127.0.0.1:8771", "same-origin", "http://127.0.0.1:8771", 204},
		{"same-origin POST", "POST", "127.0.0.1:8771", "same-origin", "http://127.0.0.1:8771", 204},
		{"same-site other loopback port", "GET", "127.0.0.1:8771", "same-site", "http://127.0.0.1:54321", 403},
		{"same-site GET no Origin", "GET", "127.0.0.1:8771", "same-site", "", 403},
		{"same-site POST no Origin", "POST", "127.0.0.1:8771", "same-site", "", 403},
		{"cross-site GET", "GET", "127.0.0.1:8771", "cross-site", "", 403},
		{"cross-site POST", "POST", "127.0.0.1:8771", "cross-site", "http://attacker.example", 403},
		{"invalid Origin", "POST", "127.0.0.1:8771", "same-origin", "http://user@127.0.0.1:8771/path?x=1#frag", 403},
		{"wrong port Origin", "POST", "127.0.0.1:8771", "", "http://127.0.0.1:9999", 403},
		{"https Origin wrong scheme", "POST", "127.0.0.1:8771", "", "https://127.0.0.1:8771", 403},
		{"wrong Host", "GET", "attacker.example", "same-origin", "", 403},
		{"missing metadata and Origin curl", "GET", "127.0.0.1:8771", "", "", 204},
		{"missing metadata POST curl", "POST", "127.0.0.1:8771", "", "", 204},
		{"direct navigation none", "GET", "127.0.0.1:8771", "none", "", 204},
		{"unknown fetch site", "GET", "127.0.0.1:8771", "banana", "", 403},
		{"localhost vs 127 origin mismatch", "POST", "127.0.0.1:8771", "same-site", "http://localhost:8771", 403},
		{"ipv6 same-origin", "GET", "[::1]:8771", "same-origin", "http://[::1]:8771", 204},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(tt.method, "http://127.0.0.1:8771/api/ui/status", nil)
			req.Host = tt.host
			if tt.site != "" {
				req.Header.Set("Sec-Fetch-Site", tt.site)
			}
			if tt.origin != "" {
				req.Header.Set("Origin", tt.origin)
			}
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			if rec.Code != tt.want {
				t.Fatalf("status=%d want %d body=%q", rec.Code, tt.want, rec.Body.String())
			}
		})
	}
}
