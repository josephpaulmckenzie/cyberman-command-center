package main

// Mac-as-camera (v1.3): the MacBook webcam watches the room.
//
// Capture route: Go stdlib only + no cgo/macOS SDK in the build VM,
// so frames come from an external ffmpeg (AVFoundation input)
// streaming MJPEG to stdout at ~6 fps (v1.8.8, raised from 2 so
// motion video clips are watchable; motion sampling itself stays
// throttled to 400ms — see captureAttempts). ffmpeg is detected at
// runtime — PATH first, then the usual install locations including
// MacPorts (/opt/local/bin, Joseph's setup). If it is missing the
// card shows exact install instructions instead of failing silently.
//
// Motion: same mean-normalized frame-diff idea as the phone
// (32x24 gray grid, 2 consecutive hits, 60s alert cooldown). On
// motion: snapshot saved under ~/.cyberman-command-center/snapshots,
// best-effort upload to CybermanServer /files/, and an alert via
// the phone's POST /api/notify so the watch buzzes with the photo.
//
// macOS shows the green camera light the whole time capture runs,
// and the first arm may prompt for Camera permission
// (System Settings -> Privacy & Security -> Camera).

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/jpeg"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// ffmpegSetupText is shown when ffmpeg is not found. MacPorts first:
// that is Joseph's package manager (no Homebrew on his Mac).
const ffmpegSetupText = "ffmpeg not found — the Mac camera needs it. " +
	"Install with MacPorts: sudo port install ffmpeg " +
	"(that puts it at /opt/local/bin/ffmpeg), then arm again. " +
	"If you use Homebrew instead: brew install ffmpeg."

var ffmpegExtraPaths = []string{
	"/opt/local/bin/ffmpeg",    // MacPorts
	"/opt/homebrew/bin/ffmpeg", // Homebrew (Apple Silicon)
	"/usr/local/bin/ffmpeg",    // Homebrew (Intel) / manual
}

// findFFmpeg locates ffmpeg via PATH, then known install dirs.
// lookPath/stat are injected for tests.
func findFFmpeg(lookPath func(string) (string, error),
	stat func(string) (os.FileInfo, error)) string {
	if p, err := lookPath("ffmpeg"); err == nil && p != "" {
		return p
	}
	for _, p := range ffmpegExtraPaths {
		if fi, err := stat(p); err == nil && !fi.IsDir() {
			return p
		}
	}
	return ""
}

type videoDevice struct {
	Index int
	Name  string
}

var avDeviceLine = regexp.MustCompile(`\[(\d+)\]\s+(.+?)\s*$`)

// parseAVFoundationDevices extracts the video device list from
// `ffmpeg -f avfoundation -list_devices true -i ""` stderr.
func parseAVFoundationDevices(stderr string) []videoDevice {
	var out []videoDevice
	inVideo := false
	for _, line := range strings.Split(stderr, "\n") {
		if strings.Contains(line, "AVFoundation video devices") {
			inVideo = true
			continue
		}
		if strings.Contains(line, "AVFoundation audio devices") {
			break
		}
		if !inVideo {
			continue
		}
		m := avDeviceLine.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		idx, err := strconv.Atoi(m[1])
		if err != nil {
			continue
		}
		out = append(out, videoDevice{Index: idx, Name: m[2]})
	}
	return out
}

// jpegFrameSplitter splits an MJPEG byte stream (concatenated JPEGs)
// into complete frames as chunks arrive.
type jpegFrameSplitter struct {
	buf []byte
}

func (s *jpegFrameSplitter) feed(chunk []byte) [][]byte {
	s.buf = append(s.buf, chunk...)
	var frames [][]byte
	for {
		start := bytes.Index(s.buf, []byte{0xFF, 0xD8})
		if start < 0 {
			// Keep a trailing 0xFF: it may be half of the next SOI.
			if n := len(s.buf); n > 0 && s.buf[n-1] == 0xFF {
				s.buf = s.buf[n-1:]
			} else {
				s.buf = s.buf[:0]
			}
			return frames
		}
		if start > 0 {
			s.buf = s.buf[start:]
		}
		end := bytes.Index(s.buf[2:], []byte{0xFF, 0xD9})
		if end < 0 {
			// Incomplete frame; guard against unbounded growth.
			if len(s.buf) > 8<<20 {
				s.buf = s.buf[:0]
			}
			return frames
		}
		frameEnd := 2 + end + 2
		frame := make([]byte, frameEnd)
		copy(frame, s.buf[:frameEnd])
		frames = append(frames, frame)
		s.buf = s.buf[frameEnd:]
	}
}

// --- motion diff (mirrors phone MotionLogic) ---

const (
	macGridW = 32
	macGridH = 24
)

