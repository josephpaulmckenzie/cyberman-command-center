// Package config persists Command Center settings.
package config

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// Settings persisted at ~/.cyberman-command-center/config.json (0600).
// Tokens are secrets: never logged, never returned to the UI in full.
type Settings struct {
	PhoneHost  string `json:"phoneHost"` // Moto G LAN IP/hostname
	PhonePort  int    `json:"phonePort"` // CybermanWatch phone API (v1.9 spec)
	PhoneToken string `json:"phoneToken"`
	MacHost    string `json:"macHost"` // CybermanMac agent (usually 127.0.0.1)
	MacPort    int    `json:"macPort"` // 8765
	MacToken   string `json:"macToken"`
	UIPort     int    `json:"uiPort"` // local web UI port
	// v1.3 security cameras: CybermanServer snapshot upload target +
	// which AVFoundation video device is the Mac webcam.
	ServerHost      string `json:"serverHost"` // iPhone CybermanServer
	ServerPort      int    `json:"serverPort"` // 8000
	MacCameraDevice int    `json:"macCameraDevice"`
	// v1.8.7 Mac camera motion sensitivity: low|medium|high.
	MacCameraSensitivity string `json:"macCameraSensitivity"`
	// v1.8.8 Mac camera capture mode:
	// photo|photo_video|video (default photo_video).
	MacCameraCaptureMode string `json:"macCameraCaptureMode"`
}

func defaultSettings() Settings {
	return Settings{
		PhonePort: 8770, MacHost: "127.0.0.1", MacPort: 8765, UIPort: 8771,
		ServerHost: "192.168.254.82", ServerPort: 8000, MacCameraDevice: 0,
		MacCameraSensitivity: "medium", MacCameraCaptureMode: "photo_video",
	}
}

type Store struct {
	mu   sync.Mutex
	path string
	s    Settings
}

func Dir() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".cyberman-command-center")
}

func Load(path string) (*Store, error) {
	st := &Store{path: path, s: defaultSettings()}
	data, err := os.ReadFile(path)
	if err == nil {
		if err := json.Unmarshal(data, &st.s); err != nil {
			return nil, fmt.Errorf("decode settings %q: %w", path, err)
		}
		st.s = st.s.withDefaults()
	} else if !os.IsNotExist(err) {
		return nil, err
	}
	return st, nil
}

func (s Settings) withDefaults() Settings {
	d := defaultSettings()
	if s.PhonePort == 0 {
		s.PhonePort = d.PhonePort
	}
	if s.MacHost == "" {
		s.MacHost = d.MacHost
	}
	if s.MacPort == 0 {
		s.MacPort = d.MacPort
	}
	if s.UIPort == 0 {
		s.UIPort = d.UIPort
	}
	if s.ServerHost == "" {
		s.ServerHost = d.ServerHost
	}
	if s.ServerPort == 0 {
		s.ServerPort = d.ServerPort
	}
	if s.MacCameraDevice < 0 {
		s.MacCameraDevice = 0
	}
	if v, ok := validSensitivity(s.MacCameraSensitivity); ok {
		s.MacCameraSensitivity = v
	} else {
		s.MacCameraSensitivity = "medium"
	}
	if v, ok := validCaptureMode(s.MacCameraCaptureMode); ok {
		s.MacCameraCaptureMode = v
	} else {
		s.MacCameraCaptureMode = "photo_video"
	}
	return s
}

func (st *Store) Get() Settings {
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.s
}

// update merges non-empty fields; token fields only change when a new
// non-empty value is supplied (UI never echoes stored tokens back).
func (st *Store) Update(in Settings) error {
	st.mu.Lock()
	defer st.mu.Unlock()
	if strings.TrimSpace(in.PhoneHost) != "" {
		st.s.PhoneHost = strings.TrimSpace(in.PhoneHost)
	}
	if in.PhonePort != 0 {
		st.s.PhonePort = in.PhonePort
	}
	if in.PhoneToken != "" {
		st.s.PhoneToken = in.PhoneToken
	}
	if strings.TrimSpace(in.MacHost) != "" {
		st.s.MacHost = strings.TrimSpace(in.MacHost)
	}
	if in.MacPort != 0 {
		st.s.MacPort = in.MacPort
	}
	if in.MacToken != "" {
		st.s.MacToken = in.MacToken
	}
	if strings.TrimSpace(in.ServerHost) != "" {
		st.s.ServerHost = strings.TrimSpace(in.ServerHost)
	}
	if in.ServerPort != 0 {
		st.s.ServerPort = in.ServerPort
	}
	if in.MacCameraDevice >= 0 {
		st.s.MacCameraDevice = in.MacCameraDevice
	}
	// Only a valid sensitivity replaces the stored one, so the
	// Settings form (which does not send it) cannot wipe it.
	if v, ok := validSensitivity(in.MacCameraSensitivity); ok {
		st.s.MacCameraSensitivity = v
	}
	// Same for capture mode: only a valid value replaces it.
	if v, ok := validCaptureMode(in.MacCameraCaptureMode); ok {
		st.s.MacCameraCaptureMode = v
	}
	st.s = st.s.withDefaults()
	return st.writeLocked()
}

// writeLocked persists settings 0600. Caller holds st.mu.
func (st *Store) writeLocked() error {
	if err := os.MkdirAll(filepath.Dir(st.path), 0o700); err != nil {
		return err
	}
	if err := os.Chmod(filepath.Dir(st.path), 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(st.s, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(st.path), ".config-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)

	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, st.path); err != nil {
		return err
	}
	return os.Chmod(st.path, 0o600)
}

// setMacCameraSensitivity persists only the sensitivity (v1.8.7),
// leaving every other setting (tokens, device index) untouched.
func (st *Store) SetMacCameraSensitivity(v string) error {
	st.mu.Lock()
	defer st.mu.Unlock()
	st.s.MacCameraSensitivity = v
	st.s = st.s.withDefaults()
	return st.writeLocked()
}

// setMacCameraCaptureMode persists only the capture mode
// (v1.8.8), leaving every other setting untouched.
func (st *Store) SetMacCameraCaptureMode(v string) error {
	st.mu.Lock()
	defer st.mu.Unlock()
	st.s.MacCameraCaptureMode = v
	st.s = st.s.withDefaults()
	return st.writeLocked()
}

// publicView is what the UI may see: tokens masked to set/unset.
func (s Settings) PublicView() map[string]any {
	return map[string]any{
		"phoneHost": s.PhoneHost, "phonePort": s.PhonePort, "phoneTokenSet": s.PhoneToken != "",
		"macHost": s.MacHost, "macPort": s.MacPort, "macTokenSet": s.MacToken != "",
		"uiPort":     s.UIPort,
		"serverHost": s.ServerHost, "serverPort": s.ServerPort,
		"macCameraDevice":      s.MacCameraDevice,
		"macCameraSensitivity": s.MacCameraSensitivity,
		"macCameraCaptureMode": s.MacCameraCaptureMode,
	}
}

// validSensitivity / validCaptureMode mirror the wire values owned
// by internal/camera; duplicated here (10 lines) so config does not
// import camera (camera imports config for Dir — that would cycle).
func validSensitivity(raw string) (string, bool) {
	switch v := strings.ToLower(strings.TrimSpace(raw)); v {
	case "low", "medium", "high":
		return v, true
	}
	return "", false
}

func validCaptureMode(raw string) (string, bool) {
	switch v := strings.ToLower(strings.TrimSpace(raw)); v {
	case "photo", "photo_video", "video":
		return v, true
	}
	return "", false
}
