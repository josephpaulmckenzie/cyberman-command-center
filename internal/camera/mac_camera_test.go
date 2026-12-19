package camera

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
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

func TestMacCameraAlertPipeline(t *testing.T) {
	cam := New()
	var notified, saved, uploaded bool
	cam.Notify = func(text string, jpeg []byte) error {
		notified = strings.Contains(text, "Motion on Mac camera")
		return nil
	}
	cam.SaveSnapshot = func(name string, jpeg []byte) (string, error) {
		saved = strings.HasPrefix(name, "mac-motion-") &&
			strings.HasSuffix(name, ".jpg")
		return "/tmp/" + name, nil
	}
	cam.Upload = func(name string, jpeg []byte) error {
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

func TestStaleCaptureExitCannotClearNewGeneration(t *testing.T) {
	cam := New()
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
	c := New()
	starts, stops := 0, 0
	c.AwakeStart = func() error { starts++; return nil }
	c.AwakeStop = func() error { stops++; return nil }
	// Preview alone does not hold the Mac awake.
	c.SetPreview(true)
	if starts != 0 || c.Status()["awakeHeld"] != false {
		t.Fatalf("preview held awake: starts=%d status=%v", starts, c.Status())
	}
	c.SetPreview(false)
	// Arm starts the hold (even if capture can't start in this VM).
	c.SetArmed(true)
	if starts != 1 || c.Status()["awakeHeld"] != true {
		t.Fatalf("arm didn't hold awake: starts=%d status=%v", starts, c.Status())
	}
	if c.Status()["awakeNote"] != awakeNoteText {
		t.Fatalf("awakeNote = %v", c.Status()["awakeNote"])
	}
	// Re-arm is idempotent; disarm releases exactly once.
	c.SetArmed(true)
	c.SetArmed(false)
	c.SetArmed(false)
	if starts != 1 || stops != 1 || c.Status()["awakeHeld"] != false {
		t.Fatalf("lifecycle starts=%d stops=%d status=%v", starts, stops, c.Status())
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
		if got, ok := ParseSensitivity(raw); !ok || got != want {
			t.Fatalf("ParseSensitivity(%q) = %q,%v", raw, got, ok)
		}
	}
	for _, raw := range []string{"", "bogus", "med", "2"} {
		if _, ok := ParseSensitivity(raw); ok {
			t.Fatalf("ParseSensitivity(%q) should fail", raw)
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

// P1 regression: disarming while device enumeration is paused
// must invalidate the pending startup so ffmpeg never launches.
func TestDisarmDuringEnumerationNeverLaunches(t *testing.T) {
	cam := New()
	cam.AwakeStart = func() error { return nil }
	cam.AwakeStop = func() error { return nil }
	cam.findFFmpegFn = func() string { return "/fake/ffmpeg" }
	entered := make(chan struct{})
	release := make(chan struct{})
	cam.enumerateFn = func(string) []videoDevice {
		close(entered)
		<-release // deterministic barrier, no sleeps
		return []videoDevice{{Index: 0, Name: "FaceTime"}}
	}
	launched := make(chan int, 1)
	cam.launchCaptureFn = func(_ string, _ int, gen int) { launched <- gen }

	armDone := make(chan string, 1)
	go func() { armDone <- cam.SetArmed(true) }()
	<-entered // enumeration in progress, startup pending

	cam.SetArmed(false) // disarm mid-enumeration
	close(release)
	if errText := <-armDone; errText != "" {
		t.Fatalf("arm returned error text %q", errText)
	}
	select {
	case gen := <-launched:
		t.Fatalf("ffmpeg launched (gen %d) after disarm during enumeration", gen)
	default:
	}
	st := cam.Status()
	if st["armed"] != false || st["running"] != false || st["starting"] != false {
		t.Fatalf("final state must be disarmed/stopped: %v", st)
	}
}

// Concurrent reconciles during a pending startup must not launch
// duplicate captures; a wanted startup launches exactly once.
func TestConcurrentReconcileSingleLaunch(t *testing.T) {
	cam := New()
	cam.AwakeStart = func() error { return nil }
	cam.AwakeStop = func() error { return nil }
	cam.findFFmpegFn = func() string { return "/fake/ffmpeg" }
	entered := make(chan struct{})
	release := make(chan struct{})
	var once sync.Once
	cam.enumerateFn = func(string) []videoDevice {
		once.Do(func() { close(entered) })
		<-release
		return []videoDevice{{Index: 0, Name: "FaceTime"}}
	}
	launches := 0
	var mu sync.Mutex
	cam.launchCaptureFn = func(_ string, _ int, _ int) {
		mu.Lock()
		launches++
		mu.Unlock()
	}
	done := make(chan struct{})
	go func() { cam.SetArmed(true); close(done) }()
	<-entered
	// Extra reconciles while startup is pending: no duplicates.
	cam.SetPreview(true)
	cam.reconcile()
	close(release)
	<-done
	mu.Lock()
	defer mu.Unlock()
	if launches != 1 {
		t.Fatalf("launches = %d, want exactly 1", launches)
	}
}

// Launch-race regression: a disarm (or stale generation) landing
// before runCapture's final lifecycle check must prevent ffmpeg
// from starting at all.
func TestDisarmBeforeLaunchCheckNeverStarts(t *testing.T) {
	for _, tc := range []struct {
		name  string
		setup func(cam *Camera) int
	}{
		{"disarmed", func(cam *Camera) int {
			cam.armed = true
			cam.starting = true
			cam.gen = 5
			cam.SetArmed(false) // invalidates gen, clears starting
			return 5
		}},
		{"stale generation", func(cam *Camera) int {
			cam.armed = true
			cam.starting = true
			cam.gen = 6
			return 5 // superseded generation
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cam := New()
			cam.AwakeStart = func() error { return nil }
			cam.AwakeStop = func() error { return nil }
			gen := tc.setup(cam)
			starts := 0
			cam.startCmdFn = func(cmd *exec.Cmd) error {
				starts++
				return errors.New("must not be called")
			}
			frames, _ := cam.runCapture("/fake/ffmpeg", []string{"-i", "0:none"}, gen)
			if starts != 0 || frames != 0 {
				t.Fatalf("starts=%d frames=%d, want 0/0", starts, frames)
			}
			if cam.cmd != nil || cam.running {
				t.Fatalf("stale launch registered a process: cmd=%v running=%v", cam.cmd, cam.running)
			}
		})
	}
}

// Launch-race regression: the lifecycle mutex is held across the
// final check, cmd.Start(), and c.cmd registration, so a disarm
// issued during process startup cannot interleave — it blocks,
// then stopCapture kills the just-registered process.
func TestDisarmCannotInterleaveLaunchRegistration(t *testing.T) {
	cam := New()
	cam.AwakeStart = func() error { return nil }
	cam.AwakeStop = func() error { return nil }
	cam.armed = true
	cam.starting = true
	cam.gen = 1
	disarmDone := make(chan struct{})
	cam.startCmdFn = func(cmd *exec.Cmd) error {
		if cam.mu.TryLock() {
			cam.mu.Unlock()
			t.Error("lifecycle mutex not held during cmd.Start()")
		}
		// Disarm while startup is inside Start(): it must wait
		// for registration, then kill the registered process.
		go func() {
			cam.SetArmed(false)
			close(disarmDone)
		}()
		return cmd.Start()
	}
	frames, _ := cam.runCapture("/bin/sleep", []string{"30"}, 1)
	<-disarmDone
	if frames != 0 {
		t.Fatalf("frames=%d, want 0", frames)
	}
	st := cam.Status()
	if st["armed"] != false || st["running"] != false || st["starting"] != false {
		t.Fatalf("final state must be disarmed/stopped: %v", st)
	}
	cam.mu.Lock()
	defer cam.mu.Unlock()
	if cam.cmd != nil {
		t.Fatal("disarm after registration left c.cmd set (orphaned process)")
	}
}

// Failed ffmpeg startup must not wedge starting/running, and a
// subsequent valid arm must start capture successfully.
func TestFailedLaunchRecoversAndRearmStarts(t *testing.T) {
	cam := New()
	cam.AwakeStart = func() error { return nil }
	cam.AwakeStop = func() error { return nil }
	cam.armed = true
	cam.starting = true
	cam.gen = 1
	cam.captureLoop("/nonexistent/ffmpeg-xyz", 0, 1)
	st := cam.Status()
	if st["running"] != false || st["starting"] != false {
		t.Fatalf("failed launch wedged lifecycle: %v", st)
	}
	if st["lastError"] == "" {
		t.Fatal("failed launch left no error reporting")
	}

	// Re-arm: a fresh generation starts and registers, then a
	// disarm kills exactly that process.
	cam.mu.Lock()
	cam.starting = true
	cam.gen++
	gen := cam.gen
	cam.mu.Unlock()
	started := make(chan struct{})
	cam.startCmdFn = func(cmd *exec.Cmd) error {
		err := cmd.Start()
		close(started)
		return err
	}
	done := make(chan struct{})
	go func() {
		cam.runCapture("/bin/sleep", []string{"30"}, gen)
		close(done)
	}()
	<-started
	cam.SetArmed(false)
	<-done
	st = cam.Status()
	if st["armed"] != false || st["running"] != false || st["starting"] != false {
		t.Fatalf("re-arm/disarm final state wrong: %v", st)
	}
}