// grayGrid downsamples an image to a 32x24 mean-brightness grid.
func grayGrid(img image.Image) []int {
	b := img.Bounds()
	grid := make([]int, macGridW*macGridH)
	counts := make([]int, macGridW*macGridH)
	for y := b.Min.Y; y < b.Max.Y; y += 2 {
		gy := (y - b.Min.Y) * macGridH / maxInt(1, b.Dy())
		if gy >= macGridH {
			gy = macGridH - 1
		}
		for x := b.Min.X; x < b.Max.X; x += 2 {
			gx := (x - b.Min.X) * macGridW / maxInt(1, b.Dx())
			if gx >= macGridW {
				gx = macGridW - 1
			}
			r, g, bl, _ := img.At(x, y).RGBA()
			luma := (299*int(r>>8) + 587*int(g>>8) + 114*int(bl>>8)) / 1000
			grid[gy*macGridW+gx] += luma
			counts[gy*macGridW+gx]++
		}
	}
	for i := range grid {
		if counts[i] > 0 {
			grid[i] /= counts[i]
		}
	}
	return grid
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

// changedFraction: fraction of cells whose brightness moved by more
// than pixelDelta after removing the global mean shift (so lights
// switching on/off do not read as motion).
func changedFraction(prev, cur []int, pixelDelta int) float64 {
	if len(prev) == 0 || len(prev) != len(cur) {
		return 0
	}
	sum := 0
	for i := range prev {
		sum += cur[i] - prev[i]
	}
	meanShift := float64(sum) / float64(len(prev))
	changed := 0
	for i := range prev {
		d := float64(cur[i]-prev[i]) - meanShift
		if d > float64(pixelDelta) || d < -float64(pixelDelta) {
			changed++
		}
	}
	return float64(changed) / float64(len(prev))
}

// Motion sensitivity (v1.8.7): same thresholds as the phone's
// Sensitivity enum (CybermanWatch SecurityCamera.kt) —
// low 40/0.06, medium 28/0.025, high 18/0.01. Medium is exactly
// the old hardcoded behavior, so the default changes nothing.
func parseSensitivity(raw string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "low", "medium", "high":
		return strings.ToLower(strings.TrimSpace(raw)), true
	}
	return "", false
}

func sensitivityThresholds(sens string) (pixelDelta int, fraction float64) {
	switch sens {
	case "low":
		return 40, 0.06
	case "high":
		return 18, 0.01
	default: // medium
		return 28, 0.025
	}
}

func isMotionWith(prev, cur []int, sens string) bool {
	delta, fraction := sensitivityThresholds(sens)
	return changedFraction(prev, cur, delta) >= fraction
}

func isMotion(prev, cur []int) bool {
	// Medium sensitivity, matching the phone default.
	return isMotionWith(prev, cur, "medium")
}

// motionGate: 2 consecutive motion samples to alert, 60s cooldown.
type motionGate struct {
	cooldownMs int64
	needed     int
	consec     int
	lastAlert  int64
}

func (g *motionGate) feed(motion bool, nowMs int64) bool {
	if !motion {
		g.consec = 0
		return false
	}
	g.consec++
	if g.consec < g.needed {
		return false
	}
	if g.lastAlert != 0 && nowMs-g.lastAlert < g.cooldownMs {
		g.consec = 0
		return false
	}
	g.consec = 0
	g.lastAlert = nowMs
	return true
}

// --- camera controller ---

type macCamera struct {
	mu sync.Mutex

	armed   bool // motion alerts on
	preview bool // live preview wanted (local UI)
	// sensitivity: low|medium|high (v1.8.7, persisted in
	// settings, applied live in processFrame).
	sensitivity string
	// captureMode: photo|photo_video|video (v1.8.8, persisted
	// in settings). Default photo_video.
	captureMode string
	// In-progress motion clip (v1.8.8): rec buffers frames in
	// processFrame; encoding counts clips being encoded/uploaded
	// after buffering stops. status recording = either is live.
	rec           *clipRecording
	encoding      int
	lastVideoNote string
	clipDuration  time.Duration // tests shorten; 0 = clipSeconds
	clipFPSVal    int           // tests override; 0 = clipFPS
	// LAN preview session (v1.8.2, phone dashboard live view):
	// auto-expires so a phone that vanishes can't hold the Mac
	// camera (and green light) on forever.
	lanPreview      bool
	lanPreviewUntil time.Time
	lanPreviewGen   int
	lanPreviewTTL   time.Duration // tests shorten
	running         bool          // ffmpeg capture process alive

	ffmpegPath string
	deviceIdx  int
	deviceName string

	lastFrame  []byte
	frameAt    time.Time
	frameSeq   int64
	lastMotion time.Time
	alertCount int
	lastError  string
	lastNote   string

	cmd    *exec.Cmd
	gen    int // capture generation; stale readers check it
	gate   motionGate
	prev   []int
	lastSm time.Time

	// Idle-sleep assertion while armed (v1.6.1): caffeinate -i
	// keeps the system awake so capture/motion keep running, but
	// the display may still sleep (no -d). Released on disarm;
	// caffeinate -w <our pid> also ends it if this process exits.
	awakeHeld  bool
	awakeCmd   *exec.Cmd
	awakeStart func() error // fakes in tests
	awakeStop  func()

	// injected side effects (wired in newServer; fakes in tests)
	notify       func(text string, jpeg []byte) error
	saveSnapshot func(name string, jpeg []byte) (string, error)
	upload       func(name string, data []byte) error
	devicePref   func() int
	// encodeClip writes the mp4 for buffered frames (fake in
	// tests); nil = encodeClipFFmpeg with the capture ffmpeg.
	encodeClip func(ffmpeg string, frames [][]byte, fps int, outPath string) error
	// clipDir is where clips/thumbnails/retention live;
	// nil = snapshotsDir (same dir saveSnapshotLocal uses).
	clipDir func() string
}

func newMacCamera() *macCamera {
	return &macCamera{
		deviceIdx:   -1,
		sensitivity: "medium",
		captureMode: capturePhotoVideo,
		gate:        motionGate{cooldownMs: 60_000, needed: 2},
	}
}

