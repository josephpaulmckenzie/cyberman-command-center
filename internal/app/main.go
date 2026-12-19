// Cyberman Command Center — Mac-side control panel for phone/watch/lights.
//
// Pure-Go (stdlib only) so it cross-compiles to darwin/amd64 from any
// machine: serves a dark Cyberman web UI on 127.0.0.1 only, polls the
// CybermanMac agent (works today) and the CybermanWatch phone API
// (CybermanWatch v1.9 phone API, DESIGN.md) with graceful
// offline states. A native menu-bar shell needs cgo/Cocoa and must be
// built on a Mac — see DESIGN.md "Menu-bar shell".
package app

import (
	"context"
	"crypto/tls"
	"cyberman-command-center/internal/apiclient"
	"cyberman-command-center/internal/camera"
	"cyberman-command-center/internal/clipboard"
	"cyberman-command-center/internal/config"
	"cyberman-command-center/internal/music"
	"cyberman-command-center/internal/security"
	"cyberman-command-center/internal/system"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

type server struct {
	settings         *config.Store
	clips            *clipboard.Store
	macCam           *camera.Camera
	lyrics           *music.LyricsClient
	artwork          *music.ArtworkClient
	alertsDir        string        // snapshots dir override (tests); "" = ~/.cyberman-command-center/snapshots
	videoRun         osaRunner     // osascript runner override (tests); nil = real osascript
	videoGOOS        string        // GOOS override (tests); "" = runtime.GOOS
	videoPollSleep   func()        // poll delay override (tests); nil = 100ms
	lanFingerprint   string        // SHA-256 pin of the LAN TLS cert ("" until Run loads it)
	proxy            *proxyState   // isolated CybermanServer proxy origin (proxy_isolation.go)
	statusTimeout    time.Duration // overall /api/ui/status deadline (tests shorten); 0 = defaultStatusTimeout
	downloadGate     *downloadGate // shared large-download memory budget (download_integrity.go)
	downloadGateOnce sync.Once
}

func (s *server) phoneClient() *apiclient.Client {
	st := s.settings.Get()
	return apiclient.NewPinned(st.PhoneHost, st.PhonePort, st.PhoneToken, st.PhoneTLSFingerprint)
}
func (s *server) macClient() *apiclient.Client {
	st := s.settings.Get()
	return apiclient.NewPinned(st.MacHost, st.MacPort, st.MacToken, st.MacTLSFingerprint)
}

// macClients: configured host first, then this Mac's LAN IPv4s.
// The CybermanMac agent binds LAN/Tailscale addresses, NOT
// 127.0.0.1 (verified on Joseph's Mac 2026-12-14), so the old
// localhost default could never connect.
func (s *server) macClients() []*apiclient.Client {
	st := s.settings.Get()
	hosts := []string{strings.TrimSpace(st.MacHost)}
	if addrs, err := net.InterfaceAddrs(); err == nil {
		for _, a := range addrs {
			ipnet, ok := a.(*net.IPNet)
			if !ok || ipnet.IP.To4() == nil || ipnet.IP.IsLoopback() {
				continue
			}
			h := ipnet.IP.String()
			dup := false
			for _, x := range hosts {
				if x == h {
					dup = true
				}
			}
			if !dup {
				hosts = append(hosts, h)
			}
		}
	}
	// Bound probing: configured host + at most a few LAN
	// addresses, never an unbounded interface list.
	if len(hosts) > maxMacCandidates {
		hosts = hosts[:maxMacCandidates]
	}
	var out []*apiclient.Client
	for _, h := range hosts {
		if h != "" {
			out = append(out, apiclient.NewPinned(h, st.MacPort, st.MacToken, st.MacTLSFingerprint))
		}
	}
	return out
}

const maxMacCandidates = 4

func (s *server) macDo(method, path string, body any) (map[string]any, error) {
	return s.macDoContext(context.Background(), method, path, body, 0)
}

// macDoContext probes candidate Mac addresses sequentially (a
// POST must not be duplicated across hosts) under the caller's
// deadline; each candidate also gets a per-attempt cap when the
// caller set one via ctx. Cancellation stops further probing.
func (s *server) macDoContext(ctx context.Context, method, path string, body any, perAttempt time.Duration) (map[string]any, error) {
	var lastErr error
	for _, c := range s.macClients() {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		attemptCtx := ctx
		var attemptCancel context.CancelFunc
		if perAttempt > 0 {
			attemptCtx, attemptCancel = context.WithTimeout(ctx, perAttempt)
		}
		data, err := c.DoContext(attemptCtx, method, path, body)
		if attemptCancel != nil {
			attemptCancel()
		}
		if err == nil {
			return data, nil
		}
		lastErr = err
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if !strings.Contains(err.Error(), "unreachable") {
			return data, err // auth/HTTP errors: host answered, stop
		}
	}
	return nil, lastErr
}

// --- dashboard status collection (P2 reliability) ---

const defaultStatusTimeout = 6 * time.Second

type statusTask func(ctx context.Context) apiclient.Section

// collectStatusSections runs independent status sources
// concurrently with bounded parallelism under ctx's deadline.
// Sources that miss the deadline (or whose ctx is cancelled)
// return a partial "timed out" section instead of blocking the
// whole dashboard; reachable sources keep their exact shape.
func collectStatusSections(ctx context.Context, tasks map[string]statusTask, maxConcurrent int) map[string]apiclient.Section {
	if maxConcurrent <= 0 {
		maxConcurrent = 4
	}
	type result struct {
		name string
		sec  apiclient.Section
	}
	results := make(chan result, len(tasks))
	sem := make(chan struct{}, maxConcurrent)
	var wg sync.WaitGroup
	for name, task := range tasks {
		wg.Add(1)
		go func(name string, task statusTask) {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-ctx.Done():
				results <- result{name, apiclient.Section{Connected: false, Reason: "status check timed out"}}
				return
			}
			results <- result{name, task(ctx)}
		}(name, task)
	}
	go func() { wg.Wait(); close(results) }()
	out := make(map[string]apiclient.Section, len(tasks))
	for len(out) < len(tasks) {
		select {
		case r, ok := <-results:
			if !ok {
				return out
			}
			out[r.name] = r.sec
		case <-ctx.Done():
			for name := range tasks {
				if _, done := out[name]; !done {
					out[name] = apiclient.Section{Connected: false, Reason: "status check timed out — device may be offline"}
				}
			}
			return out
		}
	}
	return out
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

// noRedirect stops LAN HTTP clients following redirects (a
// redirect could bounce a request to a different host).
func noRedirect(_ *http.Request, _ []*http.Request) error {
	return http.ErrUseLastResponse
}

// jsonEOF reports whether dec has no trailing JSON value.
func jsonEOF(dec *json.Decoder) bool {
	var extra any
	return dec.Decode(&extra) == io.EOF
}

// decodeStrictJSON reads one JSON object with a size cap, unknown
// fields rejected, and no trailing data. Returns false (after
// writing a 400) on any failure.
func decodeStrictJSON(w http.ResponseWriter, r *http.Request, limit int64, dst any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, limit))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil || !jsonEOF(dec) {
		writeJSON(w, 400, map[string]any{"ok": false, "error": "bad JSON"})
		return false
	}
	return true
}

