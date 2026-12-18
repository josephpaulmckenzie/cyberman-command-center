package apiclient

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"
)

func hostPortOf(t *testing.T, raw string) (string, int) {
	t.Helper()
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	port, _ := strconv.Atoi(u.Port())
	return u.Hostname(), port
}

func TestPinnedClientAcceptsMatchingCertRejectsOther(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+"tok" {
			w.WriteHeader(401)
			fmt.Fprint(w, `{"ok":false}`)
			return
		}
		fmt.Fprint(w, `{"ok":true}`)
	}))
	defer srv.Close()
	host, port := hostPortOf(t, srv.URL)
	sum := sha256.Sum256(srv.Certificate().Raw)
	fp := hex.EncodeToString(sum[:])

	good := NewPinned(host, port, "tok", fp)
	if _, err := good.Get("/api/status"); err != nil {
		t.Fatalf("pinned matching cert rejected: %v", err)
	}
	bad := NewPinned(host, port, "tok", strings.Repeat("00", 32))
	if _, err := bad.Get("/api/status"); err == nil ||
		!strings.Contains(err.Error(), "fingerprint") {
		t.Fatalf("wrong pin must be rejected, got %v", err)
	}
	// No plaintext fallback: pinned client against a plain HTTP
	// server must fail, not downgrade.
	plain := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"ok":true}`)
	}))
	defer plain.Close()
	ph, pp := hostPortOf(t, plain.URL)
	if _, err := NewPinned(ph, pp, "tok", fp).Get("/api/status"); err == nil {
		t.Fatal("pinned client must not fall back to plaintext")
	}
}

func TestClientDoesNotFollowRedirectsWithToken(t *testing.T) {
	var sawAuthOnTarget bool
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sawAuthOnTarget = r.Header.Get("Authorization") != ""
		fmt.Fprint(w, `{"ok":true}`)
	}))
	defer target.Close()
	redir := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL+"/api/status", http.StatusFound)
	}))
	defer redir.Close()
	c := NewBase(redir.URL, "secret", 5*time.Second, "")
	if _, err := c.Get("/api/status"); err == nil {
		t.Fatal("redirect response should surface as an error, not be followed")
	}
	if sawAuthOnTarget {
		t.Fatal("bearer token was forwarded to redirect target")
	}
}

func TestClientRejectsBadPath(t *testing.T) {
	c := New("127.0.0.1", 1, "tok")
	if _, err := c.Get("http://evil.example/x"); err == nil {
		t.Fatal("absolute URL path must be rejected")
	}
}

func TestPinnedTimeoutHonorsPinAndTimeout(t *testing.T) {
	slow := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(300 * time.Millisecond)
		fmt.Fprint(w, `{"ok":true}`)
	}))
	defer slow.Close()
	host, port := hostPortOf(t, slow.URL)
	sum := sha256.Sum256(slow.Certificate().Raw)
	fp := hex.EncodeToString(sum[:])

	if _, err := NewPinnedTimeout(host, port, "tok", fp, 5*time.Second).Get("/api/notify"); err != nil {
		t.Fatalf("correct pin + generous timeout failed: %v", err)
	}
	if _, err := NewPinnedTimeout(host, port, "tok", strings.Repeat("00", 32), 5*time.Second).Get("/api/notify"); err == nil {
		t.Fatal("wrong pin must fail")
	}
	start := time.Now()
	if _, err := NewPinnedTimeout(host, port, "tok", fp, 50*time.Millisecond).Get("/api/notify"); err == nil {
		t.Fatal("short timeout must fail against slow server")
	}
	if elapsed := time.Since(start); elapsed > 290*time.Millisecond {
		t.Fatalf("timeout not honored: took %v", elapsed)
	}
	if TransportSecurity(fp) != "https-pinned" || TransportSecurity("") != "http-legacy" {
		t.Fatal("TransportSecurity labels wrong")
	}
}
