package main

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func lanTestServer(t *testing.T) *server {
	t.Helper()
	settings, err := loadSettings(filepath.Join(t.TempDir(), "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	st := settings.get()
	st.MacToken = "test-mac-token"
	if err := settings.update(st); err != nil {
		t.Fatal(err)
	}
	return &server{settings: settings, macCam: newMacCamera()}
}

func TestLanCameraAuth(t *testing.T) {
	s := lanTestServer(t)
	mux := s.lanMux()

	// No token -> 401.
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(
		"GET", "/api/lan/maccamera/status", nil))
	if rec.Code != 401 {
		t.Fatalf("no token: got %d want 401", rec.Code)
	}

	// Wrong token -> 401.
	rec = httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/api/lan/maccamera/status", nil)
	req.Header.Set("Authorization", "Bearer wrong")
	mux.ServeHTTP(rec, req)
	if rec.Code != 401 {
		t.Fatalf("wrong token: got %d want 401", rec.Code)
	}

	// Right token -> 200 with macCamera status.
	rec = httptest.NewRecorder()
	req = httptest.NewRequest("GET", "/api/lan/maccamera/status", nil)
	req.Header.Set("Authorization", "Bearer test-mac-token")
	mux.ServeHTTP(rec, req)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "macCamera") {
		t.Fatalf("right token: got %d body %s", rec.Code, rec.Body)
	}

	// Nothing else exists on the LAN mux.
	for _, path := range []string{"/", "/api/ui/status",
		"/api/ui/settings", "/api/shell"} {
		rec = httptest.NewRecorder()
		req = httptest.NewRequest("GET", path, nil)
		req.Header.Set("Authorization", "Bearer test-mac-token")
		mux.ServeHTTP(rec, req)
		if rec.Code != 404 {
			t.Fatalf("%s: got %d want 404", path, rec.Code)
		}
	}

	// Arm is POST-only.
	rec = httptest.NewRecorder()
	req = httptest.NewRequest("GET", "/api/lan/maccamera/arm", nil)
	req.Header.Set("Authorization", "Bearer test-mac-token")
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("arm GET: got %d want 405", rec.Code)
	}
}

func TestLanAuthLockout(t *testing.T) {
	now := time.Now()
	auth := &lanAuth{now: func() time.Time { return now }}
	for i := 0; i < 9; i++ {
		if ok, locked := auth.check("secret", "wrong"); ok || locked {
			t.Fatalf("attempt %d: ok=%v locked=%v", i, ok, locked)
		}
	}
	if _, locked := auth.check("secret", "wrong"); !locked {
		t.Fatal("10th failure should lock")
	}
	// Even the right token is refused while locked.
	if ok, locked := auth.check("secret", "secret"); ok || !locked {
		t.Fatal("locked endpoint must refuse correct token too")
	}
	now = now.Add(6 * time.Minute)
	if ok, _ := auth.check("secret", "secret"); !ok {
		t.Fatal("after lockout expiry correct token should pass")
	}
}