func (s *server) handleStatus(w http.ResponseWriter, r *http.Request) {
	st := s.settings.Get()
	timeout := s.statusTimeout
	if timeout <= 0 {
		timeout = defaultStatusTimeout
	}
	// One overall deadline for every peer; request cancellation
	// (browser went away) propagates to all of them.
	ctx, cancel := context.WithTimeout(r.Context(), timeout)
	defer cancel()

	phoneTask := func(ctx context.Context) apiclient.Section {
		if strings.TrimSpace(st.PhoneHost) == "" {
			return apiclient.Section{Connected: false, Reason: "phone IP not set — add it in Settings (enable the API in CybermanWatch, Command Center card)"}
		}
		return apiclient.FetchSectionContext(ctx, s.phoneClient(), "/api/status")
	}
	macTask := func(ctx context.Context) apiclient.Section {
		if st.MacToken == "" {
			return apiclient.Section{Connected: false, Reason: "agent token not set — add it in Settings"}
		}
		// Per-candidate cap so probing dead addresses cannot eat
		// the whole status deadline.
		if data, err := s.macDoContext(ctx, "GET", "/api/status", nil, 1500*time.Millisecond); err == nil {
			return apiclient.Section{Connected: true, Data: data}
		} else {
			return apiclient.Section{Connected: false, Reason: apiclient.FriendlyErr(err)}
		}
	}
	serverTask := func(ctx context.Context) apiclient.Section {
		return s.serverSectionContext(ctx)
	}
	sections := collectStatusSections(ctx, map[string]statusTask{
		"phone": phoneTask, "mac": macTask, "server": serverTask,
	}, 4)
	phone, mac, server := sections["phone"], sections["mac"], sections["server"]

	// Lights depend on the phone; fetch after phone status,
	// still inside the same overall deadline.
	lights := apiclient.Section{Connected: false, Reason: "lights route through the phone API; AiDot app still works meanwhile"}
	if strings.TrimSpace(st.PhoneHost) != "" {
		if phone.Connected {
			lights = apiclient.FetchSectionContext(ctx, s.phoneClient(), "/api/lights/status")
		} else {
			lights.Reason = "phone not connected"
		}
	}
	writeJSON(w, 200, map[string]any{"phone": phone, "mac": mac, "lights": lights, "settings": st.PublicView(), "lanTlsFingerprint": s.lanFingerprint, "transportSecurity": map[string]string{"phone": apiclient.TransportSecurity(st.PhoneTLSFingerprint), "mac": apiclient.TransportSecurity(st.MacTLSFingerprint), "server": apiclient.TransportSecurity(st.ServerTLSFingerprint), "lanCamera": "https-pinned"}, "macCamera": s.macCam.Status(), "system": system.Collect(), "server": server, "serverProxyOrigin": s.proxyOrigin()})
}

