package app

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"strings"
	"time"

	"cyberman-command-center/internal/apiclient"
	"cyberman-command-center/internal/camera"
)

// uploadToServer posts a snapshot or video clip to
// CybermanServer /files/upload (multipart field "file", same API
// the phone uses). Clips get a longer timeout than snapshots.
func (s *server) uploadToServer(name string, data []byte) error {
	st := s.settings.Get()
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
	st := s.settings.Get()
	if strings.TrimSpace(st.PhoneHost) == "" || st.PhoneToken == "" {
		return fmt.Errorf("phone IP/token not set in Settings")
	}
	client := apiclient.NewTimeout(st.PhoneHost, st.PhonePort, st.PhoneToken, 20*time.Second)
	_, err := client.Post("/api/notify", map[string]any{
		"text":        text,
		"caption":     text,
		"photoBase64": base64.StdEncoding.EncodeToString(jpegBytes),
	})
	return err
}

// --- UI handlers (localhost only, like the rest of Command Center) ---

func (s *server) handleMacCameraStatus(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, map[string]any{"ok": true, "macCamera": s.macCam.Status()})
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
	errText := s.macCam.SetArmed(decodeOn(r))
	writeJSON(w, 200, map[string]any{
		"ok": errText == "", "error": errText,
		"macCamera": s.macCam.Status(),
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
	sens, ok := camera.ParseSensitivity(req.Sensitivity)
	if !ok {
		writeJSON(w, 400, map[string]any{
			"ok":    false,
			"error": `sensitivity must be "low", "medium", or "high"`})
		return
	}
	if s.settings != nil {
		if err := s.settings.SetMacCameraSensitivity(sens); err != nil {
			writeJSON(w, 500, map[string]any{
				"ok":    false,
				"error": "couldn't save sensitivity: " + err.Error()})
			return
		}
	}
	s.macCam.SetSensitivity(sens)
	writeJSON(w, 200, map[string]any{
		"ok": true, "macCamera": s.macCam.Status(),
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
	mode, ok := camera.ParseCaptureMode(req.CaptureMode)
	if !ok {
		writeJSON(w, 400, map[string]any{
			"ok":    false,
			"error": `captureMode must be "photo", "photo_video", or "video"`})
		return
	}
	if s.settings != nil {
		if err := s.settings.SetMacCameraCaptureMode(mode); err != nil {
			writeJSON(w, 500, map[string]any{
				"ok":    false,
				"error": "couldn't save capture mode: " + err.Error()})
			return
		}
	}
	s.macCam.SetCaptureMode(mode)
	writeJSON(w, 200, map[string]any{
		"ok": true, "macCamera": s.macCam.Status(),
	})
}

func (s *server) handleMacCameraPreview(w http.ResponseWriter, r *http.Request) {
	errText := s.macCam.SetPreview(decodeOn(r))
	writeJSON(w, 200, map[string]any{
		"ok": errText == "", "error": errText,
		"macCamera": s.macCam.Status(),
	})
}

func (s *server) handleMacCameraFrame(w http.ResponseWriter, r *http.Request) {
	frame, seq, at := s.macCam.Frame()
	if frame == nil {
		writeJSON(w, 200, map[string]any{
			"ok": false, "error": "no frame yet — arm or start live view",
			"macCamera": s.macCam.Status(),
		})
		return
	}
	writeJSON(w, 200, map[string]any{
		"ok":          true,
		"frameBase64": base64.StdEncoding.EncodeToString(frame),
		"frameSeq":    seq,
		"frameAtMs":   at.UnixMilli(),
		"macCamera":   s.macCam.Status(),
	})
}

// LAN preview handlers (v1.8.2): phone dashboard live view.
func (s *server) handleLanMacCameraPreview(w http.ResponseWriter, r *http.Request) {
	errText := s.macCam.SetLanPreview(decodeOn(r))
	writeJSON(w, 200, map[string]any{
		"ok": errText == "", "error": errText,
		"macCamera": s.macCam.Status(),
	})
}

func (s *server) handleLanMacCameraFrame(w http.ResponseWriter, r *http.Request) {
	s.macCam.TouchLanPreview()
	s.handleMacCameraFrame(w, r)
}

func (s *server) handleMacCameraSnapshot(w http.ResponseWriter, r *http.Request) {
	frame, _, _ := s.macCam.Frame()
	if frame == nil {
		writeJSON(w, 200, map[string]any{
			"ok": false, "error": "no frame yet — arm or start live view"})
		return
	}
	name := "mac-snapshot-" + time.Now().Format("20060102-150405") + ".jpg"
	path, err := camera.SaveSnapshotLocal(name, frame)
	if err != nil {
		writeJSON(w, 200, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	writeJSON(w, 200, map[string]any{
		"ok": true, "savedTo": path, "name": name,
		"frameBase64": base64.StdEncoding.EncodeToString(frame),
	})
}