func (c *macCamera) status() map[string]any {
	if c == nil {
		return map[string]any{"armed": false, "running": false,
			"sensitivity": "medium", "captureMode": capturePhotoVideo,
			"recording": false, "lastVideoNote": ""}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	st := map[string]any{
		"armed":         c.armed,
		"preview":       c.preview || c.lanPreview,
		"lanPreview":    c.lanPreview,
		"running":       c.running,
		"ffmpegPath":    c.ffmpegPath,
		"deviceIndex":   c.deviceIdx,
		"deviceName":    c.deviceName,
		"frameSeq":      c.frameSeq,
		"alertCount":    c.alertCount,
		"lastError":     c.lastError,
		"lastNote":      c.lastNote,
		"awakeHeld":     c.awakeHeld,
		"sensitivity":   c.sensitivityLocked(),
		"captureMode":   c.captureModeLocked(),
		"recording":     c.rec != nil || c.encoding > 0,
		"lastVideoNote": c.lastVideoNote,
	}
	if c.awakeHeld {
		st["awakeNote"] = awakeNoteText
	}
	if c.lanPreview && !c.lanPreviewUntil.IsZero() {
		st["previewExpiresAtMs"] = c.lanPreviewUntil.UnixMilli()
	}
	if !c.frameAt.IsZero() {
		st["frameAtMs"] = c.frameAt.UnixMilli()
	}
	if !c.lastMotion.IsZero() {
		st["lastMotionAtMs"] = c.lastMotion.UnixMilli()
	}
	return st
}

// setArmed / setPreview toggle intent and reconcile the capture
// process. Returns an error string to show Joseph, or "".
func (c *macCamera) setArmed(on bool) string {
	c.mu.Lock()
	c.armed = on
	if on {
		c.prev = nil
		c.gate = motionGate{cooldownMs: 60_000, needed: 2}
	}
	c.mu.Unlock()
	if !on {
		// Disarm during recording: finalize the partial clip
		// (>= ~2s of frames) or discard it with a note.
		c.finalizeRecordingAsync("disarmed")
	}
	return c.reconcile()
}

// captureModeLocked: stored value or the photo_video default.
// Caller holds c.mu.
func (c *macCamera) captureModeLocked() string {
	if v, ok := parseCaptureMode(c.captureMode); ok {
		return v
	}
	return capturePhotoVideo
}

// setCaptureMode applies live (v1.8.8): the next motion alert
// uses the new mode. A clip already recording finishes under the
// mode it started with; the motion gate/cooldown is untouched.
// Caller validates + persists (handler). Invalid is ignored.
func (c *macCamera) setCaptureMode(mode string) {
	v, ok := parseCaptureMode(mode)
	if !ok {
		return
	}
	c.mu.Lock()
	c.captureMode = v
	c.mu.Unlock()
}

// sensitivityLocked: stored value or medium. Caller holds c.mu,
// except status() which already does.
func (c *macCamera) sensitivityLocked() string {
	if v, ok := parseSensitivity(c.sensitivity); ok {
		return v
	}
	return "medium"
}

// setSensitivity applies live (v1.8.7): next sampled frame uses
// the new thresholds; gate/prev reset so a half-counted alert
// under the old setting cannot fire under the new one. Caller
// validates + persists (handler). Invalid values are ignored.
func (c *macCamera) setSensitivity(sens string) {
	v, ok := parseSensitivity(sens)
	if !ok {
		return
	}
	c.mu.Lock()
	c.sensitivity = v
	c.prev = nil
	c.gate = motionGate{cooldownMs: 60_000, needed: 2}
	c.mu.Unlock()
}

func (c *macCamera) setPreview(on bool) string {
	c.mu.Lock()
	c.preview = on
	c.mu.Unlock()
	return c.reconcile()
}

const defaultLanPreviewTTL = 90 * time.Second

// setLanPreview starts/stops a phone live-view session. Starting
// (or re-starting) arms a timer that stops it after the TTL unless
// the phone keeps renewing by fetching frames (touchLanPreview).
func (c *macCamera) setLanPreview(on bool) string {
	c.mu.Lock()
	c.lanPreview = on
	c.lanPreviewGen++
	gen := c.lanPreviewGen
	ttl := c.lanPreviewTTL
	if ttl <= 0 {
		ttl = defaultLanPreviewTTL
	}
	if on {
		c.lanPreviewUntil = time.Now().Add(ttl)
	} else {
		c.lanPreviewUntil = time.Time{}
	}
	c.mu.Unlock()
	if on {
		time.AfterFunc(ttl, func() { c.expireLanPreview(gen) })
	}
	return c.reconcile()
}

func (c *macCamera) expireLanPreview(gen int) {
	c.mu.Lock()
	if gen != c.lanPreviewGen || !c.lanPreview {
		c.mu.Unlock()
		return
	}
	if time.Now().Before(c.lanPreviewUntil) {
		// Renewed by frame fetches; re-check at the new deadline.
		wait := time.Until(c.lanPreviewUntil)
		c.mu.Unlock()
		time.AfterFunc(wait, func() { c.expireLanPreview(gen) })
		return
	}
	c.lanPreview = false
	c.lanPreviewUntil = time.Time{}
	c.mu.Unlock()
	_ = c.reconcile()
}

// touchLanPreview extends a live session while frames are fetched.
func (c *macCamera) touchLanPreview() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.lanPreview {
		return
	}
	ttl := c.lanPreviewTTL
	if ttl <= 0 {
		ttl = defaultLanPreviewTTL
	}
	c.lanPreviewUntil = time.Now().Add(ttl)
}

