package app

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"cyberman-command-center/internal/camera"
	"cyberman-command-center/internal/config"
)

func tlsHostPortFP(t *testing.T, srv *httptest.Server) (string, int, string) {
	t.Helper()
	rest := strings.TrimPrefix(srv.URL, "https://")
	host, port := splitHostPort(t, "http://"+rest)
	sum := sha256.Sum256(srv.Certificate().Raw)
	return host, port, hex.EncodeToString(sum[:])
}

func storeWith(t *testing.T, in config.Settings) *config.Store {
	t.Helper()
	store, err := config.Load(filepath.Join(t.TempDir(), "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Update(in); err != nil {
		t.Fatal(err)
	}
	return store
}

// Regression: notifyPhone must honor PhoneTLSFingerprint (it used
// to bypass pinning via a plain-HTTP timeout client, sending the
// phone token + alert contents in plaintext).
func TestNotifyPhoneUsesPinnedTLS(t *testing.T) {
	var gotAuth string
	phone := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer phone.Close()
	host, port, fp := tlsHostPortFP(t, phone)

	good := &server{settings: storeWith(t, config.Settings{
		PhoneHost: host, PhonePort: port, PhoneToken: "tok", PhoneTLSFingerprint: fp,
	})}
	if err := good.notifyPhone("Motion", []byte{0xFF, 0xD8}); err != nil {
		t.Fatalf("notify with correct fingerprint failed: %v", err)
	}
	if gotAuth != "Bearer "+"tok" {
		t.Fatalf("auth header = %q", gotAuth)
	}

	bad := &server{settings: storeWith(t, config.Settings{
		PhoneHost: host, PhonePort: port, PhoneToken: "tok",
		PhoneTLSFingerprint: strings.Repeat("00", 32),
	})}
	if err := bad.notifyPhone("Motion", nil); err == nil {
		t.Fatal("notify with wrong fingerprint must fail closed")
	}

	// Pinned client against a plaintext server must not downgrade.
	plain := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer plain.Close()
	ph, pp := splitHostPort(t, plain.URL)
	downgrade := &server{settings: storeWith(t, config.Settings{
		PhoneHost: ph, PhonePort: pp, PhoneToken: "tok", PhoneTLSFingerprint: fp,
	})}
	if err := downgrade.notifyPhone("Motion", nil); err == nil {
		t.Fatal("pinned notify must never fall back to HTTP")
	}
}

// uploadToServer: configured ServerTLSFingerprint means pinned
// HTTPS; wrong pin fails; empty keeps legacy HTTP compatibility.
func TestUploadToServerPinnedTLS(t *testing.T) {
	var gotPath string
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		w.WriteHeader(200)
	}))
	defer srv.Close()
	host, port, fp := tlsHostPortFP(t, srv)

	good := &server{settings: storeWith(t, config.Settings{
		ServerHost: host, ServerPort: port, ServerTLSFingerprint: fp,
	})}
	if err := good.uploadToServer("snap.jpg", []byte("jpeg")); err != nil {
		t.Fatalf("pinned upload failed: %v", err)
	}
	if gotPath != "/files/upload" {
		t.Fatalf("upload path = %q", gotPath)
	}

	bad := &server{settings: storeWith(t, config.Settings{
		ServerHost: host, ServerPort: port, ServerTLSFingerprint: strings.Repeat("11", 32),
	})}
	if err := bad.uploadToServer("snap.jpg", []byte("jpeg")); err == nil {
		t.Fatal("upload with wrong fingerprint must fail closed")
	}
}

// Transport security state is visible in status diagnostics and
// never carries tokens.
func TestStatusTransportSecurity(t *testing.T) {
	s := &server{settings: storeWith(t, config.Settings{
		PhoneToken: "secret-token", PhoneTLSFingerprint: strings.Repeat("ab", 32),
	}), macCam: camera.New()}
	rec := httptest.NewRecorder()
	s.handleStatus(rec, httptest.NewRequest("GET", "/api/ui/status", nil))
	body := rec.Body.String()
	if strings.Contains(body, "secret-token") {
		t.Fatal("status leaks token")
	}
	var out struct {
		TransportSecurity map[string]string `json:"transportSecurity"`
	}
	if err := json.Unmarshal([]byte(body), &out); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"phone": "https-pinned", "mac": "http-legacy", "server": "http-legacy", "lanCamera": "https-pinned"}
	for k, v := range want {
		if out.TransportSecurity[k] != v {
			t.Fatalf("transportSecurity[%s] = %q, want %q (all: %v)", k, out.TransportSecurity[k], v, out.TransportSecurity)
		}
	}
}
