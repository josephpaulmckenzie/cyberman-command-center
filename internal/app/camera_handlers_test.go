package app

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"cyberman-command-center/internal/camera"
	"cyberman-command-center/internal/config"
	"cyberman-command-center/internal/version"
)

func TestNotifyRoutingToPhone(t *testing.T) {
	var gotPath, gotAuth string
	var gotBody map[string]any
	phone := httptest.NewServer(http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			gotPath = r.URL.Path
			gotAuth = r.Header.Get("Authorization")
			_ = json.NewDecoder(r.Body).Decode(&gotBody)
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"ok":true}`))
		}))
	defer phone.Close()
	host, port := splitHostPort(t, phone.URL)
	dir := t.TempDir()
	store, err := config.Load(filepath.Join(dir, "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Update(config.Settings{
		PhoneHost: host, PhonePort: port, PhoneToken: "tok123",
	}); err != nil {
		t.Fatal(err)
	}
	s := &server{settings: store}
	if err := s.notifyPhone("Motion on Mac", []byte{0xFF, 0xD8, 0xFF, 0xD9}); err != nil {
		t.Fatal(err)
	}
	if gotPath != "/api/notify" || gotAuth != "Bearer tok123" {
		t.Fatalf("notify routed to %s auth %q", gotPath, gotAuth)
	}
	if gotBody["text"] != "Motion on Mac" || gotBody["photoBase64"] == "" {
		t.Fatalf("notify body = %v", gotBody)
	}
}

func splitHostPort(t *testing.T, url string) (string, int) {
	t.Helper()
	rest := strings.TrimPrefix(url, "http://")
	i := strings.LastIndex(rest, ":")
	port, err := strconv.Atoi(rest[i+1:])
	if err != nil {
		t.Fatal(err)
	}
	return rest[:i], port
}

func TestMacSensitivityEndpointValidationAndPersist(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	settings, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := settings.Get().MacCameraSensitivity; got != "medium" {
		t.Fatalf("default sensitivity = %q, want medium", got)
	}
	// Preserve token + device across a sensitivity save.
	if err := settings.Update(config.Settings{
		MacToken: "sekret", MacCameraDevice: 1}); err != nil {
		t.Fatal(err)
	}
	s := &server{settings: settings, macCam: camera.New()}
	if got := s.macCam.Status()["sensitivity"]; got != "medium" {
		t.Fatalf("status sensitivity = %v, want medium", got)
	}
	post := func(body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		s.handleMacCameraSensitivity(rec, httptest.NewRequest(
			"POST", "/api/ui/maccamera/sensitivity",
			strings.NewReader(body)))
		return rec
	}
	// Bogus / missing / empty -> 400, nothing changes.
	for _, body := range []string{
		`{"sensitivity":"bogus"}`, `{}`, `{"sensitivity":""}`,
		`{"sensitivity":2}`, `not json`,
	} {
		if rec := post(body); rec.Code != 400 {
			t.Fatalf("body %s: got %d want 400 (%s)",
				body, rec.Code, rec.Body)
		}
	}
	if got := s.macCam.Status()["sensitivity"]; got != "medium" {
		t.Fatalf("invalid POST changed sensitivity to %v", got)
	}
	// GET -> 405.
	rec := httptest.NewRecorder()
	s.handleMacCameraSensitivity(rec, httptest.NewRequest(
		"GET", "/api/ui/maccamera/sensitivity", nil))
	if rec.Code != 405 {
		t.Fatalf("GET: got %d want 405", rec.Code)
	}
	// Valid -> 200, live status + persisted across reload, 0600.
	rec = post(`{"sensitivity":"high"}`)
	if rec.Code != 200 ||
		!strings.Contains(rec.Body.String(), `"sensitivity":"high"`) {
		t.Fatalf("valid POST: %d %s", rec.Code, rec.Body)
	}
	if got := s.macCam.Status()["sensitivity"]; got != "high" {
		t.Fatalf("live sensitivity = %v, want high", got)
	}
	reloaded, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	st := reloaded.Get()
	if st.MacCameraSensitivity != "high" ||
		st.MacToken != "sekret" || st.MacCameraDevice != 1 {
		t.Fatalf("persisted settings wrong: %+v", st)
	}
	if fi, err := os.Stat(path); err != nil ||
		fi.Mode().Perm() != 0o600 {
		t.Fatalf("config mode = %v err=%v, want 0600",
			fi.Mode().Perm(), err)
	}
	// Settings-form update (no sensitivity field) must not wipe it.
	if err := reloaded.Update(config.Settings{
		PhoneHost: "192.168.1.50", MacCameraDevice: 1}); err != nil {
		t.Fatal(err)
	}
	if got := reloaded.Get().MacCameraSensitivity; got != "high" {
		t.Fatalf("settings update wiped sensitivity: %q", got)
	}
	// Invalid stored value falls back to medium on load.
	if err := os.WriteFile(path,
		[]byte(`{"macCameraSensitivity":"bogus"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	bad, _ := config.Load(path)
	if got := bad.Get().MacCameraSensitivity; got != "medium" {
		t.Fatalf("bogus stored sensitivity = %q, want medium", got)
	}
}

func TestCaptureModeParsePersistEndpoint(t *testing.T) {
	for raw, want := range map[string]string{
		"photo": "photo", "photo_video": "photo_video",
		" Video ": "video", "PHOTO_VIDEO": "photo_video",
	} {
		if got, ok := camera.ParseCaptureMode(raw); !ok || got != want {
			t.Fatalf("camera.ParseCaptureMode(%q) = %q,%v", raw, got, ok)
		}
	}
	for _, raw := range []string{"", "bogus", "photo+video", "both", "2"} {
		if _, ok := camera.ParseCaptureMode(raw); ok {
			t.Fatalf("camera.ParseCaptureMode(%q) should fail", raw)
		}
	}
	if camera.CaptureModeLabel("photo") != "Photo" ||
		camera.CaptureModeLabel("photo_video") != "Photo+Video" ||
		camera.CaptureModeLabel("video") != "Video" {
		t.Fatal("capture labels wrong")
	}
	if !phonePathAllowed("/api/camera/capture-mode") {
		t.Fatal("phone capture-mode path must be allowlisted")
	}

	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	settings, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := settings.Get().MacCameraCaptureMode; got != "photo_video" {
		t.Fatalf("default capture mode = %q, want photo_video", got)
	}
	if err := settings.Update(config.Settings{
		MacToken: "sekret", MacCameraDevice: 1}); err != nil {
		t.Fatal(err)
	}
	s := &server{settings: settings, macCam: camera.New()}
	st := s.macCam.Status()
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
	if got := s.macCam.Status()["captureMode"]; got != "photo_video" {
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
	reloaded, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	got := reloaded.Get()
	if got.MacCameraCaptureMode != "video" ||
		got.MacToken != "sekret" || got.MacCameraDevice != 1 {
		t.Fatalf("persisted settings wrong: %+v", got)
	}
	if got.PublicView()["macCameraCaptureMode"] != "video" {
		t.Fatalf("public view capture mode: %v", got.PublicView())
	}
	if err := reloaded.Update(config.Settings{
		PhoneHost: "192.168.1.50", MacCameraDevice: 1}); err != nil {
		t.Fatal(err)
	}
	if got := reloaded.Get().MacCameraCaptureMode; got != "video" {
		t.Fatalf("settings update wiped capture mode: %q", got)
	}
	if err := os.WriteFile(path,
		[]byte(`{"macCameraCaptureMode":"bogus"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	bad, _ := config.Load(path)
	if got := bad.Get().MacCameraCaptureMode; got != "photo_video" {
		t.Fatalf("bogus stored capture mode = %q, want photo_video", got)
	}
}

// Pairing: jpg+mp4 = one video alert, mp4+thumb = one video
// alert, lone jpg = photo, lone mp4 = video, lone thumb never
// lists. Video time = photo/thumb (motion) time, size = mp4.

func TestCaptureModeUI(t *testing.T) {
	if version.Version != "1.8.12" {
		t.Fatalf("version.Version = %q, want 1.8.12", version.Version)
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

func TestCameraAllowlistAndSettings(t *testing.T) {
	if !phonePathAllowed("/api/camera/arm") ||
		!phonePathAllowed("/api/camera/frame") {
		t.Fatal("phone camera paths must be allowlisted")
	}
	if phonePathAllowed("/api/shell") || phonePathAllowed("/api/notify") {
		t.Fatal("shell/notify must not be UI-proxyable")
	}
	dir := t.TempDir()
	store, err := config.Load(filepath.Join(dir, "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	got := store.Get()
	if got.ServerHost != "192.168.254.82" || got.ServerPort != 8000 {
		t.Fatalf("server defaults = %+v", got)
	}
	if err := store.Update(config.Settings{
		ServerHost: "192.168.254.90", MacCameraDevice: 1,
	}); err != nil {
		t.Fatal(err)
	}
	got = store.Get()
	if got.ServerHost != "192.168.254.90" || got.MacCameraDevice != 1 {
		t.Fatalf("updated settings = %+v", got)
	}
	view := got.PublicView()
	if view["serverHost"] != "192.168.254.90" || view["macCameraDevice"] != 1 {
		t.Fatalf("public view = %v", view)
	}
}

func TestSecurityCameraUI(t *testing.T) {
	for _, want := range []string{
		"PHONE SECURITY CAMERA", "MAC CAMERA",
		"Arm rear", "Arm front", "Disarm",
		"Arm Mac camera", "Save snapshot (.jpg)",
		"Live view off — press Live view", "Live view", "Stop live",
		"/api/camera/arm", "/api/camera/frame",
		"/api/ui/maccamera/arm", "/api/ui/maccamera/frame",
	} {
		if !strings.Contains(uiHTML, want) {
			t.Fatalf("uiHTML missing %q", want)
		}
	}
}

func TestMusicPlayerUI(t *testing.T) {
	for _, want := range []string{
		`title="Replay"`, `onclick="music('replay')"`,
		`id="npPlayBtn"`, `onclick="music('playpause')"`,
		`title="Skip / next"`, `onclick="music('next')"`,
		"PLAY_PATH", "PAUSE_PATH", // icon switches by playing state
		`id="npArt"`, `id="npBar"`, `id="npVol"`,
		"setVolume", "/api/music/nowplaying",
		"Play artist", "LYRICS", "/api/ui/lyrics",
		"stripPhone", "stripWatch", "sysPill", "SYSTEM ONLINE",
		"<details>", // raw JSON collapsible, not dumped
	} {
		if !strings.Contains(uiHTML, want) {
			t.Fatalf("uiHTML missing %q", want)
		}
	}
}