const awakeNoteText = "Mac kept awake while armed; screen can sleep"

// syncAwakeLocked starts/stops the idle-sleep assertion to match
// armed intent. Caller must NOT hold c.mu (process spawn).
func (c *macCamera) syncAwake() {
	c.mu.Lock()
	want := c.armed
	held := c.awakeHeld
	c.mu.Unlock()
	if want && !held {
		start := c.awakeStart
		if start == nil {
			start = c.startCaffeinate
		}
		if err := start(); err != nil {
			c.mu.Lock()
			c.lastError = "couldn't keep Mac awake (caffeinate): " + err.Error()
			c.mu.Unlock()
			return
		}
		c.mu.Lock()
		c.awakeHeld = true
		c.mu.Unlock()
	}
	if !want && held {
		stop := c.awakeStop
		if stop == nil {
			stop = c.stopCaffeinate
		}
		stop()
		c.mu.Lock()
		c.awakeHeld = false
		c.mu.Unlock()
	}
}

// startCaffeinate runs `caffeinate -i -w <pid>`: prevent idle
// system sleep only (display may sleep), auto-exit with us.
func (c *macCamera) startCaffeinate() error {
	cmd := exec.Command("caffeinate", "-i", "-w",
		strconv.Itoa(os.Getpid()))
	if err := cmd.Start(); err != nil {
		return err
	}
	c.mu.Lock()
	c.awakeCmd = cmd
	c.mu.Unlock()
	go func() { _ = cmd.Wait() }() // reap
	return nil
}

func (c *macCamera) stopCaffeinate() {
	c.mu.Lock()
	cmd := c.awakeCmd
	c.awakeCmd = nil
	c.mu.Unlock()
	if cmd != nil && cmd.Process != nil {
		_ = cmd.Process.Kill()
	}
}

func (c *macCamera) reconcile() string {
	c.syncAwake()
	c.mu.Lock()
	want := c.armed || c.preview || c.lanPreview
	running := c.running
	c.mu.Unlock()
	if want && !running {
		return c.startCapture()
	}
	if !want && running {
		c.stopCapture()
	}
	return ""
}

func (c *macCamera) startCapture() string {
	ffmpeg := findFFmpeg(exec.LookPath, os.Stat)
	if ffmpeg == "" {
		c.mu.Lock()
		c.lastError = ffmpegSetupText
		c.mu.Unlock()
		return ffmpegSetupText
	}
	devices := listDevices(ffmpeg)
	pref := 0
	if c.devicePref != nil {
		pref = c.devicePref()
	}
	dev := videoDevice{Index: pref, Name: ""}
	for _, d := range devices {
		if d.Index == pref {
			dev = d
			break
		}
	}
	if len(devices) > 0 && dev.Name == "" {
		// Preferred index not present: use the first real device.
		dev = devices[0]
	}

	c.mu.Lock()
	// A second reconcile may have passed its "not running" check
	// before the first FFmpeg process registered itself. Invalidate
	// the old generation and kill any process it already published.
	oldCmd := c.cmd
	c.cmd = nil
	c.running = false
	c.ffmpegPath = ffmpeg
	c.deviceIdx = dev.Index
	c.deviceName = dev.Name
	c.gen++
	gen := c.gen
	c.mu.Unlock()
	if oldCmd != nil && oldCmd.Process != nil {
		_ = oldCmd.Process.Kill()
	}

	go c.captureLoop(ffmpeg, dev.Index, gen)
	return ""
}

func listDevices(ffmpeg string) []videoDevice {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, ffmpeg,
		"-hide_banner", "-f", "avfoundation", "-list_devices", "true",
		"-i", "")
	out, _ := cmd.CombinedOutput() // exits nonzero by design
	return parseAVFoundationDevices(string(out))
}

// captureAttempts: FaceTime HD cameras often support ONLY
// 1280x720@30 (Joseph's, verified 2026-12-14) and reject 640x480
// outright, so try the native mode first and scale down in filter.
//
// v1.8.8 fps=6 (was 2): motion clips encode from this same frame
// stream, and 2fps video is a slideshow. Cost is bounded —
// 640px-wide MJPEG at 6fps is a few hundred KB/s through the pipe
// and modest ffmpeg encode load on the Intel MacBook; Go-side,
// frames are only stored (lastFrame / clip buffer), and motion
// detection still JPEG-decodes at most one frame per 400ms. The
// camera/green light behavior is unchanged.
func captureAttempts(input string) [][]string {
	return [][]string{
		{"-hide_banner", "-loglevel", "error", "-f", "avfoundation",
			"-framerate", "30", "-video_size", "1280x720", "-i", input,
			"-vf", "fps=6,scale=640:-2", "-f", "image2pipe",
			"-vcodec", "mjpeg", "-q:v", "5", "-"},
		{"-hide_banner", "-loglevel", "error", "-f", "avfoundation",
			"-framerate", "30", "-video_size", "640x480", "-i", input,
			"-vf", "fps=6", "-f", "image2pipe", "-vcodec", "mjpeg",
			"-q:v", "5", "-"},
		{"-hide_banner", "-loglevel", "error", "-f", "avfoundation",
			"-i", input,
			"-vf", "fps=6,scale=640:-2", "-f", "image2pipe",
			"-vcodec", "mjpeg", "-q:v", "5", "-"},
	}
}