// Allowlisted phone-API proxy: Command Center can drive every spec'd
// endpoint, without becoming an open LAN proxy. The /api/camera
// prefix covers arm/disarm/live/sensitivity and, since v1.8.8,
// POST /api/camera/capture-mode. The /api/video prefix (v1.8.9)
// covers POST /api/video and /api/video/nowplaying on the phone.
var phoneAllowPrefixes = []string{
	"/api/status", "/api/battery", "/api/ring", "/api/photo",
	"/api/lights", "/api/music", "/api/texts", "/api/clipboard",
	"/api/clips", "/api/spark", "/api/camera", "/api/video",
}

func phonePathAllowed(p string) bool {
	// The path is supplied in JSON and proxied to another HTTP
	// server. Reject alternate URL syntax and traversal before
	// applying the endpoint-prefix allowlist.
	if p == "" || p[0] != '/' || p != strings.TrimSpace(p) ||
		strings.ContainsAny(p, "?#%\\") || strings.Contains(p, "//") {
		return false
	}
	for _, segment := range strings.Split(p, "/")[1:] {
		if segment == "" || segment == "." || segment == ".." {
			return false
		}
	}
	for _, pre := range phoneAllowPrefixes {
		if p == pre || strings.HasPrefix(p, pre+"/") {
			return true
		}
	}
	return false
}

func (s *server) handlePhoneAction(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Path string         `json:"path"`
		Body map[string]any `json:"body"`
	}
	if !decodeStrictJSON(w, r, 1<<20, &req) {
		return
	}
	if !phonePathAllowed(req.Path) {
		writeJSON(w, 400, map[string]any{"ok": false, "error": "path not allowed"})
		return
	}
	st := s.settings.Get()
	if strings.TrimSpace(st.PhoneHost) == "" {
		writeJSON(w, 200, map[string]any{"ok": false, "error": "phone IP not set — add it in Settings (enable the API in CybermanWatch, Command Center card)"})
		return
	}
	// Record outgoing clips in local history.
	if req.Path == "/api/clipboard" {
		if t, ok := req.Body["text"].(string); ok {
			if err := s.clips.Add(t, "phone"); err != nil {
				writeJSON(w, 500, map[string]any{"ok": false, "error": "couldn't save clipboard history: " + err.Error()})
				return
			}
		}
	}
	data, err := s.phoneClient().Post(req.Path, req.Body)
	if err != nil {
		writeJSON(w, 200, map[string]any{"ok": false, "error": apiclient.FriendlyErr(err)})
		return
	}
	data["ok"] = true
	writeJSON(w, 200, data)
}

func (s *server) handleMacClipboard(w http.ResponseWriter, r *http.Request) {
	if s.settings.Get().MacToken == "" {
		writeJSON(w, 200, map[string]any{"ok": false, "error": "agent token not set — add it in Settings"})
		return
	}
	if r.Method == http.MethodGet {
		data, err := s.macDo("GET", "/api/clipboard", nil)
		if err != nil {
			writeJSON(w, 200, map[string]any{"ok": false, "error": apiclient.FriendlyErr(err)})
			return
		}
		if t, ok := data["text"].(string); ok {
			if err := s.clips.Add(t, "mac"); err != nil {
				writeJSON(w, 500, map[string]any{"ok": false, "error": "couldn't save clipboard history: " + err.Error()})
				return
			}
		}
		data["ok"] = true
		writeJSON(w, 200, data)
		return
	}
	var req struct {
		Text string `json:"text"`
	}
	if !decodeStrictJSON(w, r, 64<<10, &req) {
		return
	}
	data, err := s.macDo("POST", "/api/clipboard", map[string]any{"text": req.Text})
	if err != nil {
		writeJSON(w, 200, map[string]any{"ok": false, "error": apiclient.FriendlyErr(err)})
		return
	}
	if err := s.clips.Add(req.Text, "command-center"); err != nil {
		writeJSON(w, 500, map[string]any{"ok": false, "error": "couldn't save clipboard history: " + err.Error()})
		return
	}
	data["ok"] = true
	writeJSON(w, 200, data)
}

