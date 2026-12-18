package app

// v1.8.1 LAN Mac-camera endpoint for the CybermanWatch Android
// dashboard. The web UI stays localhost-only (127.0.0.1:8771); this
// separate listener on :8772 serves ONLY the Mac-camera routes
// (status/arm/preview/frame/sensitivity/capture-mode +
// camera-alerts list/image/video) and, since v1.8.9, the Mac
// website-video routes (/api/lan/video/mac[/status])
// below — no UI, no settings, no shell, no proxy.
//
// Auth: Bearer token = the CybermanMac pairing token, which the
// phone already holds (encrypted) and Command Center already stores
// in its settings. Compared in constant time. 10 failed attempts in
// a minute locks the endpoint for 5 minutes. Never port-forward.

import (
	"crypto/sha256"
	"crypto/subtle"
	"cyberman-command-center/internal/security"
	"fmt"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

const lanCameraPort = 8772

// listenLanCamera binds the LAN endpoint explicitly on IPv4
// 0.0.0.0 (v1.8.2 fix: on Joseph's Mac the listener showed up as
// IPv6-only in lsof, so his phone's IPv4 connection was refused).
// IPv6 [::] is added best-effort for dual-stack; IPv4 is required.
func listenLanCamera(port int) ([]net.Listener, error) {
	v4, err := net.Listen("tcp4", fmt.Sprintf("0.0.0.0:%d", port))
	if err != nil {
		return nil, err
	}
	listeners := []net.Listener{v4}
	if v6, err := net.Listen("tcp6",
		fmt.Sprintf("[::]:%d", port)); err == nil {
		listeners = append(listeners, v6)
	}
	return listeners, nil
}

type lanAuth struct {
	mu          sync.Mutex
	failures    []time.Time
	lockedUntil time.Time
	now         func() time.Time
}

func (a *lanAuth) check(token, presented string) (ok bool, locked bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	now := a.now()
	if now.Before(a.lockedUntil) {
		return false, true
	}
	expected := sha256.Sum256([]byte(token))
	received := sha256.Sum256([]byte(presented))
	if token != "" && presented != "" &&
		subtle.ConstantTimeCompare(expected[:], received[:]) == 1 {
		a.failures = nil
		return true, false
	}
	cutoff := now.Add(-time.Minute)
	kept := a.failures[:0]
	for _, t := range a.failures {
		if t.After(cutoff) {
			kept = append(kept, t)
		}
	}
	a.failures = append(kept, now)
	if len(a.failures) >= 10 {
		a.lockedUntil = now.Add(5 * time.Minute)
		a.failures = nil
		return false, true
	}
	return false, false
}

// lanMux builds the LAN-only mux: Mac camera + Mac website-video
// routes, nothing else.
func (s *server) lanMux() http.Handler {
	auth := &lanAuth{now: time.Now}
	guard := func(next http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			presented := strings.TrimSpace(
				strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
			ok, locked := auth.check(s.settings.Get().MacToken, presented)
			if locked {
				writeJSON(w, 429, map[string]any{
					"ok": false,
					"error": "too many failed attempts — locked " +
						"for 5 minutes"})
				return
			}
			if !ok {
				writeJSON(w, 401, map[string]any{
					"ok": false, "error": "unauthorized"})
				return
			}
			next(w, r)
		}
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/api/lan/maccamera/status",
		guard(security.MethodOnly(http.MethodGet, s.handleMacCameraStatus)))
	mux.HandleFunc("/api/lan/maccamera/preview",
		guard(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodPost {
				writeJSON(w, 405, map[string]any{
					"ok": false, "error": "POST only"})
				return
			}
			s.handleLanMacCameraPreview(w, r)
		}))
	mux.HandleFunc("/api/lan/maccamera/frame",
		guard(security.MethodOnly(http.MethodGet, s.handleLanMacCameraFrame)))
	mux.HandleFunc("/api/lan/camera/alerts",
		guard(security.MethodOnly(http.MethodGet, s.handleLanCameraAlerts)))
	mux.HandleFunc("/api/lan/camera/alert",
		guard(security.MethodOnly(http.MethodGet, s.handleLanCameraAlert)))
	mux.HandleFunc("/api/lan/maccamera/sensitivity",
		guard(security.MethodOnly(http.MethodPost, s.handleMacCameraSensitivity)))
	mux.HandleFunc("/api/lan/maccamera/capture-mode",
		guard(security.MethodOnly(http.MethodPost, s.handleMacCameraCaptureMode)))
	mux.HandleFunc("/api/lan/video/mac", guard(security.MethodOnly(http.MethodPost, s.handleMacVideo)))
	mux.HandleFunc("/api/lan/video/mac/status",
		guard(security.MethodOnly(http.MethodGet, s.handleMacVideoStatus)))
	mux.HandleFunc("/api/lan/maccamera/arm",
		guard(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodPost {
				writeJSON(w, 405, map[string]any{
					"ok": false, "error": "POST only"})
				return
			}
			s.handleMacCameraArm(w, r)
		}))
	return mux
}