// captureLoop runs ffmpeg MJPEG -> stdout, retrying once with looser
// format args if the strict attempt dies before producing a frame
// (webcams disagree about supported size/framerate combos).
func (c *macCamera) captureLoop(ffmpeg string, deviceIdx, gen int) {
	input := fmt.Sprintf("%d:none", deviceIdx)
	attempts := captureAttempts(input)
	for i, args := range attempts {
		frames, errText := c.runCapture(ffmpeg, args, gen)
		if frames > 0 {
			// A stale generation must never clear the running state
			// or finalize a recording owned by a newer capture.
			streamError := "Mac camera stream ended"
			if errText != "" {
				streamError += ": " + errText
			}
			current, want := c.captureEnded(gen, streamError)
			if current && want {
				c.finalizeRecordingAsyncForGeneration(gen, "capture stopped")
			}
			return
		}
		if i == len(attempts)-1 {
			c.captureEnded(gen, captureErrorText(errText))
			return
		}
		// No frames on this attempt: try the looser args, unless
		// Joseph disarmed meanwhile.
		c.mu.Lock()
		want := (c.armed || c.preview || c.lanPreview) && gen == c.gen
		c.mu.Unlock()
		if !want {
			return
		}
	}
}

func ternary(cond bool, a, b string) string {
	if cond {
		return a
	}
	return b
}

func captureErrorText(stderrTail string) string {
	low := strings.ToLower(stderrTail)
	if strings.Contains(low, "not authorized") ||
		strings.Contains(low, "permission") ||
		strings.Contains(low, "access denied") {
		return "macOS denied camera access. Open System Settings -> " +
			"Privacy & Security -> Camera, allow it, then arm again."
	}
	if stderrTail != "" {
		return "Mac camera failed to start: " + stderrTail
	}
	return "Mac camera failed to start (no frames from ffmpeg). " +
		"Check System Settings -> Privacy & Security -> Camera, " +
		"and that no other app is holding the webcam."
}

// captureEnded updates lifecycle state only when gen still owns the
// camera. It returns (current generation, still wanted).
func (c *macCamera) captureEnded(gen int, errText string) (bool, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if gen != c.gen {
		return false, false
	}
	c.running = false
	c.cmd = nil
	want := c.armed || c.preview || c.lanPreview
	if want && errText != "" && c.lastError == "" {
		c.lastError = errText
	}
	return true, want
}

// finalizeRecordingAsyncForGeneration prevents a stale capture loop
// from detaching a clip that belongs to a newer capture generation.
func (c *macCamera) finalizeRecordingAsyncForGeneration(gen int, reason string) {
	c.mu.Lock()
	if gen != c.gen || c.rec == nil {
		c.mu.Unlock()
		return
	}
	rec := c.rec
	c.rec = nil
	if rec.timer != nil {
		rec.timer.Stop()
	}
	c.encoding++
	c.mu.Unlock()
	go c.finishRecording(rec, reason)
}

// runCapture spawns one ffmpeg attempt and pumps frames until it
// exits or is killed. Returns frames seen + stderr tail.
func (c *macCamera) runCapture(ffmpeg string, args []string, gen int) (int, string) {
	cmd := exec.Command(ffmpeg, args...)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return 0, err.Error()
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return 0, err.Error()
	}
	c.mu.Lock()
	if gen != c.gen {
		c.mu.Unlock()
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		return 0, ""
	}
	c.cmd = cmd
	c.running = true
	c.lastError = ""
	c.mu.Unlock()

	splitter := &jpegFrameSplitter{}
	buf := make([]byte, 64*1024)
	frames := 0
	for {
		n, rerr := stdout.Read(buf)
		if n > 0 {
			for _, frame := range splitter.feed(buf[:n]) {
				frames++
				c.processFrame(frame, time.Now())
			}
		}
		if rerr != nil {
			break
		}
	}
	_ = cmd.Wait()
	tail := strings.TrimSpace(stderr.String())
	if len(tail) > 300 {
		tail = tail[len(tail)-300:]
	}
	return frames, tail
}

func (c *macCamera) stopCapture() {
	c.mu.Lock()
	c.gen++ // invalidate the running loop
	cmd := c.cmd
	c.cmd = nil
	c.running = false
	c.mu.Unlock()
	if cmd != nil && cmd.Process != nil {
		_ = cmd.Process.Kill()
	}
}

// motionEvent is one fired alert: the snapshot frame, when, the
// capture mode it fired under, and its clip recording (nil in
// photo mode).
type motionEvent struct {
	frame []byte
	now   time.Time
	mode  string
	base  string // mac-motion-STAMP
	rec   *clipRecording
}

