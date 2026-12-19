package app

import (
	"cyberman-command-center/internal/camera"
	"cyberman-command-center/internal/config"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func lanTestServer(t *testing.T) *server {
	t.Helper()
	settings, err := config.Load(filepath.Join(t.TempDir(), "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	st := settings.Get()
	st.MacToken = "test-mac-token"
	if err := settings.Update(st); err != nil {
		t.Fatal(err)
	}
	return &server{settings: settings, macCam: camera.New()}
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
	auth := &lanAuth{clients: map[string]*lanClientState{}, now: func() time.Time { return now }}
	for i := 0; i < 9; i++ {
		if ok, locked := auth.check("192.168.1.10", "secret", "wrong"); ok || locked {
			t.Fatalf("attempt %d: ok=%v locked=%v", i, ok, locked)
		}
	}
	if _, locked := auth.check("192.168.1.10", "secret", "wrong"); !locked {
		t.Fatal("10th failure should lock")
	}
	// Even the right token is refused while locked.
	if ok, locked := auth.check("192.168.1.10", "secret", "secret"); ok || !locked {
		t.Fatal("locked endpoint must refuse correct token too")
	}
	now = now.Add(6 * time.Minute)
	if ok, _ := auth.check("192.168.1.10", "secret", "secret"); !ok {
		t.Fatal("after lockout expiry correct token should pass")
	}
}

func TestLanPreviewFrameAndExpiry(t *testing.T) {
	s := lanTestServer(t)
	s.macCam.LanPreviewTTL = 3 * time.Second
	// Avoid spawning ffmpeg/caffeinate in tests: preview reconcile
	// will try startCapture; no ffmpeg in VM is fine (error text),
	// but stub awake hooks anyway.
	s.macCam.AwakeStart = func() error { return nil }
	s.macCam.AwakeStop = func() error { return nil }
	mux := s.lanMux()
	auth := func(req *http.Request) *http.Request {
		req.Header.Set("Authorization", "Bearer test-mac-token")
		return req
	}
	// Preview/frame need auth.
	for _, tc := range []struct{ method, path string }{
		{"POST", "/api/lan/maccamera/preview"},
		{"GET", "/api/lan/maccamera/frame"},
	} {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(tc.method, tc.path,
			strings.NewReader(`{"on":true}`)))
		if rec.Code != 401 {
			t.Fatalf("%s %s no token: got %d want 401",
				tc.method, tc.path, rec.Code)
		}
	}
	// Start preview session.
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, auth(httptest.NewRequest(
		"POST", "/api/lan/maccamera/preview",
		strings.NewReader(`{"on":true}`))))
	if rec.Code != 200 || !s.macCam.Status()["lanPreview"].(bool) {
		t.Fatalf("preview start: %d %s", rec.Code, rec.Body)
	}
	// Frame route answers (no frame yet is ok:false, still 200).
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, auth(httptest.NewRequest(
		"GET", "/api/lan/maccamera/frame", nil)))
	if rec.Code != 200 {
		t.Fatalf("frame: got %d body %s", rec.Code, rec.Body)
	}
	// Auto-expire: no more frame fetches, session must end.
	deadline := time.Now().Add(8 * time.Second)
	for s.macCam.Status()["lanPreview"].(bool) {
		if time.Now().After(deadline) {
			t.Fatal("lan preview did not auto-expire")
		}
		time.Sleep(10 * time.Millisecond)
	}
	// Explicit stop works too.
	_ = s.macCam.SetLanPreview(true)
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, auth(httptest.NewRequest(
		"POST", "/api/lan/maccamera/preview",
		strings.NewReader(`{"on":false}`))))
	if rec.Code != 200 || s.macCam.Status()["lanPreview"].(bool) {
		t.Fatalf("preview stop: %d %s", rec.Code, rec.Body)
	}
}

func TestListenLanCameraBindsIPv4(t *testing.T) {
	listeners, err := listenLanCamera(0)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		for _, ln := range listeners {
			_ = ln.Close()
		}
	}()
	// First listener must be explicit IPv4 0.0.0.0 — regression:
	// Joseph's Mac showed IPv6-only *:8772 and his phone (IPv4)
	// was refused.
	addr, ok := listeners[0].Addr().(*net.TCPAddr)
	if !ok || addr.IP == nil || addr.IP.To4() == nil ||
		!addr.IP.IsUnspecified() {
		t.Fatalf("first listener addr = %v, want 0.0.0.0 IPv4",
			listeners[0].Addr())
	}
	// And it must accept an IPv4 connection.
	conn, err := net.Dial("tcp4",
		net.JoinHostPort("127.0.0.1",
			strconv.Itoa(addr.Port)))
	if err != nil {
		t.Fatalf("dial tcp4: %v", err)
	}
	_ = conn.Close()
}

