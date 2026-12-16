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

func TestCaptureAttemptsNative720First(t *testing.T) {
	attempts := captureAttempts("0:none")
	if len(attempts) != 3 {
		t.Fatalf("want 3 attempts, got %d", len(attempts))
	}
	joined := strings.Join(attempts[0], " ")
	if !strings.Contains(joined, "1280x720") || !strings.Contains(joined, "scale=640") {
		t.Fatalf("first attempt must be native 720p scaled: %s", joined)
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
