package app

import (
	"cyberman-command-center/internal/config"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func postAlertDelete(t *testing.T, s *server, body string) (*httptest.ResponseRecorder, map[string]any) {
	t.Helper()
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/api/camera/alert/delete", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	s.handleCameraAlertDelete(rec, req)
	var out map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("bad JSON %q: %v", rec.Body.String(), err)
	}
	return rec, out
}

func TestAlertDeleteLocalPair(t *testing.T) {
	s, dir := alertsTestServer(t)
	base := time.Unix(1765000000, 0)
	writeAlert(t, dir, "mac-motion-a.mp4", []byte("video"), base)
	writeAlert(t, dir, "mac-motion-a.jpg", []byte("jpg"), base)
	writeAlert(t, dir, "mac-motion-keep.jpg", []byte("keep"), base)

	rec, out := postAlertDelete(t, s,
		`{"source":"mac","name":"mac-motion-a.mp4","thumbnailName":"mac-motion-a.jpg"}`)
	if rec.Code != 200 || out["ok"] != true {
		t.Fatalf("delete pair: %d %v", rec.Code, out)
	}
	for _, name := range []string{"mac-motion-a.mp4", "mac-motion-a.jpg"} {
		if _, err := os.Stat(filepath.Join(dir, name)); !os.IsNotExist(err) {
			t.Fatalf("%s should be deleted, stat err=%v", name, err)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "mac-motion-keep.jpg")); err != nil {
		t.Fatalf("unrelated alert must survive: %v", err)
	}
}

func TestAlertDeleteLocalMissingThumbToleratedMissingMain404(t *testing.T) {
	s, dir := alertsTestServer(t)
	writeAlert(t, dir, "mac-motion-a.mp4", []byte("video"), time.Unix(1765000000, 0))
	rec, out := postAlertDelete(t, s,
		`{"source":"mac","name":"mac-motion-a.mp4","thumbnailName":"mac-motion-a-thumb.jpg"}`)
	if rec.Code != 200 || out["ok"] != true {
		t.Fatalf("missing thumb tolerated: %d %v", rec.Code, out)
	}
	rec, out = postAlertDelete(t, s, `{"source":"mac","name":"mac-motion-gone.jpg"}`)
	if rec.Code != 404 || out["ok"] != false {
		t.Fatalf("missing main must 404: %d %v", rec.Code, out)
	}
}

func TestAlertDeleteValidation(t *testing.T) {
	s, dir := alertsTestServer(t)
	writeAlert(t, dir, "mac-motion-a.jpg", []byte("jpg"), time.Unix(1765000000, 0))
	cases := []string{
		`{"source":"mac","name":"../evil.jpg"}`,
		`{"source":"mac","name":"mac-motion-a.txt"}`,
		`{"source":"mac","name":"mac-motion-a-thumb.jpg"}`,
		`{"source":"elsewhere","name":"mac-motion-a.jpg"}`,
		`{"source":"mac","name":"mac-motion-a.mp4","thumbnailName":"other.jpg"}`,
		`{"source":"mac","name":"mac-motion-a.mp4","thumbnailName":"../evil.jpg"}`,
		`{"source":"mac","name":"mac-motion-a.jpg","extra":1}`,
	}
	for _, body := range cases {
		rec, out := postAlertDelete(t, s, body)
		if rec.Code != 400 || out["ok"] != false {
			t.Fatalf("body %s: got %d %v, want 400", body, rec.Code, out)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "mac-motion-a.jpg")); err != nil {
		t.Fatalf("rejected deletes must not remove files: %v", err)
	}
	// GET is refused.
	rec := httptest.NewRecorder()
	s.handleCameraAlertDelete(rec, httptest.NewRequest("GET", "/api/camera/alert/delete", nil))
	if rec.Code != 405 {
		t.Fatalf("GET delete: got %d want 405", rec.Code)
	}
}

func TestAlertDeleteLocalSymlinkRefused(t *testing.T) {
	s, dir := alertsTestServer(t)
	outside := filepath.Join(t.TempDir(), "outside.jpg")
	if err := os.WriteFile(outside, []byte("secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(dir, "mac-motion-link.jpg")); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	rec, _ := postAlertDelete(t, s, `{"source":"mac","name":"mac-motion-link.jpg"}`)
	if rec.Code == 200 {
		t.Fatalf("symlink delete must be refused, got 200")
	}
	if _, err := os.Stat(outside); err != nil {
		t.Fatalf("symlink target must survive: %v", err)
	}
}

func TestAlertDeletePhoneRoutesWithToken(t *testing.T) {
	var gotMethod, gotPath, gotAuth string
	phone := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod, gotPath, gotAuth = r.Method, r.URL.Path, r.Header.Get("Authorization")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"ok":      true,
			"deleted": []string{"cyberman-motion-1.mp4", "cyberman-motion-1.jpg"},
		})
	}))
	defer phone.Close()
	phost, pport := splitHostPort(t, phone.URL)
	s, _ := alertsTestServer(t)
	_ = s.settings.Update(config.Settings{PhoneHost: phost})
	_ = s.settings.Update(config.Settings{PhonePort: pport})
	_ = s.settings.Update(config.Settings{PhoneToken: "phone-tok"})

	rec, out := postAlertDelete(t, s,
		`{"source":"phone","name":"cyberman-motion-1.mp4","thumbnailName":"cyberman-motion-1.jpg"}`)
	if rec.Code != 200 || out["ok"] != true {
		t.Fatalf("phone delete: %d %v", rec.Code, out)
	}
	if gotMethod != http.MethodDelete ||
		gotPath != "/api/camera/alerts/cyberman-motion-1.mp4" ||
		gotAuth != "Bearer phone-tok" {
		t.Fatalf("phone upstream: %s %s auth=%q", gotMethod, gotPath, gotAuth)
	}
}