// processFrame stores the latest frame, buffers it into an
// in-progress clip, and, while armed, runs throttled motion
// detection (400ms sampling, unchanged by the fps=6 stream).
// Alert side effects run async so a slow phone/server never
// stalls the frame pump; clip buffering starts synchronously so
// the alert frame is the clip's first frame.
func (c *macCamera) processFrame(jpegBytes []byte, now time.Time) {
	c.mu.Lock()
	c.lastFrame = jpegBytes
	c.frameAt = now
	c.frameSeq++
	if c.rec != nil {
		// Bound the buffer even if the finalize timer is late:
		// ~2s past the nominal clip length, then stop appending.
		maxFrames := c.rec.fps * (clipSeconds + 2)
		if len(c.rec.frames) < maxFrames {
			c.rec.frames = append(c.rec.frames, jpegBytes)
		}
	}
	armed := c.armed
	sample := armed && now.Sub(c.lastSm) >= 400*time.Millisecond
	if sample {
		c.lastSm = now
	}
	c.mu.Unlock()
	if !sample {
		return
	}
	img, err := jpeg.Decode(bytes.NewReader(jpegBytes))
	if err != nil {
		return
	}
	grid := grayGrid(img)
	c.mu.Lock()
	prev := c.prev
	c.prev = grid
	if prev == nil {
		c.mu.Unlock()
		return // baseline frame only
	}
	alert := c.gate.feed(
		isMotionWith(prev, grid, c.sensitivityLocked()),
		now.UnixMilli())
	var ev *motionEvent
	if alert {
		c.lastMotion = now
		c.alertCount++
		ev = &motionEvent{
			frame: jpegBytes, now: now,
			mode: c.captureModeLocked(),
			base: "mac-motion-" + now.Format("20060102-150405"),
		}
		if ev.mode != capturePhoto && c.rec == nil {
			ev.rec = c.startRecordingLocked(ev)
		}
	}
	c.mu.Unlock()
	if ev != nil {
		go c.fireAlert(ev)
	}
}

// startRecordingLocked begins buffering a clip; caller holds
// c.mu. The 60s gate cooldown guarantees no second alert (hence
// no second recording) can start while this one runs.
func (c *macCamera) startRecordingLocked(ev *motionEvent) *clipRecording {
	fps := c.clipFPSVal
	if fps <= 0 {
		fps = clipFPS
	}
	dur := c.clipDuration
	if dur <= 0 {
		dur = clipSeconds * time.Second
	}
	rec := &clipRecording{
		base: ev.base, mode: ev.mode, started: ev.now, fps: fps,
		frames: [][]byte{ev.frame},
	}
	c.rec = rec
	c.lastVideoNote = fmt.Sprintf("recording %ds video clip %s…",
		clipSeconds, rec.mp4Name())
	rec.timer = time.AfterFunc(dur, func() {
		c.finalizeRecordingAsync("complete")
	})
	return rec
}

// detachRecording stops buffering and hands the clip to the
// finisher. Returns nil when nothing is recording.
func (c *macCamera) detachRecording() *clipRecording {
	c.mu.Lock()
	defer c.mu.Unlock()
	rec := c.rec
	if rec == nil {
		return nil
	}
	c.rec = nil
	if rec.timer != nil {
		rec.timer.Stop()
	}
	c.encoding++
	return rec
}

// finalizeRecordingAsync encodes/uploads the buffered clip off
// the caller's goroutine (timer, disarm, capture-stream end).
func (c *macCamera) finalizeRecordingAsync(reason string) {
	if rec := c.detachRecording(); rec != nil {
		go c.finishRecording(rec, reason)
	}
}

// finalizeRecordingSync is the testable synchronous form.
func (c *macCamera) finalizeRecordingSync(reason string) bool {
	rec := c.detachRecording()
	if rec == nil {
		return false
	}
	c.finishRecording(rec, reason)
	return true
}

func (c *macCamera) clipDirPath() string {
	if c.clipDir != nil {
		return c.clipDir()
	}
	return snapshotsDir()
}

// finishRecording encodes the buffered frames to
// mac-motion-STAMP.mp4, runs retention, and best-effort uploads
// the clip to CybermanServer. Partial clips (disarm/stop) are
// kept only with >= ~2s of frames; shorter ones are discarded
// with an honest note (and their video-only thumbnail removed).
// Encode failure (e.g. ffmpeg without libx264) is reported in
// lastVideoNote/lastError; the snapshot/watch path already ran
// and is unaffected.
func (c *macCamera) finishRecording(rec *clipRecording, reason string) {
	// encoding counts buffering->encode only: status recording
	// clears once the clip is on disk, even if the best-effort
	// server upload below is still running.
	encodingDone := false
	doneEncoding := func() {
		if encodingDone {
			return
		}
		encodingDone = true
		c.mu.Lock()
		c.encoding--
		c.mu.Unlock()
	}
	defer doneEncoding()
	secs := rec.seconds()
	setNote := func(note string, isErr bool) {
		c.mu.Lock()
		c.lastVideoNote = note
		if isErr {
			c.lastError = note
		} else if strings.HasPrefix(c.lastError, "video clip failed") {
			c.lastError = "" // a later clip worked; drop stale error
		}
		c.mu.Unlock()
	}
	if reason != "complete" && secs < 2 {
		// Discard: remove the video-only thumbnail so it does
		// not linger as an orphan (it never lists as an alert).
		if rec.mode == captureVideo {
			_ = os.Remove(filepath.Join(c.clipDirPath(), rec.thumbName()))
		}
		setNote(fmt.Sprintf(
			"video clip discarded (%s after %.1fs — under 2s of frames)",
			reason, secs), false)
		return
	}
	dir := c.clipDirPath()
	outPath := filepath.Join(dir, rec.mp4Name())
	encode := c.encodeClip
	if encode == nil {
		encode = encodeClipFFmpeg
	}
	c.mu.Lock()
	ffmpeg := c.ffmpegPath
	c.mu.Unlock()
	if ffmpeg == "" {
		ffmpeg = findFFmpeg(exec.LookPath, os.Stat)
	}
	if err := encode(ffmpeg, rec.frames, rec.fps, outPath); err != nil {
		if rec.mode == captureVideo {
			_ = os.Remove(filepath.Join(dir, rec.thumbName()))
		}
		setNote("video clip failed: "+err.Error(), true)
		return
	}
	partial := ""
	if reason != "complete" {
		partial = fmt.Sprintf(" (partial, %s)", reason)
	}
	note := fmt.Sprintf("video saved on Mac: %s (%.0fs%s)",
		outPath, secs, partial)
	if _, err := retainClips(dir, clipRetention); err != nil {
		note += "; clip retention failed: " + err.Error()
	}
	doneEncoding()
	setNote(note, false)
	// Best-effort upload after encode; never blocks the alert
	// (the watch already buzzed with the snapshot frame).
	if c.upload != nil {
		if data, err := os.ReadFile(outPath); err != nil {
			note += "; CybermanServer clip save failed (" + err.Error() + ")"
		} else if err := c.upload(rec.mp4Name(), data); err != nil {
			note += "; CybermanServer clip save failed (" + err.Error() + ")"
		} else {
			note += "; saved to CybermanServer /files/" + rec.mp4Name()
		}
	}
	setNote(note, false)
}

