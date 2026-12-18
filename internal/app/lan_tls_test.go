package app

import (
	"crypto/tls"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestLanTLSGeneratePersistReuseAndPerms(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "cfg")
	id1, err := loadOrCreateLanTLS(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !id1.rotated || len(id1.fingerprint) != 64 {
		t.Fatalf("first load should generate: rotated=%v fp=%q", id1.rotated, id1.fingerprint)
	}
	for _, name := range []string{lanCertFile, lanKeyFile} {
		info, err := os.Stat(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != 0o600 {
			t.Fatalf("%s mode %04o want 0600", name, info.Mode().Perm())
		}
	}
	if info, _ := os.Stat(dir); info.Mode().Perm() != 0o700 {
		t.Fatalf("dir mode %04o want 0700", info.Mode().Perm())
	}
	id2, err := loadOrCreateLanTLS(dir)
	if err != nil {
		t.Fatal(err)
	}
	if id2.rotated || id2.fingerprint != id1.fingerprint {
		t.Fatal("second load must reuse the persisted cert (stable pin)")
	}
	// Corrupt cert -> explicit rotation to a new fingerprint.
	if err := os.WriteFile(filepath.Join(dir, lanCertFile), []byte("junk"), 0o600); err != nil {
		t.Fatal(err)
	}
	id3, err := loadOrCreateLanTLS(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !id3.rotated || id3.fingerprint == id1.fingerprint {
		t.Fatal("corrupt cert must rotate to a new fingerprint")
	}
}

func serveLanTLS(t *testing.T) (addr, fingerprint string, cleanup func()) {
	t.Helper()
	s := lanTestServer(t)
	id, err := loadOrCreateLanTLS(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: s.lanMux(), TLSConfig: id.serverConfig(),
		ReadHeaderTimeout: 5 * time.Second}
	go func() { _ = srv.Serve(tls.NewListener(ln, id.serverConfig())) }()
	return ln.Addr().String(), id.fingerprint, func() { _ = srv.Close() }
}

func TestLanTLSAuthAndPinning(t *testing.T) {
	addr, fp, cleanup := serveLanTLS(t)
	defer cleanup()
	url := "https://" + addr + "/api/lan/maccamera/status"
	client := func(pin, token string) (int, error) {
		hc := &http.Client{Timeout: 5 * time.Second,
			Transport: &http.Transport{TLSClientConfig: pinnedClientConfig(pin)}}
		req, _ := http.NewRequest("GET", url, nil)
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		resp, err := hc.Do(req)
		if err != nil {
			return 0, err
		}
		defer resp.Body.Close()
		_, _ = io.Copy(io.Discard, resp.Body)
		return resp.StatusCode, nil
	}
	// Correct pin + token -> 200.
	if code, err := client(fp, "test-mac-token"); err != nil || code != 200 {
		t.Fatalf("pinned+token: code=%d err=%v", code, err)
	}
	// Correct pin, wrong/absent token -> 401 (auth still enforced).
	if code, err := client(fp, "wrong"); err != nil || code != 401 {
		t.Fatalf("pinned+wrong token: code=%d err=%v", code, err)
	}
	if code, err := client(fp, ""); err != nil || code != 401 {
		t.Fatalf("pinned+no token: code=%d err=%v", code, err)
	}
	// Wrong pin (different Command Center / MITM) -> TLS rejected
	// before any token is sent.
	if _, err := client(strings.Repeat("00", 32), "test-mac-token"); err == nil ||
		!strings.Contains(err.Error(), "fingerprint") {
		t.Fatalf("wrong pin must be rejected, got %v", err)
	}
	// Plaintext HTTP to the TLS port must not work (no fallback).
	plain := &http.Client{Timeout: 5 * time.Second}
	resp, err := plain.Get("http://" + addr + "/api/lan/maccamera/status")
	if err == nil {
		resp.Body.Close()
		if resp.StatusCode == 200 {
			t.Fatal("plaintext HTTP succeeded against TLS listener")
		}
	}
}
