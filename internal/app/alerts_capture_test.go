package app

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"cyberman-command-center/internal/camera"
	"cyberman-command-center/internal/config"
)

func TestAlertPairingLocalFiles(t *testing.T) {
	s, dir := alertsTestServer(t)
	base := time.Unix(1765000000, 0)
	writeAlert(t, dir, "mac-motion-paired.jpg", []byte("jpg"), base)
	writeAlert(t, dir, "mac-motion-paired.mp4",
		bytes.Repeat([]byte("v"), 100), base.Add(12*time.Second))
	writeAlert(t, dir, "mac-motion-thumbvid-thumb.jpg", []byte("th"),
		base.Add(time.Hour))
	writeAlert(t, dir, "mac-motion-thumbvid.mp4",
		bytes.Repeat([]byte("v"), 200), base.Add(time.Hour+12*time.Second))
	writeAlert(t, dir, "mac-motion-lone.jpg", []byte("lone"),
		base.Add(2*time.Hour))
	writeAlert(t, dir, "mac-motion-lonemp4.mp4",
		bytes.Repeat([]byte("v"), 300), base.Add(3*time.Hour))
	writeAlert(t, dir, "mac-motion-orphan-thumb.jpg", []byte("orphan"),
		base.Add(4*time.Hour))
	writeAlert(t, dir, "notes.txt", []byte("no"), base.Add(5*time.Hour))

	alerts := s.listLocalAlerts()
	if len(alerts) != 4 {
		t.Fatalf("want 4 paired alerts, got %+v", alerts)
	}
	byName := map[string]cameraAlert{}
	for _, a := range alerts {
		byName[a.Name] = a
		if a.Source != "mac" {
			t.Fatalf("source = %q", a.Source)
		}
	}
	paired := byName["mac-motion-paired.mp4"]
	if paired.Type != "video" ||
		paired.ThumbnailName != "mac-motion-paired.jpg" ||
		paired.Size != 100 || paired.DurationSec != 12 ||
		paired.TimeUnixMs != base.UnixMilli() {
		t.Fatalf("paired alert = %+v", paired)
	}
	tv := byName["mac-motion-thumbvid.mp4"]
	if tv.Type != "video" ||
		tv.ThumbnailName != "mac-motion-thumbvid-thumb.jpg" ||
		tv.Size != 200 || tv.DurationSec != 12 ||
		tv.TimeUnixMs != base.Add(time.Hour).UnixMilli() {
		t.Fatalf("thumb video alert = %+v", tv)
	}
	lone := byName["mac-motion-lone.jpg"]
	if lone.Type != "photo" || lone.ThumbnailName != "" ||
		lone.DurationSec != 0 {
		t.Fatalf("lone photo = %+v", lone)
	}
	lmp4 := byName["mac-motion-lonemp4.mp4"]
	if lmp4.Type != "video" || lmp4.ThumbnailName != "" ||
		lmp4.Size != 300 || lmp4.DurationSec != 12 {
		t.Fatalf("lone mp4 = %+v", lmp4)
	}
	if alerts[0].Name != "mac-motion-lonemp4.mp4" {
		t.Fatalf("newest first: %+v", alerts[0])
	}
	for _, ok := range []string{
		"mac-motion-x.mp4", "mac-motion-x-thumb.jpg", "a b (1).jpg",
	} {
		if !validAlertName(ok) {
			t.Fatalf("validAlertName(%q) should pass", ok)
		}
	}
	for _, bad := range []string{
		"../x.mp4", "x.mp4.exe", "x.mov", ".hidden.mp4", "a/b.mp4",
	} {
		if validAlertName(bad) {
			t.Fatalf("validAlertName(%q) should fail", bad)
		}
	}
}