// v1.8.7 LAN sensitivity: same Mac-token auth + lockout guard,
// POST only, strict validation, persists.
func TestLanMacCameraSensitivity(t *testing.T) {
	s := lanTestServer(t)
	mux := s.lanMux()
	path := "/api/lan/maccamera/sensitivity"
	body := func() *strings.Reader {
		return strings.NewReader(`{"sensitivity":"low"}`)
	}
	// No / wrong token -> 401, nothing changes.
	for _, tok := range []string{"", "Bearer wrong-token"} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest("POST", path, body())
		if tok != "" {
			req.Header.Set("Authorization", tok)
		}
		mux.ServeHTTP(rec, req)
		if rec.Code != 401 {
			t.Fatalf("token %q: got %d want 401", tok, rec.Code)
		}
	}
	if got := s.macCam.Status()["sensitivity"]; got != "medium" {
		t.Fatalf("unauthenticated POST changed sensitivity: %v", got)
	}
	auth := func(req *http.Request) *http.Request {
		req.Header.Set("Authorization", "Bearer test-mac-token")
		return req
	}
	// GET with token -> 405.
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, auth(httptest.NewRequest("GET", path, nil)))
	if rec.Code != 405 {
		t.Fatalf("GET: got %d want 405", rec.Code)
	}
	// Bogus value with token -> 400.
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, auth(httptest.NewRequest("POST", path,
		strings.NewReader(`{"sensitivity":"bogus"}`))))
	if rec.Code != 400 {
		t.Fatalf("bogus: got %d want 400 (%s)", rec.Code, rec.Body)
	}
	// Valid -> 200, live + persisted in settings.
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, auth(httptest.NewRequest("POST", path, body())))
	if rec.Code != 200 ||
		!strings.Contains(rec.Body.String(), `"sensitivity":"low"`) {
		t.Fatalf("valid: %d %s", rec.Code, rec.Body)
	}
	if got := s.macCam.Status()["sensitivity"]; got != "low" {
		t.Fatalf("live sensitivity = %v, want low", got)
	}
	if got := s.settings.Get().MacCameraSensitivity; got != "low" {
		t.Fatalf("persisted sensitivity = %q, want low", got)
	}
	// Status route exposes it for the Android highlight.
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, auth(httptest.NewRequest(
		"GET", "/api/lan/maccamera/status", nil)))
	if rec.Code != 200 ||
		!strings.Contains(rec.Body.String(), `"sensitivity":"low"`) {
		t.Fatalf("status: %d %s", rec.Code, rec.Body)
	}
}

func TestLanAuthPerClientIsolation(t *testing.T) {
	now := time.Now()
	auth := &lanAuth{clients: map[string]*lanClientState{}, now: func() time.Time { return now }}
	attacker, phone := "192.168.1.66", "192.168.1.80"
	for i := 0; i < 10; i++ {
		auth.check(attacker, "secret", "wrong")
	}
	if ok, locked := auth.check(attacker, "secret", "secret"); ok || !locked {
		t.Fatal("attacker should be locked out")
	}
	// The paired phone is unaffected by the attacker's lockout.
	if ok, locked := auth.check(phone, "secret", "secret"); !ok || locked {
		t.Fatal("legitimate client locked out by another device")
	}
	// Phone failures don't extend/reset attacker's lockout, and a
	// success clears only that client's failures.
	for i := 0; i < 9; i++ {
		auth.check(phone, "secret", "wrong")
	}
	if ok, _ := auth.check(phone, "secret", "secret"); !ok {
		t.Fatal("phone success after 9 failures should pass and reset")
	}
	for i := 0; i < 9; i++ {
		if _, locked := auth.check(phone, "secret", "wrong"); locked {
			t.Fatal("phone locked early: success did not clear failures")
		}
	}
	// Lockout expiry.
	now = now.Add(6 * time.Minute)
	if ok, locked := auth.check(attacker, "secret", "secret"); !ok || locked {
		t.Fatal("attacker lockout should expire after 5 minutes")
	}
}

func TestLanAuthBoundedAndPrunes(t *testing.T) {
	now := time.Now()
	auth := &lanAuth{clients: map[string]*lanClientState{}, now: func() time.Time { return now }}
	for i := 0; i < lanMaxClients+500; i++ {
		auth.check("10.0."+strconv.Itoa(i/256)+"."+strconv.Itoa(i%256), "secret", "wrong")
	}
	if len(auth.clients) > lanMaxClients {
		t.Fatalf("client map unbounded: %d entries", len(auth.clients))
	}
	now = now.Add(time.Hour)
	auth.check("192.168.1.80", "secret", "secret")
	if len(auth.clients) != 1 {
		t.Fatalf("stale entries not pruned: %d remain", len(auth.clients))
	}
}

func TestLanAuthConcurrent(t *testing.T) {
	auth := newLanAuth()
	done := make(chan struct{})
	for g := 0; g < 8; g++ {
		go func(g int) {
			defer func() { done <- struct{}{} }()
			client := "192.168.1." + strconv.Itoa(g)
			for i := 0; i < 50; i++ {
				auth.check(client, "secret", "wrong")
				auth.check(client, "secret", "secret")
			}
		}(g)
	}
	for g := 0; g < 8; g++ {
		<-done
	}
}

func TestClientKeyIgnoresForwardedHeaders(t *testing.T) {
	req := httptest.NewRequest("GET", "/api/lan/maccamera/status", nil)
	req.RemoteAddr = "192.168.1.66:54321"
	req.Header.Set("X-Forwarded-For", "192.168.1.80")
	req.Header.Set("X-Real-IP", "192.168.1.80")
	if got := clientKey(req); got != "192.168.1.66" {
		t.Fatalf("clientKey = %q, want TCP peer IP (headers must not spoof)", got)
	}
}