func TestAlertDeleteServerRoutesPairWithToken(t *testing.T) {
	var got []string
	var gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = append(got, r.Method+" "+r.URL.Path)
		gotAuth = r.Header.Get("Authorization")
		if strings.HasSuffix(r.URL.Path, "-thumb.jpg") {
			w.WriteHeader(404)
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "not found"})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true})
	}))
	defer srv.Close()
	su, _ := url.Parse(srv.URL)
	sport, _ := strconv.Atoi(su.Port())
	s, _ := alertsTestServer(t)
	_ = s.settings.Update(config.Settings{ServerHost: su.Hostname()})
	_ = s.settings.Update(config.Settings{ServerPort: sport})
	_ = s.settings.Update(config.Settings{ServerToken: "server-tok"})

	// Main deleted, thumbnail already gone (404) -> still ok.
	rec, out := postAlertDelete(t, s,
		`{"source":"server","name":"mac-motion-c.mp4","thumbnailName":"mac-motion-c-thumb.jpg"}`)
	if rec.Code != 200 || out["ok"] != true {
		t.Fatalf("server delete: %d %v", rec.Code, out)
	}
	want := []string{
		"DELETE /api/files/mac-motion-c.mp4",
		"DELETE /api/files/mac-motion-c-thumb.jpg",
	}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("server upstream = %v want %v", got, want)
	}
	if gotAuth != "Bearer server-tok" {
		t.Fatalf("server auth = %q", gotAuth)
	}
}

func TestAlertDeleteServerTokenRejected(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(401)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "unauthorized"})
	}))
	defer srv.Close()
	su, _ := url.Parse(srv.URL)
	sport, _ := strconv.Atoi(su.Port())
	s, _ := alertsTestServer(t)
	_ = s.settings.Update(config.Settings{ServerHost: su.Hostname()})
	_ = s.settings.Update(config.Settings{ServerPort: sport})
	_ = s.settings.Update(config.Settings{ServerToken: "wrong"})

	rec, out := postAlertDelete(t, s, `{"source":"server","name":"mac-motion-c.jpg"}`)
	if rec.Code != 502 || out["ok"] != false ||
		!strings.Contains(out["error"].(string), "token") {
		t.Fatalf("server 401 must map to friendly 502: %d %v", rec.Code, out)
	}
}

func TestLanAlertDeleteLocalPairAndForcedSource(t *testing.T) {
	s, dir := alertsTestServer(t)
	base := time.Unix(1765000000, 0)
	writeAlert(t, dir, "mac-motion-a.mp4", []byte("video"), base)
	writeAlert(t, dir, "mac-motion-a.jpg", []byte("jpg"), base)
	writeAlert(t, dir, "mac-motion-keep.jpg", []byte("keep"), base)
	rec := httptest.NewRecorder()
	// Source in body must be ignored/forced to mac-local.
	req := httptest.NewRequest("POST", "/api/lan/camera/alert/delete",
		strings.NewReader(`{"source":"server","name":"mac-motion-a.mp4"}`))
	s.handleLanCameraAlertDelete(rec, req)
	if rec.Code != 200 {
		t.Fatalf("lan delete: %d %s", rec.Code, rec.Body.String())
	}
	for _, name := range []string{"mac-motion-a.mp4", "mac-motion-a.jpg"} {
		if _, err := os.Stat(filepath.Join(dir, name)); !os.IsNotExist(err) {
			t.Fatalf("%s should be deleted", name)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "mac-motion-keep.jpg")); err != nil {
		t.Fatalf("unrelated must survive: %v", err)
	}
	// Traversal refused, GET refused.
	rec = httptest.NewRecorder()
	s.handleLanCameraAlertDelete(rec, httptest.NewRequest("POST",
		"/api/lan/camera/alert/delete",
		strings.NewReader(`{"name":"../evil.jpg"}`)))
	if rec.Code != 400 {
		t.Fatalf("traversal: %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	s.handleLanCameraAlertDelete(rec, httptest.NewRequest("GET",
		"/api/lan/camera/alert/delete", nil))
	if rec.Code != 405 {
		t.Fatalf("GET: %d", rec.Code)
	}
}
