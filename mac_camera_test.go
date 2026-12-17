package main

import (
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"image/jpeg"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func solidImage(w, h int, v uint8) *image.Gray {
	img := image.NewGray(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetGray(x, y, color.Gray{Y: v})
		}
	}
	return img
}

func TestMacMotionDiff(t *testing.T) {
	a := grayGrid(solidImage(640, 480, 120))
	if isMotion(a, grayGrid(solidImage(640, 480, 120))) {
		t.Fatal("identical frames read as motion")
	}
	// Lights switching: global shift must not alert.
	if isMotion(a, grayGrid(solidImage(640, 480, 210))) {
		t.Fatal("global brightness shift read as motion")
	}
	// Person-sized dark blob must alert.
	img := solidImage(640, 480, 120)
	for y := 150; y < 350; y++ {
		for x := 250; x < 390; x++ {
			img.SetGray(x, y, color.Gray{Y: 25})
		}
	}
	if !isMotion(a, grayGrid(img)) {
		t.Fatal("localized change not detected as motion")
	}
}

func TestMacMotionGate(t *testing.T) {
	g := motionGate{cooldownMs: 60_000, needed: 2}
	if g.feed(true, 0) {
		t.Fatal("single sample alerted")
	}
	if g.feed(false, 400) {
		t.Fatal("non-motion alerted")
	}
	if g.feed(true, 800) {
		t.Fatal("flicker pair alerted")
	}
	if !g.feed(true, 1200) {
		t.Fatal("consecutive pair did not alert")
	}
	if g.feed(true, 10_000) || g.feed(true, 10_400) {
		t.Fatal("cooldown did not suppress re-alert")
	}
	if g.feed(true, 61_200) {
		t.Fatal("first sample after cooldown alerted alone")
	}
	if !g.feed(true, 61_600) {
		t.Fatal("pair after cooldown did not alert")
	}
}

func TestJPEGFrameSplitter(t *testing.T) {
	f1 := []byte{0xFF, 0xD8, 1, 2, 3, 0xFF, 0xD9}
	f2 := []byte{0xFF, 0xD8, 4, 5, 0xFF, 0xD9}
	s := &jpegFrameSplitter{}
	// Garbage prefix + split across chunk boundaries.
	if got := s.feed(append([]byte{9, 9}, f1[:3]...)); len(got) != 0 {
		t.Fatalf("partial frame emitted: %v", got)
	}
	got := s.feed(append(f1[3:], f2...))
	if len(got) != 2 || !bytes.Equal(got[0], f1) || !bytes.Equal(got[1], f2) {
		t.Fatalf("splitter frames = %v", got)
	}
	// Trailing half-SOI is kept for the next chunk.
	s2 := &jpegFrameSplitter{}
	s2.feed([]byte{0xFF})
	got = s2.feed(f1[1:])
	if len(got) != 1 || !bytes.Equal(got[0], f1) {
		t.Fatalf("half-SOI frame = %v", got)
	}
}

func TestParseAVFoundationDevices(t *testing.T) {
	stderr := "[AVFoundation indev @ 0x123] AVFoundation video devices:\n" +
		"[AVFoundation indev @ 0x123] [0] FaceTime HD Camera\n" +
		"[AVFoundation indev @ 0x123] [1] Capture screen 0\n" +
		"[AVFoundation indev @ 0x123] AVFoundation audio devices:\n" +
		"[AVFoundation indev @ 0x123] [0] MacBook Pro Microphone\n"
	devs := parseAVFoundationDevices(stderr)
	if len(devs) != 2 || devs[0].Index != 0 ||
		devs[0].Name != "FaceTime HD Camera" || devs[1].Index != 1 {
		t.Fatalf("devices = %+v", devs)
	}
}

