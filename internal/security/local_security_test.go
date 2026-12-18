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