// Phone alerts merge (source phone, validated, deduped against
// local + server thumbnail copies) and the phone proxy forwards
// auth + Range and honors download=1.
func TestPhoneAlertsMergeAndProxyRange(t *testing.T) {
	var gotAuth, gotRange, gotName string
	phoneMux := http.NewServeMux()
	phoneMux.HandleFunc("/api/camera/alerts", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer phone-tok" {
			w.WriteHeader(401)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "alerts": []any{
			map[string]any{"name": "cyberman-motion-1.mp4", "timeUnixMs": 1765014400000,
				"size": 500, "source": "phone", "type": "video",
				"thumbnailName": "cyberman-motion-1.jpg", "durationSec": 12},
			map[string]any{"name": "mac-motion-b.jpg", "timeUnixMs": 1765000000000,
				"size": 999, "source": "phone", "type": "photo"},
			map[string]any{"name": "../evil.jpg", "timeUnixMs": 1765018000000,
				"size": 1, "source": "phone", "type": "photo"},
			map[string]any{"name": "cyberman-motion-2-thumb.jpg",
				"timeUnixMs": 1765018000000, "size": 1,
				"source": "phone", "type": "photo"},
		}})
	})
	phoneMux.HandleFunc("/api/camera/alert", func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		gotRange = r.Header.Get("Range")
		gotName = r.URL.Query().Get("name")
		data := []byte("0123456789")
		if gotRange == "bytes=2-5" {
			w.Header().Set("Content-Range", "bytes 2-5/10")
			w.Header().Set("Content-Length", "4")
			w.WriteHeader(206)
			_, _ = w.Write(data[2:6])
			return
		}
		w.Header().Set("Content-Length", "10")
		_, _ = w.Write(data)
	})
	phone := httptest.NewServer(phoneMux)
	defer phone.Close()
	phost, pport := splitHostPort(t, phone.URL)

	// Fake CybermanServer: phone thumbnail copy (folds into the
	// phone video) + a server-only paired Mac clip.
	srvMux := http.NewServeMux()
	srvMux.HandleFunc("/api/files", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "files": []any{
			map[string]any{"name": "cyberman-motion-1.jpg", "size": 50, "modified": 1765014400},
			map[string]any{"name": "mac-motion-c.jpg", "size": 60, "modified": 1765010800},
			map[string]any{"name": "mac-motion-c.mp4", "size": 700, "modified": 1765010812},
		}})
	})
	srv := httptest.NewServer(srvMux)
	defer srv.Close()
	su, _ := url.Parse(srv.URL)
	sport, _ := strconv.Atoi(su.Port())

	s, dir := alertsTestServer(t)
	_ = s.settings.Update(config.Settings{PhoneHost: phost})
	_ = s.settings.Update(config.Settings{PhonePort: pport})
	_ = s.settings.Update(config.Settings{PhoneToken: "phone-tok"})
	_ = s.settings.Update(config.Settings{ServerHost: su.Hostname()})
	_ = s.settings.Update(config.Settings{ServerPort: sport})
	base := time.Unix(1765000000, 0)
	writeAlert(t, dir, "mac-motion-a.jpg", []byte("jpg"), base)
	writeAlert(t, dir, "mac-motion-a.mp4", bytes.Repeat([]byte("v"), 100),
		base.Add(12*time.Second))
	writeAlert(t, dir, "mac-motion-b.jpg", []byte("localb"), base.Add(-time.Hour))

	rec := httptest.NewRecorder()
	s.handleCameraAlerts(rec, httptest.NewRequest("GET", "/api/camera/alerts", nil))
	out := decodeAlerts(t, rec)
	if out["phoneOnline"] != true || out["serverOnline"] != true {
		t.Fatalf("phone/server should be online: %v", out)
	}
	names := alertNames(t, out)
	want := []string{"cyberman-motion-1.mp4", "mac-motion-c.mp4",
		"mac-motion-a.mp4", "mac-motion-b.jpg"}
	if fmt.Sprint(names) != fmt.Sprint(want) {
		t.Fatalf("merged names = %v want %v", names, want)
	}
	alerts := out["alerts"].([]any)
	first := alerts[0].(map[string]any)
	if first["source"] != "phone" || first["type"] != "video" ||
		first["thumbnailName"] != "cyberman-motion-1.jpg" ||
		first["durationSec"].(float64) != 12 {
		t.Fatalf("phone video alert = %v", first)
	}
	if alerts[1].(map[string]any)["source"] != "server" ||
		alerts[1].(map[string]any)["type"] != "video" {
		t.Fatalf("server video alert = %v", alerts[1])
	}
	dup := alerts[3].(map[string]any)
	if dup["source"] != "mac" || dup["size"].(float64) != 6 {
		t.Fatalf("local copy must win dedupe: %v", dup)
	}

	// Proxy: Range forwarded, 206 + Content-Range passed through.
	rec = httptest.NewRecorder()
	req := httptest.NewRequest("GET",
		"/api/camera/alert/phone?name=cyberman-motion-1.mp4", nil)
	req.Header.Set("Range", "bytes=2-5")
	s.handleCameraAlertPhone(rec, req)
	if rec.Code != 206 || rec.Body.String() != "2345" ||
		rec.Header().Get("Content-Range") != "bytes 2-5/10" ||
		rec.Header().Get("Content-Type") != "video/mp4" ||
		!strings.Contains(rec.Header().Get("Content-Disposition"), "inline") {
		t.Fatalf("phone range proxy: %d %q %v", rec.Code, rec.Body.String(), rec.Header())
	}
	if gotAuth != "Bearer phone-tok" || gotRange != "bytes=2-5" ||
		gotName != "cyberman-motion-1.mp4" {
		t.Fatalf("upstream saw auth=%q range=%q name=%q", gotAuth, gotRange, gotName)
	}
	// download=1 -> attachment, full body.
	rec = httptest.NewRecorder()
	s.handleCameraAlertPhone(rec, httptest.NewRequest("GET",
		"/api/camera/alert/phone?download=1&name=cyberman-motion-1.mp4", nil))
	if rec.Code != 200 || rec.Body.String() != "0123456789" ||
		!strings.Contains(rec.Header().Get("Content-Disposition"), "attachment") {
		t.Fatalf("phone download proxy: %d %q %q", rec.Code,
			rec.Body.String(), rec.Header().Get("Content-Disposition"))
	}
	// Bad name never reaches the phone.
	rec = httptest.NewRecorder()
	s.handleCameraAlertPhone(rec, httptest.NewRequest("GET",
		"/api/camera/alert/phone?name="+url.QueryEscape("../evil.mp4"), nil))
	if rec.Code != 400 {
		t.Fatalf("bad phone alert name: got %d want 400", rec.Code)
	}
}