func (s *server) handleSettings(w http.ResponseWriter, r *http.Request) {
	var in config.Settings
	if !decodeStrictJSON(w, r, 64<<10, &in) {
		return
	}
	if err := s.settings.Update(in); err != nil {
		writeJSON(w, 500, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true, "settings": s.settings.Get().PublicView()})
}

func (s *server) handleClips(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPost { // clear
		if err := s.clips.Clear(); err != nil {
			writeJSON(w, 500, map[string]any{"ok": false, "error": "couldn't clear clipboard history: " + err.Error()})
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true})
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true, "clips": s.clips.List(r.URL.Query().Get("q"), 20)})
}

// uiMux is the privileged dashboard route table. It deliberately
// contains no CybermanServer proxy routes (origin isolation).
func (s *server) uiMux() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprint(w, renderUI())
	})
	mux.HandleFunc("/icon.jpg", handleIcon)
	mux.HandleFunc("/favicon.png", handleFavicon)
	mux.HandleFunc("/api/ui/status", security.MethodOnly(http.MethodGet, s.handleStatus))
	mux.HandleFunc("/api/ui/settings", security.MethodOnly(http.MethodPost, s.handleSettings))
	mux.HandleFunc("/api/ui/phone/action", security.MethodOnly(http.MethodPost, s.handlePhoneAction))
	mux.HandleFunc("/api/ui/mac/clipboard", security.MethodsOnly([]string{http.MethodGet, http.MethodPost}, s.handleMacClipboard))
	mux.HandleFunc("/api/ui/clips", security.MethodsOnly([]string{http.MethodGet, http.MethodPost}, s.handleClips))
	mux.HandleFunc("/api/ui/maccamera/status", security.MethodOnly(http.MethodGet, s.handleMacCameraStatus))
	mux.HandleFunc("/api/ui/maccamera/arm", security.MethodOnly(http.MethodPost, s.handleMacCameraArm))
	mux.HandleFunc("/api/ui/maccamera/sensitivity", s.handleMacCameraSensitivity)
	mux.HandleFunc("/api/ui/maccamera/capture-mode", s.handleMacCameraCaptureMode)
	mux.HandleFunc("/api/ui/maccamera/preview", security.MethodOnly(http.MethodPost, s.handleMacCameraPreview))
	mux.HandleFunc("/api/ui/maccamera/frame", security.MethodOnly(http.MethodGet, s.handleMacCameraFrame))
	mux.HandleFunc("/api/ui/maccamera/snapshot", security.MethodOnly(http.MethodPost, s.handleMacCameraSnapshot))
	mux.HandleFunc("/api/ui/server/status", security.MethodOnly(http.MethodGet, s.handleServerStatus))
	mux.HandleFunc("/api/ui/server/test", security.MethodOnly(http.MethodPost, s.handleServerTest))
	mux.HandleFunc("/api/ui/server/files", security.MethodOnly(http.MethodGet, s.handleServerFiles))
	mux.HandleFunc("/api/ui/server/download", security.MethodOnly(http.MethodGet, s.handleServerDownload))
	mux.HandleFunc("/api/ui/server/upload", security.MethodOnly(http.MethodPost, s.handleServerUpload))
	// NOTE: no CybermanServer proxy routes here. Proxied upstream
	// HTML is untrusted and must never execute on this privileged
	// origin; it lives on the isolated listener (proxy_isolation.go).
	mux.HandleFunc("/api/camera/alerts", security.MethodOnly(http.MethodGet, s.handleCameraAlerts))
	mux.HandleFunc("/api/camera/alert/local", security.MethodOnly(http.MethodGet, s.handleCameraAlertLocal))
	mux.HandleFunc("/api/camera/alert/server", security.MethodOnly(http.MethodGet, s.handleCameraAlertServer))
	mux.HandleFunc("/api/camera/alert/phone", security.MethodOnly(http.MethodGet, s.handleCameraAlertPhone))
	mux.HandleFunc("/api/camera/alert/delete", security.MethodOnly(http.MethodPost, s.handleCameraAlertDelete))
	mux.HandleFunc("/api/ui/video/mac", security.MethodOnly(http.MethodPost, s.handleMacVideo))
	mux.HandleFunc("/api/ui/video/mac/status", security.MethodOnly(http.MethodGet, s.handleMacVideoStatus))
	mux.HandleFunc("/api/ui/lyrics", security.MethodOnly(http.MethodGet, s.handleLyrics))
	mux.HandleFunc("/api/ui/artwork", security.MethodOnly(http.MethodGet, s.handleArtwork))

	return security.LocalOnly(mux)
}

