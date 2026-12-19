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

const (
	lanMaxFailures   = 10
	lanFailureWindow = time.Minute
	lanLockout       = 5 * time.Minute
	// Bounded memory: at most this many client entries are kept;
	// expired entries are pruned first, then the stalest entry is
	// evicted. A flood of source IPs cannot grow this without limit.
	lanMaxClients = 1024
)

type lanClientState struct {
	failures    []time.Time
	lockedUntil time.Time
	lastSeen    time.Time
}

// lanAuth rate-limits per client IP so one unauthenticated device
// cannot lock out the paired phone.
type lanAuth struct {
	mu      sync.Mutex
	clients map[string]*lanClientState
	now     func() time.Time
}

func newLanAuth() *lanAuth {
	return &lanAuth{clients: map[string]*lanClientState{}, now: time.Now}
}

// clientKey identifies a client by the TCP peer IP only.
// X-Forwarded-For and friends are deliberately ignored: on a LAN
// listener with no trusted proxy they are attacker-controlled and
// would let one device spoof its way around (or into) a lockout.
func clientKey(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	if ip := net.ParseIP(host); ip != nil {
		return ip.String()
	}
	return host
}

func (a *lanAuth) check(client, token, presented string) (ok bool, locked bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.clients == nil {
		a.clients = map[string]*lanClientState{}
	}
	now := a.now()
	a.pruneLocked(now)
	st, exists := a.clients[client]
	if !exists {
		if len(a.clients) >= lanMaxClients {
			a.evictStalestLocked()
		}
		st = &lanClientState{}
		a.clients[client] = st
	}
	st.lastSeen = now
	if now.Before(st.lockedUntil) {
		return false, true
	}
	expected := sha256.Sum256([]byte(token))
	received := sha256.Sum256([]byte(presented))
	if token != "" && presented != "" &&
		subtle.ConstantTimeCompare(expected[:], received[:]) == 1 {
		st.failures = nil
		return true, false
	}
	cutoff := now.Add(-lanFailureWindow)
	kept := st.failures[:0]
	for _, t := range st.failures {
		if t.After(cutoff) {
			kept = append(kept, t)
		}
	}
	st.failures = append(kept, now)
	if len(st.failures) >= lanMaxFailures {
		st.lockedUntil = now.Add(lanLockout)
		st.failures = nil
		return false, true
	}
	return false, false
}

// pruneLocked drops entries whose lockout and failure window have
// both expired.
func (a *lanAuth) pruneLocked(now time.Time) {
	for key, st := range a.clients {
		if now.After(st.lockedUntil) &&
			now.Sub(st.lastSeen) > lanFailureWindow+lanLockout {
			delete(a.clients, key)
		}
	}
}

func (a *lanAuth) evictStalestLocked() {
	var stalestKey string
	var stalest time.Time
	for key, st := range a.clients {
		if stalestKey == "" || st.lastSeen.Before(stalest) {
			stalestKey, stalest = key, st.lastSeen
		}
	}
	if stalestKey != "" {
		delete(a.clients, stalestKey)
	}
}

// lanMux builds the LAN-only mux: Mac camera + Mac website-video
// routes, nothing else.
func (s *server) lanMux() http.Handler {
	auth := newLanAuth()
	guard := func(next http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			presented := strings.TrimSpace(
				strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
			ok, locked := auth.check(clientKey(r), s.settings.Get().MacToken, presented)
			if locked {
				writeJSON(w, 429, map[string]any{
					"ok":    false,
					"error": "too many failed attempts — this device is locked out for 5 minutes"})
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
	mux.HandleFunc("/api/lan/camera/alert/delete",
		guard(security.MethodOnly(http.MethodPost, s.handleLanCameraAlertDelete)))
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