// Phone unreachable: quietly omitted, local alerts still list.
func TestPhoneAlertsUnreachableOmitted(t *testing.T) {
	s, dir := alertsTestServer(t)
	_ = s.settings.Update(config.Settings{PhoneHost: "127.0.0.1"})
	_ = s.settings.Update(config.Settings{PhonePort: 1})
	_ = s.settings.Update(config.Settings{PhoneToken: "phone-tok"})
	writeAlert(t, dir, "mac-motion-a.jpg", []byte("jpg"),
		time.Unix(1765000000, 0))
	rec := httptest.NewRecorder()
	s.handleCameraAlerts(rec, httptest.NewRequest("GET", "/api/camera/alerts", nil))
	out := decodeAlerts(t, rec)
	if out["ok"] != true || out["phoneOnline"] != false ||
		out["serverOnline"] != false {
		t.Fatalf("offline phone/server must be quiet: %v", out)
	}
	if names := alertNames(t, out); len(names) != 1 ||
		names[0] != "mac-motion-a.jpg" {
		t.Fatalf("local alerts must still list: %v", names)
	}
}

// Local ServeContent Range + server proxy Range passthrough.
func TestLocalAndServerAlertRangeServing(t *testing.T) {
	s, dir := alertsTestServer(t)
	writeAlert(t, dir, "mac-motion-v.mp4", []byte("0123456789"), time.Now())
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET",
		"/api/camera/alert/local?name=mac-motion-v.mp4", nil)
	req.Header.Set("Range", "bytes=2-5")
	s.handleCameraAlertLocal(rec, req)
	if rec.Code != 206 || rec.Body.String() != "2345" ||
		rec.Header().Get("Content-Range") != "bytes 2-5/10" ||
		rec.Header().Get("Content-Type") != "video/mp4" {
		t.Fatalf("local range: %d %q %v", rec.Code, rec.Body.String(), rec.Header())
	}
	rec = httptest.NewRecorder()
	s.handleCameraAlertLocal(rec, httptest.NewRequest("GET",
		"/api/camera/alert/local?download=1&name=mac-motion-v.mp4", nil))
	if rec.Code != 200 ||
		!strings.Contains(rec.Header().Get("Content-Disposition"), "attachment") {
		t.Fatalf("local download: %d %q", rec.Code,
			rec.Header().Get("Content-Disposition"))
	}
	// Oversize mp4 refused at the 25MB video cap.
	big := filepath.Join(dir, "mac-motion-big.mp4")
	f, err := os.Create(big)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate(alertVideoCap + 1); err != nil {
		t.Fatal(err)
	}
	_ = f.Close()
	rec = httptest.NewRecorder()
	s.handleCameraAlertLocal(rec, httptest.NewRequest("GET",
		"/api/camera/alert/local?name=mac-motion-big.mp4", nil))
	if rec.Code != 413 {
		t.Fatalf("oversize mp4: got %d want 413", rec.Code)
	}

	var gotRange string
	mux := http.NewServeMux()
	mux.HandleFunc("/files/", func(w http.ResponseWriter, r *http.Request) {
		gotRange = r.Header.Get("Range")
		w.Header().Set("Content-Range", "bytes 0-3/10")
		w.Header().Set("Content-Length", "4")
		w.WriteHeader(206)
		_, _ = w.Write([]byte("0123"))
	})
	ts := httptest.NewServer(mux)
	defer ts.Close()
	u, _ := url.Parse(ts.URL)
	port, _ := strconv.Atoi(u.Port())
	_ = s.settings.Update(config.Settings{ServerHost: u.Hostname()})
	_ = s.settings.Update(config.Settings{ServerPort: port})
	rec = httptest.NewRecorder()
	req = httptest.NewRequest("GET",
		"/api/camera/alert/server?name=mac-motion-v.mp4", nil)
	req.Header.Set("Range", "bytes=0-3")
	s.handleCameraAlertServer(rec, req)
	if rec.Code != 206 || rec.Body.String() != "0123" ||
		rec.Header().Get("Content-Range") != "bytes 0-3/10" ||
		gotRange != "bytes=0-3" {
		t.Fatalf("server range proxy: %d %q range=%q", rec.Code,
			rec.Body.String(), gotRange)
	}
}

