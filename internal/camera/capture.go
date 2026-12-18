package camera

// Capture modes + motion video clips (v1.8.8). Wire values are
// shared with CybermanWatch (Android): "photo" | "photo_video" |
// "video", labels Photo | Photo+Video | Video, default
// photo_video, persisted per camera (Mac: config.json via
// settings.go; phone: on the phone).
//
// On motion the snapshot + watch buzz happen immediately in every
// mode. photo_video/video additionally buffer the MJPEG frames
// already streaming from ffmpeg for ~12s and encode them to
// mac-motion-STAMP.mp4 (H.264, no audio) by piping the JPEGs back
// through ffmpeg (image2pipe -> libx264). No second camera open,
// no extra capture process. The 60s motion-gate cooldown is
// untouched, so a recording can never retrigger itself.

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const (
	capturePhoto      = "photo"
	capturePhotoVideo = "photo_video"
	captureVideo      = "video"

	// ClipSeconds is the nominal motion-clip length; alert JSON
	// reports durationSec=12 for Mac clips (protocol).
	ClipSeconds = 12
	// clipFPS matches the raised capture rate in captureAttempts
	// (fps=6, up from 2 in v1.8.8 for smoother clips; motion
	// sampling stays throttled to 400ms in processFrame).
	clipFPS = 6
	// ClipRetention keeps the newest 50 Mac mp4 clips.
	ClipRetention = 50
)

// ParseCaptureMode validates a wire value strictly (case/space
// tolerant like ParseSensitivity, nothing else).
func ParseCaptureMode(raw string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case capturePhoto, capturePhotoVideo, captureVideo:
		return strings.ToLower(strings.TrimSpace(raw)), true
	}
	return "", false
}

func CaptureModeLabel(mode string) string {
	switch mode {
	case capturePhoto:
		return "Photo"
	case captureVideo:
		return "Video"
	default:
		return "Photo+Video"
	}
}

// clipRecording buffers frames for one in-progress clip. Frames
// are the exact JPEG bytes from the capture stream (splitter
// copies), appended in processFrame while recording.
type clipRecording struct {
	base    string // mac-motion-STAMP (no extension)
	mode    string
	started time.Time
	fps     int
	frames  [][]byte
	timer   *time.Timer
}

func (r *clipRecording) mp4Name() string   { return r.base + ".mp4" }
func (r *clipRecording) photoName() string { return r.base + ".jpg" }
func (r *clipRecording) thumbName() string { return r.base + "-thumb.jpg" }

// seconds estimates buffered clip length from frame count.
func (r *clipRecording) seconds() float64 {
	if r.fps <= 0 {
		return 0
	}
	return float64(len(r.frames)) / float64(r.fps)
}

// clipEncodeArgs: MJPEG frames on stdin -> H.264 mp4, no audio,
// yuv420p (browser/phone friendly), faststart so playback can
// start before a full download. Output is a real file (seekable),
// which +faststart requires; encodeClipFFmpeg writes a hidden
// temp file and renames, so a half-encoded clip never lists.
func clipEncodeArgs(fps int, outPath string) []string {
	if fps <= 0 {
		fps = clipFPS
	}
	return []string{
		"-hide_banner", "-loglevel", "error",
		"-f", "image2pipe", "-framerate", fmt.Sprint(fps),
		"-vcodec", "mjpeg", "-i", "-",
		"-an",
		"-vf", "scale=trunc(iw/2)*2:trunc(ih/2)*2",
		"-c:v", "libx264", "-preset", "veryfast", "-crf", "24",
		"-pix_fmt", "yuv420p", "-r", fmt.Sprint(fps),
		"-movflags", "+faststart",
		// Explicit format: the temp output name ends in .tmp,
		// so ffmpeg cannot infer mp4 from the extension.
		"-f", "mp4", "-y", outPath,
	}
}

// encodeClipFFmpeg pipes buffered JPEG frames through ffmpeg to
// outPath (via hidden temp + rename). A missing libx264 (or any
// ffmpeg failure) returns the stderr tail so the note can say
// exactly what happened; the snapshot path is unaffected.
func encodeClipFFmpeg(ffmpeg string, frames [][]byte, fps int, outPath string) error {
	if ffmpeg == "" {
		return fmt.Errorf("ffmpeg not found — %s", ffmpegSetupText)
	}
	if len(frames) == 0 {
		return fmt.Errorf("no frames buffered")
	}
	dir := filepath.Dir(outPath)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		return err
	}
	tmp := filepath.Join(dir, "."+filepath.Base(outPath)+".tmp")
	cmd := exec.Command(ffmpeg, clipEncodeArgs(fps, tmp)...)
	var stdin bytes.Buffer
	for _, f := range frames {
		stdin.Write(f)
	}
	cmd.Stdin = &stdin
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		_ = os.Remove(tmp)
		tail := strings.TrimSpace(stderr.String())
		if len(tail) > 300 {
			tail = tail[len(tail)-300:]
		}
		if tail != "" {
			return fmt.Errorf("ffmpeg encode failed: %s", tail)
		}
		return fmt.Errorf("ffmpeg encode failed: %w", err)
	}
	if err := os.Chmod(tmp, 0o600); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, outPath); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

// RetainClips keeps the newest keep mac-motion-*.mp4 clips in
// dir, deleting older clips and their -thumb.jpg thumbnails only.
// A paired photo jpg (same stem) is never deleted — it stays as a
// photo alert. Non-Mac mp4s and symlinks are left alone.
// Returns how many clips were deleted.
func RetainClips(dir string, keep int) (int, error) {
	if keep < 0 {
		keep = 0
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return 0, nil
		}
		return 0, err
	}
	type clip struct {
		name string
		mod  time.Time
	}
	var clips []clip
	for _, e := range entries {
		name := e.Name()
		if !strings.HasPrefix(name, "mac-motion-") ||
			!strings.HasSuffix(strings.ToLower(name), ".mp4") {
			continue
		}
		info, err := os.Lstat(filepath.Join(dir, name))
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		clips = append(clips, clip{name, info.ModTime()})
	}
	sort.Slice(clips, func(i, j int) bool {
		if !clips[i].mod.Equal(clips[j].mod) {
			return clips[i].mod.After(clips[j].mod) // newest first
		}
		return clips[i].name > clips[j].name
	})
	deleted := 0
	var firstErr error
	for _, c := range clips[minInt(keep, len(clips)):] {
		if err := os.Remove(filepath.Join(dir, c.name)); err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		deleted++
		stem := strings.TrimSuffix(c.name, filepath.Ext(c.name))
		_ = os.Remove(filepath.Join(dir, stem+"-thumb.jpg"))
	}
	return deleted, firstErr
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}