// fireAlert runs the immediate motion side effects per capture
// mode (v1.8.8):
//   - photo / photo_video: save the jpg on the Mac and upload it
//     to CybermanServer (best effort), buzz the watch with it.
//   - video: no photo alert item is saved or uploaded; the frame
//     is kept locally only as mac-motion-STAMP-thumb.jpg (the
//     clip's thumbnail, never a standalone alert) and the watch
//     still buzzes with the snapshot frame.
//
// The clip itself (photo_video/video) was already buffering from
// processFrame and finalizes on its own timer.
func (c *macCamera) fireAlert(ev *motionEvent) {
	jpegBytes, now := ev.frame, ev.now
	notes := []string{}
	if ev.mode == captureVideo {
		if c.saveSnapshot != nil {
			thumb := ev.base + "-thumb.jpg"
			if _, err := c.saveSnapshot(thumb, jpegBytes); err != nil {
				notes = append(notes,
					"Mac thumbnail save failed: "+err.Error())
			}
		}
		notes = append(notes, fmt.Sprintf(
			"recording %ds video clip %s.mp4", clipSeconds, ev.base))
	} else {
		name := ev.base + ".jpg"
		if c.saveSnapshot != nil {
			if path, err := c.saveSnapshot(name, jpegBytes); err == nil {
				notes = append(notes, "saved on Mac: "+path)
			} else {
				notes = append(notes, "Mac save failed: "+err.Error())
			}
		}
		if c.upload != nil {
			if err := c.upload(name, jpegBytes); err == nil {
				notes = append(notes,
					"saved to CybermanServer /files/"+name)
			} else {
				notes = append(notes,
					"CybermanServer save failed ("+err.Error()+")")
			}
		}
		if ev.mode == capturePhotoVideo {
			notes = append(notes, fmt.Sprintf(
				"recording %ds video clip %s.mp4", clipSeconds, ev.base))
		}
	}
	text := "📹 Motion on Mac camera — " + now.Format("3:04:05 PM")
	if len(notes) > 0 {
		text += "\n" + strings.Join(notes, "\n")
	}
	note := strings.Join(notes, "; ")
	if c.notify != nil {
		if err := c.notify(text, jpegBytes); err != nil {
			note += ternary(note != "", "; ", "") +
				"watch alert failed: " + err.Error()
		} else {
			note += ternary(note != "", "; ", "") + "watch alerted"
		}
	}
	c.mu.Lock()
	c.lastNote = note
	c.mu.Unlock()
}

func (c *macCamera) frame() ([]byte, int64, time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.lastFrame, c.frameSeq, c.frameAt
}

// --- side-effect implementations (wired to settings) ---

func snapshotsDir() string {
	return filepath.Join(configDir(), "snapshots")
}

func saveSnapshotLocal(name string, jpegBytes []byte) (string, error) {
	dir := snapshotsDir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, jpegBytes, 0o600); err != nil {
		return "", err
	}
	return path, nil
}

// uploadToServer posts a snapshot or video clip to
// CybermanServer /files/upload (multipart field "file", same API
// the phone uses). Clips get a longer timeout than snapshots.
func (s *server) uploadToServer(name string, data []byte) error {
	st := s.settings.get()
	if strings.TrimSpace(st.ServerHost) == "" {
		return fmt.Errorf("CybermanServer host not set in Settings")
	}
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	part, err := mw.CreateFormFile("file", name)
	if err != nil {
		return err
	}
	if _, err := part.Write(data); err != nil {
		return err
	}
	_ = mw.Close()
	url := fmt.Sprintf("http://%s:%d/files/upload", st.ServerHost, st.ServerPort)
	timeout := 15 * time.Second
	if strings.HasSuffix(strings.ToLower(name), ".mp4") || len(data) > 1<<20 {
		timeout = 60 * time.Second
	}
	client := &http.Client{Timeout: timeout}
	req, err := http.NewRequest(http.MethodPost, url, &body)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("server returned %d", resp.StatusCode)
	}
	return nil
}

// notifyPhone forwards an alert to the paired Telegram chat through
// the phone API, so it buzzes the watch.
func (s *server) notifyPhone(text string, jpegBytes []byte) error {
	st := s.settings.get()
	if strings.TrimSpace(st.PhoneHost) == "" || st.PhoneToken == "" {
		return fmt.Errorf("phone IP/token not set in Settings")
	}
	client := newClient(st.PhoneHost, st.PhonePort, st.PhoneToken)
	client.hc = &http.Client{Timeout: 20 * time.Second}
	_, err := client.post("/api/notify", map[string]any{
		"text":        text,
		"caption":     text,
		"photoBase64": base64.StdEncoding.EncodeToString(jpegBytes),
	})
	return err
}