func TestClipRetention(t *testing.T) {
	dir := t.TempDir()
	base := time.Unix(1765000000, 0)
	for i := 0; i < 55; i++ {
		stem := fmt.Sprintf("mac-motion-%02d", i)
		mod := base.Add(time.Duration(i) * time.Minute)
		writeAlert(t, dir, stem+".mp4", []byte("v"), mod)
		writeAlert(t, dir, stem+"-thumb.jpg", []byte("t"), mod)
		writeAlert(t, dir, stem+".jpg", []byte("p"), mod)
	}
	writeAlert(t, dir, "other.mp4", []byte("keep"), base)
	deleted, err := camera.RetainClips(dir, camera.ClipRetention)
	if err != nil || deleted != 5 {
		t.Fatalf("retainClips deleted=%d err=%v, want 5", deleted, err)
	}
	for i := 0; i < 5; i++ {
		stem := fmt.Sprintf("mac-motion-%02d", i)
		if _, err := os.Stat(filepath.Join(dir, stem+".mp4")); !os.IsNotExist(err) {
			t.Fatalf("old clip %s.mp4 should be deleted", stem)
		}
		if _, err := os.Stat(filepath.Join(dir, stem+"-thumb.jpg")); !os.IsNotExist(err) {
			t.Fatalf("old thumb %s should be deleted", stem)
		}
		if _, err := os.Stat(filepath.Join(dir, stem+".jpg")); err != nil {
			t.Fatalf("paired photo %s.jpg must never be deleted", stem)
		}
	}
	for _, keep := range []string{"mac-motion-54.mp4", "mac-motion-05.mp4", "other.mp4"} {
		if _, err := os.Stat(filepath.Join(dir, keep)); err != nil {
			t.Fatalf("%s should be kept: %v", keep, err)
		}
	}
}

