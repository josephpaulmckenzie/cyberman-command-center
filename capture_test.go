package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// v1.8.8 capture mode: strict parse, photo_video default,
// endpoint validation, persistence across reload, settings-form
// updates cannot wipe it.
func TestCaptureModeParsePersistEndpoint(t *testing.T) {
	for raw, want := range map[string]string{
		"photo": "photo", "photo_video": "photo_video",
		" Video ": "video", "PHOTO_VIDEO": "photo_video",
	} {
		if got, ok := parseCaptureMode(raw); !ok || got != want {
			t.Fatalf("parseCaptureMode(%q) = %q,%v", raw, got, ok)
		}
	}
	for _, raw := range []string{"", "bogus", "photo+video", "both", "2"} {
		if _, ok := parseCaptureMode(raw); ok {
			t.Fatalf("parseCaptureMode(%q) should fail", raw)
		}
	}
	if captureModeLabel("photo") != "Photo" ||
		captureModeLabel("photo_video") != "Photo+Video" ||
		captureModeLabel("video") != "Video" {
		t.Fatal("capture labels wrong")
	}
	if !phonePathAllowed("/api/camera/capture-mode") {
		t.Fatal("phone capture-mode path must be allowlisted")
	}

	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	settings, err := loadSettings(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := settings.get().MacCameraCaptureMode; got != "photo_video" {
		t.Fatalf("default capture mode = %q, want photo_video", got)
	}
	if err := settings.update(Settings{
		MacToken: "sekret", MacCameraDevice: 1}); err != nil {
		t.Fatal(err)
	}
	s := &server{settings: settings, macCam: newMacCamera()}
	st := s.macCam.status()
	if st["captureMode"] != "photo_video" || st["recording"] != false ||
		st["lastVideoNote"] != "" {
		t.Fatalf("status capture fields = %v", st)
	}
	post := func(body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		s.handleMacCameraCaptureMode(rec, httptest.NewRequest(
			"POST", "/api/ui/maccamera/capture-mode",
			strings.NewReader(body)))
		return rec
	}
	for _, body := range []string{
		`{"captureMode":"bogus"}`, `{}`, `{"captureMode":""}`,
		`{"captureMode":2}`, `not json`,
	} {
		if rec := post(body); rec.Code != 400 {
			t.Fatalf("body %s: got %d want 400 (%s)", body, rec.Code, rec.Body)
		}
	}
	if got := s.macCam.status()["captureMode"]; got != "photo_video" {
		t.Fatalf("invalid POST changed capture mode to %v", got)
	}
	rec := httptest.NewRecorder()
	s.handleMacCameraCaptureMode(rec, httptest.NewRequest(
		"GET", "/api/ui/maccamera/capture-mode", nil))
	if rec.Code != 405 {
		t.Fatalf("GET: got %d want 405", rec.Code)
	}
	rec = post(`{"captureMode":"video"}`)
	if rec.Code != 200 ||
		!strings.Contains(rec.Body.String(), `"captureMode":"video"`) {
		t.Fatalf("valid POST: %d %s", rec.Code, rec.Body)
	}
	reloaded, err := loadSettings(path)
	if err != nil {
		t.Fatal(err)
	}
	got := reloaded.get()
	if got.MacCameraCaptureMode != "video" ||
		got.MacToken != "sekret" || got.MacCameraDevice != 1 {
		t.Fatalf("persisted settings wrong: %+v", got)
	}
	if got.publicView()["macCameraCaptureMode"] != "video" {
		t.Fatalf("public view capture mode: %v", got.publicView())
	}
	if err := reloaded.update(Settings{
		PhoneHost: "192.168.1.50", MacCameraDevice: 1}); err != nil {
		t.Fatal(err)
	}
	if got := reloaded.get().MacCameraCaptureMode; got != "video" {
		t.Fatalf("settings update wiped capture mode: %q", got)
	}
	if err := os.WriteFile(path,
		[]byte(`{"macCameraCaptureMode":"bogus"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	bad, _ := loadSettings(path)
	if got := bad.get().MacCameraCaptureMode; got != "photo_video" {
		t.Fatalf("bogus stored capture mode = %q, want photo_video", got)
	}
}

// Pairing: jpg+mp4 = one video alert, mp4+thumb = one video
// alert, lone jpg = photo, lone mp4 = video, lone thumb never
// lists. Video time = photo/thumb (motion) time, size = mp4.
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
	s.settings.s.PhoneHost = phost
	s.settings.s.PhonePort = pport
	s.settings.s.PhoneToken = "phone-tok"
	s.settings.s.ServerHost = su.Hostname()
	s.settings.s.ServerPort = sport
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
	s.settings.s.PhoneHost = "127.0.0.1"
	s.settings.s.PhonePort = 1
	s.settings.s.PhoneToken = "phone-tok"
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
	s.settings.s.ServerHost = u.Hostname()
	s.settings.s.ServerPort = port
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

func TestClipEncodeArgs(t *testing.T) {
	args := strings.Join(clipEncodeArgs(6, "/tmp/x.mp4"), " ")
	for _, want := range []string{
		"-f image2pipe", "-framerate 6", "-vcodec mjpeg", "-i -",
		"-an", "-c:v libx264", "-pix_fmt yuv420p", "-r 6",
		"-movflags +faststart", "-f mp4", "/tmp/x.mp4",
	} {
		if !strings.Contains(args, want) {
			t.Fatalf("encode args missing %q: %s", want, args)
		}
	}
}

// Full recording path with a fake encoder: motion in the default
// photo_video mode buffers frames, finalize encodes + uploads
// the mp4, status flips recording off, gate cooldown untouched.
func TestRecordingFinalizeFakeEncoder(t *testing.T) {
	dir := t.TempDir()
	cam := newMacCamera()
	cam.clipDuration = time.Hour // timer must not fire mid-test
	cam.clipDir = func() string { return dir }
	cam.saveSnapshot = func(name string, data []byte) (string, error) {
		p := filepath.Join(dir, name)
		return p, os.WriteFile(p, data, 0o600)
	}
	var uploads []string
	cam.upload = func(name string, data []byte) error {
		uploads = append(uploads, name)
		return nil
	}
	var encFrames, encFPS int
	var encOut string
	cam.encodeClip = func(ffmpeg string, frames [][]byte, fps int, out string) error {
		encFrames, encFPS, encOut = len(frames), fps, out
		return os.WriteFile(out, []byte("fake-mp4"), 0o600)
	}
	cam.armed = true

	encode := func(img image.Image) []byte {
		var buf bytes.Buffer
		if err := jpeg.Encode(&buf, img, nil); err != nil {
			t.Fatal(err)
		}
		return buf.Bytes()
	}
	empty := encode(solidImage(640, 480, 120))
	blobImg := solidImage(640, 480, 120)
	for y := 150; y < 350; y++ {
		for x := 250; x < 390; x++ {
			blobImg.SetGray(x, y, color.Gray{Y: 25})
		}
	}
	blob := encode(blobImg)
	now := time.Now()
	cam.processFrame(empty, now)
	cam.processFrame(blob, now.Add(500*time.Millisecond))
	cam.processFrame(empty, now.Add(1000*time.Millisecond))
	// Wait for the async snapshot side effects.
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		cam.mu.Lock()
		done := cam.alertCount == 1 && cam.lastNote != ""
		cam.mu.Unlock()
		if done {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if cam.status()["recording"] != true {
		t.Fatalf("should be recording after alert: %v", cam.status())
	}
	// More frames buffer while recording (no re-alert: cooldown).
	for i := 0; i < 20; i++ {
		cam.processFrame(empty,
			now.Add(1100*time.Millisecond+time.Duration(i)*100*time.Millisecond))
	}
	cam.mu.Lock()
	gateAlert := cam.gate.lastAlert
	alerts := cam.alertCount
	cam.mu.Unlock()
	if alerts != 1 {
		t.Fatalf("recording retriggered alert: count=%d", alerts)
	}
	if !cam.finalizeRecordingSync("complete") {
		t.Fatal("finalize should find a recording")
	}
	if encFPS != 6 || encFrames < 21 || !strings.HasSuffix(encOut, ".mp4") {
		t.Fatalf("encoder got frames=%d fps=%d out=%q", encFrames, encFPS, encOut)
	}
	if _, err := os.Stat(encOut); err != nil {
		t.Fatalf("clip file missing: %v", err)
	}
	if cam.status()["recording"] != false {
		t.Fatalf("recording should be off after finalize: %v", cam.status())
	}
	note := cam.status()["lastVideoNote"].(string)
	if !strings.Contains(note, "video saved on Mac") ||
		!strings.Contains(note, "saved to CybermanServer /files/") {
		t.Fatalf("lastVideoNote = %q", note)
	}
	joined := strings.Join(uploads, ",")
	if !strings.Contains(joined, ".jpg") || !strings.Contains(joined, ".mp4") {
		t.Fatalf("uploads = %v, want jpg + mp4", uploads)
	}
	cam.mu.Lock()
	defer cam.mu.Unlock()
	if cam.gate.lastAlert != gateAlert {
		t.Fatal("finalize must not reset the motion gate cooldown")
	}
}

// Partial clips: <2s discarded (+thumb removed), >=2s kept;
// encode failure is honest in lastVideoNote/lastError and keeps
// the paired photo.
func TestRecordingPartialAndEncodeFailure(t *testing.T) {
	mk := func(mode string, encErr error) (*macCamera, string, *bool) {
		dir := t.TempDir()
		cam := newMacCamera()
		cam.captureMode = mode
		cam.clipDuration = time.Hour
		cam.clipDir = func() string { return dir }
		called := false
		cam.encodeClip = func(ffmpeg string, frames [][]byte, fps int, out string) error {
			called = true
			if encErr != nil {
				return encErr
			}
			return os.WriteFile(out, []byte("mp4"), 0o600)
		}
		return cam, dir, &called
	}
	start := func(cam *macCamera, frames int) {
		ev := &motionEvent{frame: []byte("f0"), now: time.Now(),
			mode: cam.captureMode, base: "mac-motion-test"}
		cam.mu.Lock()
		cam.startRecordingLocked(ev)
		cam.mu.Unlock()
		for i := 1; i < frames; i++ {
			cam.processFrame([]byte("f"), time.Now())
		}
	}

	// Discard: 3 frames at 6fps = 0.5s.
	cam, dir, called := mk(captureVideo, nil)
	_ = os.WriteFile(filepath.Join(dir, "mac-motion-test-thumb.jpg"),
		[]byte("th"), 0o600)
	start(cam, 3)
	cam.finalizeRecordingSync("disarmed")
	if *called {
		t.Fatal("short partial must not encode")
	}
	if note := cam.status()["lastVideoNote"].(string); !strings.Contains(
		note, "discarded") {
		t.Fatalf("discard note = %q", note)
	}
	if _, err := os.Stat(filepath.Join(dir,
		"mac-motion-test-thumb.jpg")); !os.IsNotExist(err) {
		t.Fatal("discarded clip thumbnail should be removed")
	}

	// Keep: 18 frames = 3s partial.
	cam, dir, called = mk(capturePhotoVideo, nil)
	start(cam, 18)
	cam.finalizeRecordingSync("disarmed")
	if !*called {
		t.Fatal(">=2s partial must encode")
	}
	if note := cam.status()["lastVideoNote"].(string); !strings.Contains(
		note, "partial") {
		t.Fatalf("partial note = %q", note)
	}
	if _, err := os.Stat(filepath.Join(dir,
		"mac-motion-test.mp4")); err != nil {
		t.Fatalf("partial clip missing: %v", err)
	}

	// Encode failure (no libx264): honest note + error, photo kept.
	cam, dir, _ = mk(capturePhotoVideo,
		fmt.Errorf("ffmpeg encode failed: Unknown encoder 'libx264'"))
	_ = os.WriteFile(filepath.Join(dir, "mac-motion-test.jpg"),
		[]byte("jpg"), 0o600)
	start(cam, 72)
	cam.finalizeRecordingSync("complete")
	st := cam.status()
	if !strings.Contains(st["lastVideoNote"].(string), "libx264") ||
		!strings.Contains(st["lastError"].(string), "libx264") {
		t.Fatalf("encode failure must surface: %v", st)
	}
	if _, err := os.Stat(filepath.Join(dir,
		"mac-motion-test.jpg")); err != nil {
		t.Fatal("paired photo must survive encode failure")
	}
	if st["recording"] != false {
		t.Fatal("recording must clear after encode failure")
	}
}

// fireAlert per mode: photo saves+uploads jpg; video saves only
// the local thumbnail (no photo upload) but still notifies with
// the frame; photo_video saves+uploads jpg.
func TestFireAlertModes(t *testing.T) {
	for _, mode := range []string{capturePhoto, capturePhotoVideo, captureVideo} {
		cam := newMacCamera()
		var saved, uploaded []string
		var notifiedFrame []byte
		cam.saveSnapshot = func(name string, data []byte) (string, error) {
			saved = append(saved, name)
			return "/tmp/" + name, nil
		}
		cam.upload = func(name string, data []byte) error {
			uploaded = append(uploaded, name)
			return nil
		}
		cam.notify = func(text string, frame []byte) error {
			notifiedFrame = frame
			return nil
		}
		cam.fireAlert(&motionEvent{
			frame: []byte("frame"), now: time.Now(), mode: mode,
			base: "mac-motion-20261215-120000",
		})
		if string(notifiedFrame) != "frame" {
			t.Fatalf("%s: watch must buzz with snapshot frame", mode)
		}
		switch mode {
		case captureVideo:
			if fmt.Sprint(saved) != "[mac-motion-20261215-120000-thumb.jpg]" ||
				len(uploaded) != 0 {
				t.Fatalf("video saved=%v uploaded=%v", saved, uploaded)
			}
		default:
			if fmt.Sprint(saved) != "[mac-motion-20261215-120000.jpg]" ||
				fmt.Sprint(uploaded) != "[mac-motion-20261215-120000.jpg]" {
				t.Fatalf("%s saved=%v uploaded=%v", mode, saved, uploaded)
			}
		}
	}
}

// Retention: newest 50 clips kept; older mp4 + its -thumb.jpg
// deleted, paired photo jpg and non-Mac mp4s untouched.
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
	deleted, err := retainClips(dir, clipRetention)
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
	if got := s.macCam.status()["captureMode"]; got != "photo_video" {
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
	if got := s.settings.get().MacCameraCaptureMode; got != "photo" {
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
func TestCaptureModeUI(t *testing.T) {
	if ccVersion != "1.8.10" {
		t.Fatalf("ccVersion = %q, want 1.8.10", ccVersion)
	}
	for _, want := range []string{
		`aria-label="Phone camera capture mode"`,
		`aria-label="Mac camera capture mode"`,
		`<span class="seglabel">Capture</span>`,
		`id="phoneCap-photo"`, `id="phoneCap-photo_video"`,
		`id="phoneCap-video"`,
		`id="macCap-photo"`, `id="macCap-photo_video"`,
		`id="macCap-video"`,
		`onclick="phoneCamCaptureMode('photo')"`,
		`onclick="phoneCamCaptureMode('photo_video')"`,
		`onclick="phoneCamCaptureMode('video')"`,
		`onclick="macCamCaptureMode('photo')"`,
		`onclick="macCamCaptureMode('photo_video')"`,
		`onclick="macCamCaptureMode('video')"`,
		`>Photo</button>`, `>Photo+Video</button>`, `>Video</button>`,
		`title="Video only: watch still gets a thumbnail buzz; no photo is saved."`,
		`phoneCam('/api/camera/capture-mode',{captureMode:v})`,
		`macCam('/api/ui/maccamera/capture-mode',{captureMode:v})`,
		`setCaptureSeg('phone',c.captureMode,!!captureLabel(c.captureMode))`,
		`setCaptureSeg('mac',c.captureMode||'photo_video',true)`,
		`function captureLabel(v)`,
		// video tiles + lightbox
		`function alertThumbSrc(a)`, `a.thumbnailName`,
		`function alertTileImg(a)`, `class="videobadge"`,
		`a.type==='video'`, `a.durationSec`,
		`id="alertLightboxVideo"`,
		`<video id="alertLightboxVideo" controls autoplay muted playsinline`,
		`function stopAlertVideo()`,
		`vid.src=alertSrc(a)`, `vid.poster=poster`,
		`stopAlertVideo();$('alertLightbox').classList.remove('open')`,
		`a.source==='phone'?'phone':'local'`,
		`if(a.source==='phone')return 'phone'`,
	} {
		if !strings.Contains(uiHTML, want) {
			t.Fatalf("uiHTML missing %q", want)
		}
	}
	// Capture rows inside the camera cards, before Recent alerts.
	phoneCap := strings.Index(uiHTML, `id="phoneCap-photo"`)
	phoneAlerts := strings.Index(uiHTML, `id="phoneRecentAlerts"`)
	macCap := strings.Index(uiHTML, `id="macCap-photo"`)
	macAlerts := strings.Index(uiHTML, `id="macRecentAlerts"`)
	if !(0 < phoneCap && phoneCap < phoneAlerts &&
		0 < macCap && macCap < macAlerts) {
		t.Fatalf("capture rows misplaced: phone %d/%d mac %d/%d",
			phoneCap, phoneAlerts, macCap, macAlerts)
	}
}

// Real-ffmpeg smoke: buffered JPEG frames encode to a real mp4
// (skipped where ffmpeg/libx264 is unavailable, e.g. a bare VM).
func TestEncodeClipFFmpegSmoke(t *testing.T) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg not available")
	}
	enc, _ := exec.Command(ffmpeg, "-hide_banner", "-encoders").Output()
	if !strings.Contains(string(enc), "libx264") {
		t.Skip("ffmpeg without libx264")
	}
	var frames [][]byte
	for i := 0; i < 72; i++ {
		img := image.NewRGBA(image.Rect(0, 0, 640, 360))
		for y := 0; y < 360; y++ {
			for x := 0; x < 640; x++ {
				img.Set(x, y, color.RGBA{uint8(x + i), uint8(y), 120, 255})
			}
		}
		var b bytes.Buffer
		if err := jpeg.Encode(&b, img, &jpeg.Options{Quality: 80}); err != nil {
			t.Fatal(err)
		}
		frames = append(frames, b.Bytes())
	}
	out := filepath.Join(t.TempDir(), "mac-motion-smoke.mp4")
	if err := encodeClipFFmpeg(ffmpeg, frames, 6, out); err != nil {
		t.Fatalf("encode: %v", err)
	}
	fi, err := os.Stat(out)
	if err != nil || fi.Size() == 0 {
		t.Fatalf("clip stat: %v size=%v", err, fi)
	}
	head := make([]byte, 12)
	f, _ := os.Open(out)
	_, _ = f.Read(head)
	_ = f.Close()
	if !bytes.Contains(head, []byte("ftyp")) {
		t.Fatalf("clip is not an mp4 (head %q)", head)
	}
	data, _ := os.ReadFile(out)
	if moov, mdat := bytes.Index(data, []byte("moov")),
		bytes.Index(data, []byte("mdat")); moov < 0 || mdat < 0 || moov > mdat {
		t.Fatalf("faststart: moov at %d, mdat at %d (want moov first)", moov, mdat)
	}
	// No temp file left behind.
	entries, _ := os.ReadDir(filepath.Dir(out))
	if len(entries) != 1 {
		t.Fatalf("temp leftovers: %v", entries)
	}
}