// --- UI handlers (localhost only, like the rest of Command Center) ---

func (s *server) handleMacCameraStatus(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, map[string]any{"ok": true, "macCamera": s.macCam.status()})
}

func decodeOn(r *http.Request) bool {
	var req struct {
		On    *bool `json:"on"`
		Armed *bool `json:"armed"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	if req.On != nil {
		return *req.On
	}
	if req.Armed != nil {
		return *req.Armed
	}
	return true
}

func (s *server) handleMacCameraArm(w http.ResponseWriter, r *http.Request) {
	errText := s.macCam.setArmed(decodeOn(r))
	writeJSON(w, 200, map[string]any{
		"ok": errText == "", "error": errText,
		"macCamera": s.macCam.status(),
	})
}

// handleMacCameraSensitivity (v1.8.7): POST
// {"sensitivity":"low|medium|high"} from the local UI or the LAN
// endpoint (phone dashboard). Strict validation — bogus/missing
// is 400 and changes nothing. Persists to settings (0600) so it
// survives restart, then applies live.
func (s *server) handleMacCameraSensitivity(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, 405, map[string]any{
			"ok": false, "error": "POST only"})
		return
	}
	var req struct {
		Sensitivity string `json:"sensitivity"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	sens, ok := parseSensitivity(req.Sensitivity)
	if !ok {
		writeJSON(w, 400, map[string]any{
			"ok":    false,
			"error": `sensitivity must be "low", "medium", or "high"`})
		return
	}
	if s.settings != nil {
		if err := s.settings.setMacCameraSensitivity(sens); err != nil {
			writeJSON(w, 500, map[string]any{
				"ok":    false,
				"error": "couldn't save sensitivity: " + err.Error()})
			return
		}
	}
	s.macCam.setSensitivity(sens)
	writeJSON(w, 200, map[string]any{
		"ok": true, "macCamera": s.macCam.status(),
	})
}

// handleMacCameraCaptureMode (v1.8.8): POST
// {"captureMode":"photo|photo_video|video"} from the local UI or
// the LAN endpoint (phone dashboard). Strict validation —
// bogus/missing is 400 and changes nothing. Persists to settings
// (0600) so it survives restart, then applies live (next alert).
func (s *server) handleMacCameraCaptureMode(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, 405, map[string]any{
			"ok": false, "error": "POST only"})
		return
	}
	var req struct {
		CaptureMode string `json:"captureMode"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	mode, ok := parseCaptureMode(req.CaptureMode)
	if !ok {
		writeJSON(w, 400, map[string]any{
			"ok":    false,
			"error": `captureMode must be "photo", "photo_video", or "video"`})
		return
	}
	if s.settings != nil {
		if err := s.settings.setMacCameraCaptureMode(mode); err != nil {
			writeJSON(w, 500, map[string]any{
				"ok":    false,
				"error": "couldn't save capture mode: " + err.Error()})
			return
		}
	}
	s.macCam.setCaptureMode(mode)
	writeJSON(w, 200, map[string]any{
		"ok": true, "macCamera": s.macCam.status(),
	})
}

func (s *server) handleMacCameraPreview(w http.ResponseWriter, r *http.Request) {
	errText := s.macCam.setPreview(decodeOn(r))
	writeJSON(w, 200, map[string]any{
		"ok": errText == "", "error": errText,
		"macCamera": s.macCam.status(),
	})
}

func (s *server) handleMacCameraFrame(w http.ResponseWriter, r *http.Request) {
	frame, seq, at := s.macCam.frame()
	if frame == nil {
		writeJSON(w, 200, map[string]any{
			"ok": false, "error": "no frame yet — arm or start live view",
			"macCamera": s.macCam.status(),
		})
		return
	}
	writeJSON(w, 200, map[string]any{
		"ok":          true,
		"frameBase64": base64.StdEncoding.EncodeToString(frame),
		"frameSeq":    seq,
		"frameAtMs":   at.UnixMilli(),
		"macCamera":   s.macCam.status(),
	})
}

// LAN preview handlers (v1.8.2): phone dashboard live view.
func (s *server) handleLanMacCameraPreview(w http.ResponseWriter, r *http.Request) {
	errText := s.macCam.setLanPreview(decodeOn(r))
	writeJSON(w, 200, map[string]any{
		"ok": errText == "", "error": errText,
		"macCamera": s.macCam.status(),
	})
}

func (s *server) handleLanMacCameraFrame(w http.ResponseWriter, r *http.Request) {
	s.macCam.touchLanPreview()
	s.handleMacCameraFrame(w, r)
}

func (s *server) handleMacCameraSnapshot(w http.ResponseWriter, r *http.Request) {
	frame, _, _ := s.macCam.frame()
	if frame == nil {
		writeJSON(w, 200, map[string]any{
			"ok": false, "error": "no frame yet — arm or start live view"})
		return
	}
	name := "mac-snapshot-" + time.Now().Format("20060102-150405") + ".jpg"
	path, err := saveSnapshotLocal(name, frame)
	if err != nil {
		writeJSON(w, 200, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	writeJSON(w, 200, map[string]any{
		"ok": true, "savedTo": path, "name": name,
		"frameBase64": base64.StdEncoding.EncodeToString(frame),
	})
}