func TestFindFFmpeg(t *testing.T) {
	notFound := func(string) (string, error) { return "", os.ErrNotExist }
	noStat := func(string) (os.FileInfo, error) { return nil, os.ErrNotExist }
	if got := findFFmpeg(notFound, noStat); got != "" {
		t.Fatalf("missing ffmpeg found at %q", got)
	}
	// MacPorts path is detected even when not on PATH.
	fake := filepath.Join(t.TempDir(), "ffmpeg")
	if err := os.WriteFile(fake, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	stat := func(p string) (os.FileInfo, error) {
		if p == "/opt/local/bin/ffmpeg" {
			return os.Stat(fake)
		}
		return nil, os.ErrNotExist
	}
	if got := findFFmpeg(notFound, stat); got != "/opt/local/bin/ffmpeg" {
		t.Fatalf("MacPorts ffmpeg = %q", got)
	}
	// PATH wins when present.
	if got := findFFmpeg(
		func(string) (string, error) { return "/somewhere/ffmpeg", nil },
		stat); got != "/somewhere/ffmpeg" {
		t.Fatalf("PATH ffmpeg = %q", got)
	}
	if !strings.Contains(ffmpegSetupText, "sudo port install ffmpeg") {
		t.Fatal("setup text must give the MacPorts command first")
	}
}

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
	store, err := loadSettings(filepath.Join(dir, "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := store.update(Settings{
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

func TestMacCameraAlertPipeline(t *testing.T) {
	cam := newMacCamera()
	var notified, saved, uploaded bool
	cam.notify = func(text string, jpeg []byte) error {
		notified = strings.Contains(text, "Motion on Mac camera")
		return nil
	}
	cam.saveSnapshot = func(name string, jpeg []byte) (string, error) {
		saved = strings.HasPrefix(name, "mac-motion-") &&
			strings.HasSuffix(name, ".jpg")
		return "/tmp/" + name, nil
	}
	cam.upload = func(name string, jpeg []byte) error {
		uploaded = true
		return nil
	}
	cam.armed = true
	cam.captureMode = capturePhoto // snapshot pipeline only; clips in capture_test.go

	encode := func(img image.Image) []byte {
		var buf bytes.Buffer
		if err := jpeg.Encode(&buf, img, nil); err != nil {
			t.Fatal(err)
		}
		return buf.Bytes()
	}
	now := time.Now()
	empty := encode(solidImage(640, 480, 120))
	blobImg := solidImage(640, 480, 120)
	for y := 150; y < 350; y++ {
		for x := 250; x < 390; x++ {
			blobImg.SetGray(x, y, color.Gray{Y: 25})
		}
	}
	blob := encode(blobImg)

	cam.processFrame(empty, now) // baseline
	cam.processFrame(blob, now.Add(500*time.Millisecond))
	cam.processFrame(empty, now.Add(1000*time.Millisecond))
	// Two consecutive motion samples -> alert (async side effects).
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		cam.mu.Lock()
		done := cam.alertCount == 1 && cam.lastNote != ""
		cam.mu.Unlock()
		if done {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	cam.mu.Lock()
	defer cam.mu.Unlock()
	if cam.alertCount != 1 {
		t.Fatalf("alertCount = %d, note %q", cam.alertCount, cam.lastNote)
	}
	if !notified || !saved || !uploaded {
		t.Fatalf("notified=%v saved=%v uploaded=%v note=%q",
			notified, saved, uploaded, cam.lastNote)
	}
}

func TestCameraAllowlistAndSettings(t *testing.T) {
	if !phonePathAllowed("/api/camera/arm") ||
		!phonePathAllowed("/api/camera/frame") {
		t.Fatal("phone camera paths must be allowlisted")
	}
	if phonePathAllowed("/api/shell") || phonePathAllowed("/api/notify") {
		t.Fatal("shell/notify must not be UI-proxyable")
	}
	dir := t.TempDir()
	store, err := loadSettings(filepath.Join(dir, "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	got := store.get()
	if got.ServerHost != "192.168.254.82" || got.ServerPort != 8000 {
		t.Fatalf("server defaults = %+v", got)
	}
	if err := store.update(Settings{
		ServerHost: "192.168.254.90", MacCameraDevice: 1,
	}); err != nil {
		t.Fatal(err)
	}
	got = store.get()
	if got.ServerHost != "192.168.254.90" || got.MacCameraDevice != 1 {
		t.Fatalf("updated settings = %+v", got)
	}
	view := got.publicView()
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

func TestStaleCaptureExitCannotClearNewGeneration(t *testing.T) {
	cam := newMacCamera()
	cam.gen = 2
	cam.running = true
	cam.armed = true
	cam.lastError = ""
	cam.rec = &clipRecording{base: "new-session", fps: clipFPS}

	current, wanted := cam.captureEnded(1, "old process ended")
	if current || wanted {
		t.Fatalf("stale generation reported current=%v wanted=%v", current, wanted)
	}
	if !cam.running {
		t.Fatal("stale capture exit cleared the newer running state")
	}
	if cam.lastError != "" {
		t.Fatalf("stale capture exit changed lastError: %q", cam.lastError)
	}
	cam.finalizeRecordingAsyncForGeneration(1, "stale capture ended")
	if cam.rec == nil || cam.rec.base != "new-session" {
		t.Fatal("stale capture exit detached the newer session's recording")
	}
}

func TestCaptureAttemptsNative720First(t *testing.T) {
	attempts := captureAttempts("0:none")
	if len(attempts) != 3 {
		t.Fatalf("want 3 attempts, got %d", len(attempts))
	}
	joined := strings.Join(attempts[0], " ")
	if !strings.Contains(joined, "1280x720") || !strings.Contains(joined, "scale=640") {
		t.Fatalf("first attempt must be native 720p scaled: %s", joined)
	}
	// v1.8.8: fps=6 in every attempt so motion clips are smooth.
	for i, a := range attempts {
		if !strings.Contains(strings.Join(a, " "), "fps=6") {
			t.Fatalf("attempt %d must capture at fps=6: %v", i, a)
		}
	}
}

func TestAwakeHoldLifecycle(t *testing.T) {
	c := newMacCamera()
	starts, stops := 0, 0
	c.awakeStart = func() error { starts++; return nil }
	c.awakeStop = func() { stops++ }
	// Preview alone does not hold the Mac awake.
	c.setPreview(true)
	if starts != 0 || c.status()["awakeHeld"] != false {
		t.Fatalf("preview held awake: starts=%d status=%v", starts, c.status())
	}
	c.setPreview(false)
	// Arm starts the hold (even if capture can't start in this VM).
	c.setArmed(true)
	if starts != 1 || c.status()["awakeHeld"] != true {
		t.Fatalf("arm didn't hold awake: starts=%d status=%v", starts, c.status())
	}
	if c.status()["awakeNote"] != awakeNoteText {
		t.Fatalf("awakeNote = %v", c.status()["awakeNote"])
	}
	// Re-arm is idempotent; disarm releases exactly once.
	c.setArmed(true)
	c.setArmed(false)
	c.setArmed(false)
	if starts != 1 || stops != 1 || c.status()["awakeHeld"] != false {
		t.Fatalf("lifecycle starts=%d stops=%d status=%v", starts, stops, c.status())
	}
}

// v1.8.7 sensitivity: thresholds mirror the phone enum, medium
// is the old hardcoded 28/0.025.
func TestMacSensitivityThresholds(t *testing.T) {
	for sens, want := range map[string][2]any{
		"low":    {40, 0.06},
		"medium": {28, 0.025},
		"high":   {18, 0.01},
	} {
		delta, fraction := sensitivityThresholds(sens)
		if delta != want[0].(int) || fraction != want[1].(float64) {
			t.Fatalf("%s thresholds = %d/%v, want %v",
				sens, delta, fraction, want)
		}
	}
	for raw, want := range map[string]string{
		"low": "low", " Medium ": "medium", "HIGH": "high",
	} {
		if got, ok := parseSensitivity(raw); !ok || got != want {
			t.Fatalf("parseSensitivity(%q) = %q,%v", raw, got, ok)
		}
	}
	for _, raw := range []string{"", "bogus", "med", "2"} {
		if _, ok := parseSensitivity(raw); ok {
			t.Fatalf("parseSensitivity(%q) should fail", raw)
		}
	}
	// Grid where a fraction of cells move by +/-d (mean shift 0).
	moved := func(frac float64, d int) ([]int, []int) {
		prev := make([]int, macGridW*macGridH)
		cur := make([]int, macGridW*macGridH)
		for i := range prev {
			prev[i] = 120
			cur[i] = 120
		}
		n := int(frac * float64(len(prev)))
		for i := 0; i < n; i++ {
			if i%2 == 0 {
				cur[i] = 120 + d
			} else {
				cur[i] = 120 - d
			}
		}
		return prev, cur
	}
	// 4% of cells move 30: medium+high fire, low does not.
	prev, cur := moved(0.04, 30)
	if isMotionWith(prev, cur, "low") ||
		!isMotionWith(prev, cur, "medium") ||
		!isMotionWith(prev, cur, "high") {
		t.Fatal("4%/30 grid: want low=false medium=true high=true")
	}
	if isMotion(prev, cur) != isMotionWith(prev, cur, "medium") {
		t.Fatal("isMotion must stay medium")
	}
	// 2% move 20: only high fires.
	prev, cur = moved(0.02, 20)
	if isMotionWith(prev, cur, "low") ||
		isMotionWith(prev, cur, "medium") ||
		!isMotionWith(prev, cur, "high") {
		t.Fatal("2%/20 grid: want only high=true")
	}
	// 10% move 50: even low fires.
	prev, cur = moved(0.10, 50)
	if !isMotionWith(prev, cur, "low") {
		t.Fatal("10%/50 grid: want low=true")
	}
}

func TestMacSensitivityEndpointValidationAndPersist(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	settings, err := loadSettings(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := settings.get().MacCameraSensitivity; got != "medium" {
		t.Fatalf("default sensitivity = %q, want medium", got)
	}
	// Preserve token + device across a sensitivity save.
	if err := settings.update(Settings{
		MacToken: "sekret", MacCameraDevice: 1}); err != nil {
		t.Fatal(err)
	}
	s := &server{settings: settings, macCam: newMacCamera()}
	if got := s.macCam.status()["sensitivity"]; got != "medium" {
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
	if got := s.macCam.status()["sensitivity"]; got != "medium" {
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
	if got := s.macCam.status()["sensitivity"]; got != "high" {
		t.Fatalf("live sensitivity = %v, want high", got)
	}
	reloaded, err := loadSettings(path)
	if err != nil {
		t.Fatal(err)
	}
	st := reloaded.get()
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
	if err := reloaded.update(Settings{
		PhoneHost: "192.168.1.50", MacCameraDevice: 1}); err != nil {
		t.Fatal(err)
	}
	if got := reloaded.get().MacCameraSensitivity; got != "high" {
		t.Fatalf("settings update wiped sensitivity: %q", got)
	}
	// Invalid stored value falls back to medium on load.
	if err := os.WriteFile(path,
		[]byte(`{"macCameraSensitivity":"bogus"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	bad, _ := loadSettings(path)
	if got := bad.get().MacCameraSensitivity; got != "medium" {
		t.Fatalf("bogus stored sensitivity = %q, want medium", got)
	}
}
