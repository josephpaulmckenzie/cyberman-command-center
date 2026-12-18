// Package config persists Command Center settings.
package config

import (
	"bytes"
	"cyberman-command-center/internal/securefile"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"unicode"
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
	ServerHost string `json:"serverHost"` // iPhone CybermanServer
	ServerPort int    `json:"serverPort"` // 8000
	// Bearer token for CybermanServer v5 auth, sent as
	// Authorization on every CybermanServer request. Empty =
	// legacy pre-v5 server with no auth (header omitted).
	ServerToken     string `json:"serverToken,omitempty"`
	MacCameraDevice int    `json:"macCameraDevice"`
	// v1.8.7 Mac camera motion sensitivity: low|medium|high.
	MacCameraSensitivity string `json:"macCameraSensitivity"`
	// v1.8.8 Mac camera capture mode:
	// photo|photo_video|video (default photo_video).
	MacCameraCaptureMode string `json:"macCameraCaptureMode"`
	// Optional SHA-256 certificate fingerprints (hex, colons ok) for
	// TLS-pinned connections to the phone API / CybermanMac agent.
	// When set, apiclient uses HTTPS and rejects any other cert.
	// Empty = legacy plain HTTP to those two servers (they do not
	// offer TLS yet); the LAN camera listener is always TLS.
	PhoneTLSFingerprint string `json:"phoneTlsFingerprint,omitempty"`
	MacTLSFingerprint   string `json:"macTlsFingerprint,omitempty"`
	// Same, for CybermanServer (iPhone, v5+). Empty = legacy
	// HTTP to a pre-v5 server (see README).
	ServerTLSFingerprint string `json:"serverTlsFingerprint,omitempty"`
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
	// Tighten an existing config (it holds tokens) and its parent
	// directory before reading; fail safely if we cannot.
	if err := securefile.SecureExisting(path); err != nil {
		return nil, fmt.Errorf("secure settings: %w", err)
	}
	st := &Store{path: path, s: defaultSettings()}
	data, err := os.ReadFile(path)
	if err == nil {
		dec := json.NewDecoder(bytes.NewReader(data))
		if err := dec.Decode(&st.s); err != nil {
			return nil, fmt.Errorf("decode settings %q: %w", path, err)
		}
		var extra any
		if err := dec.Decode(&extra); err != io.EOF {
			return nil, fmt.Errorf("decode settings %q: trailing data", path)
		}
		st.s = st.s.withDefaults()
		if err := st.s.validate(); err != nil {
			return nil, fmt.Errorf("invalid settings %q: %w", path, err)
		}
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

// Update merges non-empty fields into a candidate copy, validates
// it, persists it, and only then swaps it in. A failed validation
// or write leaves the previous settings active in memory and on
// disk. Token fields only change when a new non-empty value is
// supplied (UI never echoes stored tokens back).
func (st *Store) Update(in Settings) error {
	st.mu.Lock()
	defer st.mu.Unlock()
	cand := st.s
	if strings.TrimSpace(in.PhoneHost) != "" {
		cand.PhoneHost = strings.TrimSpace(in.PhoneHost)
	}
	if in.PhonePort != 0 {
		cand.PhonePort = in.PhonePort
	}
	if in.PhoneToken != "" {
		cand.PhoneToken = in.PhoneToken
	}
	if strings.TrimSpace(in.MacHost) != "" {
		cand.MacHost = strings.TrimSpace(in.MacHost)
	}
	if in.MacPort != 0 {
		cand.MacPort = in.MacPort
	}
	if in.MacToken != "" {
		cand.MacToken = in.MacToken
	}
	if in.UIPort != 0 {
		cand.UIPort = in.UIPort
	}
	if strings.TrimSpace(in.ServerHost) != "" {
		cand.ServerHost = strings.TrimSpace(in.ServerHost)
	}
	if in.ServerPort != 0 {
		cand.ServerPort = in.ServerPort
	}
	if in.ServerToken != "" {
		cand.ServerToken = in.ServerToken
	}
	if in.MacCameraDevice >= 0 {
		cand.MacCameraDevice = in.MacCameraDevice
	}
	// Only a valid sensitivity replaces the stored one, so the
	// Settings form (which does not send it) cannot wipe it; a
	// non-empty invalid value is an error, not silently kept.
	if strings.TrimSpace(in.MacCameraSensitivity) != "" {
		v, ok := validSensitivity(in.MacCameraSensitivity)
		if !ok {
			return fmt.Errorf("macCameraSensitivity must be low, medium, or high")
		}
		cand.MacCameraSensitivity = v
	}
	if strings.TrimSpace(in.MacCameraCaptureMode) != "" {
		v, ok := validCaptureMode(in.MacCameraCaptureMode)
		if !ok {
			return fmt.Errorf("macCameraCaptureMode must be photo, photo_video, or video")
		}
		cand.MacCameraCaptureMode = v
	}
	if strings.TrimSpace(in.PhoneTLSFingerprint) != "" {
		cand.PhoneTLSFingerprint = NormalizeFingerprint(in.PhoneTLSFingerprint)
	}
	if strings.TrimSpace(in.MacTLSFingerprint) != "" {
		cand.MacTLSFingerprint = NormalizeFingerprint(in.MacTLSFingerprint)
	}
	if strings.TrimSpace(in.ServerTLSFingerprint) != "" {
		cand.ServerTLSFingerprint = NormalizeFingerprint(in.ServerTLSFingerprint)
	}
	cand = cand.withDefaults()
	if err := cand.validate(); err != nil {
		return err
	}
	if err := st.writeLocked(cand); err != nil {
		return err
	}
	st.s = cand
	return nil
}

// writeLocked persists cand atomically at 0600 (parent 0700).
// Caller holds st.mu. It does not mutate st.s.
func (st *Store) writeLocked(cand Settings) error {
	data, err := json.MarshalIndent(cand, "", "  ")
	if err != nil {
		return err
	}
	return securefile.AtomicWrite(st.path, data)
}

// SetMacCameraSensitivity persists only the sensitivity (v1.8.7),
// transactionally: memory changes only after the write succeeds.
func (st *Store) SetMacCameraSensitivity(v string) error {
	sens, ok := validSensitivity(v)
	if !ok {
		return fmt.Errorf("macCameraSensitivity must be low, medium, or high")
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	cand := st.s
	cand.MacCameraSensitivity = sens
	cand = cand.withDefaults()
	if err := cand.validate(); err != nil {
		return err
	}
	if err := st.writeLocked(cand); err != nil {
		return err
	}
	st.s = cand
	return nil
}

// SetMacCameraCaptureMode persists only the capture mode (v1.8.8),
// transactionally.
func (st *Store) SetMacCameraCaptureMode(v string) error {
	mode, ok := validCaptureMode(v)
	if !ok {
		return fmt.Errorf("macCameraCaptureMode must be photo, photo_video, or video")
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	cand := st.s
	cand.MacCameraCaptureMode = mode
	cand = cand.withDefaults()
	if err := cand.validate(); err != nil {
		return err
	}
	if err := st.writeLocked(cand); err != nil {
		return err
	}
	st.s = cand
	return nil
}

// validate checks every field. Error messages name fields only —
// never token values.
func (s Settings) validate() error {
	for _, f := range []struct {
		name string
		port int
	}{
		{"phonePort", s.PhonePort}, {"macPort", s.MacPort},
		{"uiPort", s.UIPort}, {"serverPort", s.ServerPort},
	} {
		if f.port < 1 || f.port > 65535 {
			return fmt.Errorf("%s must be between 1 and 65535", f.name)
		}
	}
	for _, f := range []struct {
		name, host string
		required   bool
	}{
		{"phoneHost", s.PhoneHost, false},
		{"macHost", s.MacHost, true},
		{"serverHost", s.ServerHost, true},
	} {
		if err := validateHost(f.host, f.required); err != nil {
			return fmt.Errorf("%s: %w", f.name, err)
		}
	}
	for _, f := range []struct{ name, token string }{
		{"phoneToken", s.PhoneToken}, {"macToken", s.MacToken},
		{"serverToken", s.ServerToken},
	} {
		if len(f.token) > 1024 {
			return fmt.Errorf("%s is too long", f.name)
		}
		for _, r := range f.token {
			if unicode.IsSpace(r) || unicode.IsControl(r) {
				return fmt.Errorf("%s must not contain whitespace", f.name)
			}
		}
	}
	if s.MacCameraDevice < 0 || s.MacCameraDevice > 64 {
		return fmt.Errorf("macCameraDevice must be between 0 and 64")
	}
	if _, ok := validSensitivity(s.MacCameraSensitivity); !ok {
		return fmt.Errorf("macCameraSensitivity must be low, medium, or high")
	}
	if _, ok := validCaptureMode(s.MacCameraCaptureMode); !ok {
		return fmt.Errorf("macCameraCaptureMode must be photo, photo_video, or video")
	}
	for _, f := range []struct{ name, fp string }{
		{"phoneTlsFingerprint", s.PhoneTLSFingerprint},
		{"macTlsFingerprint", s.MacTLSFingerprint},
		{"serverTlsFingerprint", s.ServerTLSFingerprint},
	} {
		if f.fp != "" && !ValidFingerprint(f.fp) {
			return fmt.Errorf("%s must be a SHA-256 fingerprint (64 hex characters)", f.name)
		}
	}
	return nil
}

// validateHost accepts an IP literal or a plain hostname — no
// scheme, port, path, userinfo, or whitespace, so a settings value
// can never smuggle a different URL into a client base.
func validateHost(host string, required bool) error {
	host = strings.TrimSpace(host)
	if host == "" {
		if required {
			return fmt.Errorf("host is required")
		}
		return nil
	}
	if len(host) > 253 {
		return fmt.Errorf("invalid host %q", host)
	}
	// Bracketed IPv6 literal, e.g. [fd7a::1].
	if strings.HasPrefix(host, "[") && strings.HasSuffix(host, "]") {
		if ip := net.ParseIP(host[1 : len(host)-1]); ip != nil {
			return nil
		}
		return fmt.Errorf("invalid host %q", host)
	}
	if strings.ContainsAny(host, "/\\:?#@%_ \t\r\n") {
		return fmt.Errorf("invalid host %q", host)
	}
	if ip := net.ParseIP(host); ip != nil {
		return nil
	}
	for _, label := range strings.Split(strings.TrimSuffix(host, "."), ".") {
		if label == "" || len(label) > 63 ||
			strings.HasPrefix(label, "-") || strings.HasSuffix(label, "-") {
			return fmt.Errorf("invalid host %q", host)
		}
		for _, r := range label {
			if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' ||
				r >= '0' && r <= '9' || r == '-') {
				return fmt.Errorf("invalid host %q", host)
			}
		}
	}
	return nil
}

// NormalizeFingerprint strips colons/spaces and lowercases.
func NormalizeFingerprint(fp string) string {
	fp = strings.NewReplacer(":", "", " ", "", "\t", "").Replace(fp)
	return strings.ToLower(strings.TrimSpace(fp))
}

// ValidFingerprint reports whether fp is 32 bytes of hex.
func ValidFingerprint(fp string) bool {
	b, err := hex.DecodeString(NormalizeFingerprint(fp))
	return err == nil && len(b) == 32
}

// publicView is what the UI may see: tokens masked to set/unset.
func (s Settings) PublicView() map[string]any {
	return map[string]any{
		"phoneHost": s.PhoneHost, "phonePort": s.PhonePort, "phoneTokenSet": s.PhoneToken != "",
		"macHost": s.MacHost, "macPort": s.MacPort, "macTokenSet": s.MacToken != "",
		"uiPort":     s.UIPort,
		"serverHost": s.ServerHost, "serverPort": s.ServerPort,
		"serverTokenSet":       s.ServerToken != "",
		"macCameraDevice":      s.MacCameraDevice,
		"macCameraSensitivity": s.MacCameraSensitivity,
		"macCameraCaptureMode": s.MacCameraCaptureMode,
		"phoneTlsFingerprint":  s.PhoneTLSFingerprint,
		"macTlsFingerprint":    s.MacTLSFingerprint,
		"serverTlsFingerprint": s.ServerTLSFingerprint,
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
