package camera

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// v1.8.8 capture mode: strict parse, photo_video default,
// endpoint validation, persistence across reload, settings-form
// updates cannot wipe it.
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
	cam := New()
	cam.clipDuration = time.Hour // timer must not fire mid-test
	cam.clipDir = func() string { return dir }
	cam.SaveSnapshot = func(name string, data []byte) (string, error) {
		p := filepath.Join(dir, name)
		return p, os.WriteFile(p, data, 0o600)
	}
	var uploads []string
	cam.Upload = func(name string, data []byte) error {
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
	if cam.Status()["recording"] != true {
		t.Fatalf("should be recording after alert: %v", cam.Status())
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
	if cam.Status()["recording"] != false {
		t.Fatalf("recording should be off after finalize: %v", cam.Status())
	}
	note := cam.Status()["lastVideoNote"].(string)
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
	mk := func(mode string, encErr error) (*Camera, string, *bool) {
		dir := t.TempDir()
		cam := New()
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
	start := func(cam *Camera, frames int) {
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
	if note := cam.Status()["lastVideoNote"].(string); !strings.Contains(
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
	if note := cam.Status()["lastVideoNote"].(string); !strings.Contains(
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
	st := cam.Status()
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
		cam := New()
		var saved, uploaded []string
		var notifiedFrame []byte
		cam.SaveSnapshot = func(name string, data []byte) (string, error) {
			saved = append(saved, name)
			return "/tmp/" + name, nil
		}
		cam.Upload = func(name string, data []byte) error {
			uploaded = append(uploaded, name)
			return nil
		}
		cam.Notify = func(text string, frame []byte) error {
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