// Run starts Command Center (called by cmd/command-center).
func Run() {
	dir := config.Dir()
	settings, err := config.Load(filepath.Join(dir, "config.json"))
	if err != nil {
		log.Fatal(err)
	}
	clips, err := clipboard.Load(filepath.Join(dir, "clips.json"))
	if err != nil {
		log.Fatal(err)
	}
	s := &server{settings: settings, clips: clips, macCam: camera.New(), lyrics: music.NewLyricsClient(), artwork: music.NewArtworkClient()}
	s.macCam.Notify = s.notifyPhone
	s.macCam.SaveSnapshot = camera.SaveSnapshotLocal
	s.macCam.Upload = s.uploadToServer
	s.macCam.DevicePref = func() int { return settings.Get().MacCameraDevice }
	s.macCam.SetSensitivity(settings.Get().MacCameraSensitivity)
	s.macCam.SetCaptureMode(settings.Get().MacCameraCaptureMode)
	// Isolated CybermanServer browser proxy (own loopback origin).
	// Failure disables Open dashboard/lights; never falls back to
	// the privileged origin.
	if origin, err := s.startProxyListener(); err != nil {
		fmt.Println("CybermanServer browser proxy unavailable:", err)
	} else {
		fmt.Println("CybermanServer browser proxy (isolated origin):", origin,
			"(loopback only, never port-forward)")
	}

	// LAN Mac-camera endpoint for the Android dashboard (camera
	// routes only, Mac-token auth — see lan.go). TLS only, pinned
	// by fingerprint (lan_tls.go); no plaintext fallback.
	identity, err := loadOrCreateLanTLS(dir)
	if err != nil {
		// Fail safely: no LAN endpoint rather than a plaintext one.
		fmt.Println("LAN camera endpoint unavailable (TLS setup failed):", err)
	} else {
		s.lanFingerprint = identity.fingerprint
		if identity.rotated {
			fmt.Println("LAN TLS certificate generated/rotated — " +
				"re-pin this fingerprint in CybermanWatch:")
		}
		fmt.Println("LAN TLS fingerprint (pin in CybermanWatch):",
			formatFingerprint(identity.fingerprint))
		go func() {
			listeners, err := listenLanCamera(lanCameraPort)
			if err != nil {
				fmt.Println("LAN camera endpoint unavailable:", err)
				return
			}
			lanServer := &http.Server{
				Handler:           s.lanMux(),
				TLSConfig:         identity.serverConfig(),
				ReadHeaderTimeout: 10 * time.Second,
				ReadTimeout:       30 * time.Second,
				WriteTimeout:      60 * time.Second,
				IdleTimeout:       120 * time.Second,
			}
			for _, ln := range listeners {
				fmt.Println("Cyberman LAN camera endpoint (TLS):",
					ln.Addr().String(),
					"(Mac-token auth, never port-forward)")
				go func(ln net.Listener) {
					tlsLn := tls.NewListener(ln, identity.serverConfig())
					if err := lanServer.Serve(tlsLn); err != nil {
						fmt.Println("LAN camera endpoint stopped:", err)
					}
				}(ln)
			}
		}()
	}

	port := settings.Get().UIPort
	addr := fmt.Sprintf("127.0.0.1:%d", port) // localhost only, never LAN
	url := "http://" + addr + "/"
	fmt.Println("Cyberman Command Center:", url)
	if runtime.GOOS == "darwin" && os.Getenv("CCC_NO_OPEN") == "" {
		_ = exec.Command("open", url).Start()
	}
	uiServer := &http.Server{
		Addr: addr, Handler: s.uiMux(),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
	}
	log.Fatal(uiServer.ListenAndServe())
}