// LAN: video alerts list with type/thumbnail/duration, mp4 as
// videoBase64, jpg/thumb as imageBase64; capture-mode route is
// Mac-token guarded, strict, persisted, reflected in status.
func TestLanVideoAlertsAndCaptureMode(t *testing.T) {
	s, dir := alertsTestServer(t)
	base := time.Unix(1765000000, 0)
	writeAlert(t, dir, "mac-motion-v.jpg", []byte("\xff\xd8thumb"), base)
	writeAlert(t, dir, "mac-motion-v.mp4", []byte("mp4bytes"),
		base.Add(12*time.Second))
	writeAlert(t, dir, "mac-motion-p.jpg", []byte("\xff\xd8photo"),
		base.Add(time.Hour))
	mux := s.lanMux()
	auth := func(req *http.Request) *http.Request {
		req.Header.Set("Authorization", "Bearer test-mac-token")
		return req
	}

	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, auth(httptest.NewRequest("GET",
		"/api/lan/camera/alerts", nil)))
	out := decodeAlerts(t, rec)
	alerts := out["alerts"].([]any)
	if len(alerts) != 2 {
		t.Fatalf("LAN alerts = %v", alerts)
	}
	vid := alerts[1].(map[string]any)
	if vid["name"] != "mac-motion-v.mp4" || vid["type"] != "video" ||
		vid["thumbnailName"] != "mac-motion-v.jpg" ||
		vid["durationSec"].(float64) != 12 || vid["source"] != "mac" {
		t.Fatalf("LAN video alert = %v", vid)
	}

	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, auth(httptest.NewRequest("GET",
		"/api/lan/camera/alert?name=mac-motion-v.mp4", nil)))
	out = decodeAlerts(t, rec)
	decoded, err := base64.StdEncoding.DecodeString(
		out["videoBase64"].(string))
	if out["ok"] != true || out["type"] != "video" ||
		err != nil || string(decoded) != "mp4bytes" {
		t.Fatalf("LAN video base64: %v decoded=%q err=%v", out, decoded, err)
	}
	if _, has := out["imageBase64"]; has {
		t.Fatalf("mp4 must not carry imageBase64: %v", out)
	}
	// Thumbnail + photo still imageBase64.
	for _, name := range []string{"mac-motion-v.jpg", "mac-motion-p.jpg"} {
		rec = httptest.NewRecorder()
		mux.ServeHTTP(rec, auth(httptest.NewRequest("GET",
			"/api/lan/camera/alert?name="+name, nil)))
		out = decodeAlerts(t, rec)
		if out["imageBase64"] == nil || out["imageBase64"] == "" {
			t.Fatalf("LAN image %s: %v", name, out)
		}
	}

	// Capture-mode: auth, validation, persist, status.
	path := "/api/lan/maccamera/capture-mode"
	for _, tok := range []string{"", "Bearer wrong-token"} {
		rec = httptest.NewRecorder()
		req := httptest.NewRequest("POST", path,
			strings.NewReader(`{"captureMode":"video"}`))
		if tok != "" {
			req.Header.Set("Authorization", tok)
		}
		mux.ServeHTTP(rec, req)
		if rec.Code != 401 {
			t.Fatalf("token %q: got %d want 401", tok, rec.Code)
		}
	}
	if got := s.macCam.Status()["captureMode"]; got != "photo_video" {
		t.Fatalf("unauthenticated POST changed mode: %v", got)
	}
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, auth(httptest.NewRequest("GET", path, nil)))
	if rec.Code != 405 {
		t.Fatalf("GET: got %d want 405", rec.Code)
	}
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, auth(httptest.NewRequest("POST", path,
		strings.NewReader(`{"captureMode":"bogus"}`))))
	if rec.Code != 400 {
		t.Fatalf("bogus: got %d want 400 (%s)", rec.Code, rec.Body)
	}
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, auth(httptest.NewRequest("POST", path,
		strings.NewReader(`{"captureMode":"photo"}`))))
	if rec.Code != 200 ||
		!strings.Contains(rec.Body.String(), `"captureMode":"photo"`) {
		t.Fatalf("valid: %d %s", rec.Code, rec.Body)
	}
	if got := s.settings.Get().MacCameraCaptureMode; got != "photo" {
		t.Fatalf("persisted capture mode = %q", got)
	}
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, auth(httptest.NewRequest("GET",
		"/api/lan/maccamera/status", nil)))
	body := rec.Body.String()
	for _, want := range []string{
		`"captureMode":"photo"`, `"recording":false`, `"lastVideoNote":""`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("LAN status missing %q: %s", want, body)
		}
	}
}

// v1.8.8 UI: Capture segmented rows in both cards, video tiles
// with badge/thumbnail, lightbox <video> with mixed Prev/Next.
