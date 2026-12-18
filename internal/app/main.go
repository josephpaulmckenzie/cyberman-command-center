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
	"cyberman-command-center/internal/apiclient"
	"cyberman-command-center/internal/camera"
	"cyberman-command-center/internal/clipboard"
	"cyberman-command-center/internal/config"
	"cyberman-command-center/internal/music"
	"cyberman-command-center/internal/security"
	"cyberman-command-center/internal/system"
	"encoding/json"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

type server struct {
	settings  *config.Store
	clips     *clipboard.Store
	macCam    *camera.Camera
	lyrics    *music.LyricsClient
	artwork   *music.ArtworkClient
	alertsDir string    // snapshots dir override (tests); "" = ~/.cyberman-command-center/snapshots
	videoRun  osaRunner // osascript runner override (tests); nil = real osascript
	videoGOOS string    // GOOS override (tests); "" = runtime.GOOS
}

func (s *server) phoneClient() *apiclient.Client {
	st := s.settings.Get()
	return apiclient.New(st.PhoneHost, st.PhonePort, st.PhoneToken)
}
func (s *server) macClient() *apiclient.Client {
	st := s.settings.Get()
	return apiclient.New(st.MacHost, st.MacPort, st.MacToken)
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
	var out []*apiclient.Client
	for _, h := range hosts {
		if h != "" {
			out = append(out, apiclient.New(h, st.MacPort, st.MacToken))
		}
	}
	return out
}

func (s *server) macDo(method, path string, body any) (map[string]any, error) {
	var lastErr error
	for _, c := range s.macClients() {
		data, err := c.Do(method, path, body)
		if err == nil {
			return data, nil
		}
		lastErr = err
		if !strings.Contains(err.Error(), "unreachable") {
			return data, err // auth/HTTP errors: host answered, stop
		}
	}
	return nil, lastErr
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func (s *server) handleStatus(w http.ResponseWriter, r *http.Request) {
	st := s.settings.Get()
	phone := apiclient.Section{Connected: false, Reason: "phone IP not set — add it in Settings (enable the API in CybermanWatch, Command Center card)"}
	lights := apiclient.Section{Connected: false, Reason: "lights route through the phone API; AiDot app still works meanwhile"}
	if strings.TrimSpace(st.PhoneHost) != "" {
		phone = apiclient.FetchSection(s.phoneClient(), "/api/status")
		if phone.Connected {
			lights = apiclient.FetchSection(s.phoneClient(), "/api/lights/status")
		} else {
			lights.Reason = "phone not connected"
		}
	}
	mac := apiclient.Section{Connected: false, Reason: "agent token not set — add it in Settings"}
	if st.MacToken != "" {
		if data, err := s.macDo("GET", "/api/status", nil); err == nil {
			mac = apiclient.Section{Connected: true, Data: data}
		} else {
			mac = apiclient.Section{Connected: false, Reason: apiclient.FriendlyErr(err)}
		}
	}
	writeJSON(w, 200, map[string]any{"phone": phone, "mac": mac, "lights": lights, "settings": st.PublicView(), "macCamera": s.macCam.Status(), "system": system.Collect(), "server": s.serverSection()})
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
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || !phonePathAllowed(req.Path) {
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
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, 400, map[string]any{"ok": false, "error": "bad JSON"})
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
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeJSON(w, 400, map[string]any{"ok": false, "error": "bad JSON"})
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

// Run starts Command Center (called by cmd/command-center).
func Run() {
	dir := config.Dir()
	settings, err := config.Load(filepath.Join(dir, "config.json"))
	if err != nil {
		log.Fatal(err)
	}
	s := &server{settings: settings, clips: clipboard.Load(filepath.Join(dir, "clips.json")), macCam: camera.New(), lyrics: music.NewLyricsClient(), artwork: music.NewArtworkClient()}
	s.macCam.Notify = s.notifyPhone
	s.macCam.SaveSnapshot = camera.SaveSnapshotLocal
	s.macCam.Upload = s.uploadToServer
	s.macCam.DevicePref = func() int { return settings.Get().MacCameraDevice }
	s.macCam.SetSensitivity(settings.Get().MacCameraSensitivity)
	s.macCam.SetCaptureMode(settings.Get().MacCameraCaptureMode)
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
	mux.HandleFunc("/api/ui/server/files", security.MethodOnly(http.MethodGet, s.handleServerFiles))
	mux.HandleFunc("/api/ui/server/download", security.MethodOnly(http.MethodGet, s.handleServerDownload))
	mux.HandleFunc("/api/ui/server/upload", security.MethodOnly(http.MethodPost, s.handleServerUpload))
	mux.HandleFunc("/api/camera/alerts", security.MethodOnly(http.MethodGet, s.handleCameraAlerts))
	mux.HandleFunc("/api/camera/alert/local", security.MethodOnly(http.MethodGet, s.handleCameraAlertLocal))
	mux.HandleFunc("/api/camera/alert/server", security.MethodOnly(http.MethodGet, s.handleCameraAlertServer))
	mux.HandleFunc("/api/camera/alert/phone", security.MethodOnly(http.MethodGet, s.handleCameraAlertPhone))
	mux.HandleFunc("/api/ui/video/mac", security.MethodOnly(http.MethodPost, s.handleMacVideo))
	mux.HandleFunc("/api/ui/video/mac/status", security.MethodOnly(http.MethodGet, s.handleMacVideoStatus))
	mux.HandleFunc("/api/ui/lyrics", security.MethodOnly(http.MethodGet, s.handleLyrics))
	mux.HandleFunc("/api/ui/artwork", security.MethodOnly(http.MethodGet, s.handleArtwork))

	// v1.8.2: LAN Mac-camera endpoint for the Android dashboard
	// (camera routes only, Mac-token auth — see lan.go).
	go func() {
		// Explicit tcp4 0.0.0.0 (+ tcp6 best-effort): a plain
		// ":8772" bind showed as IPv6-only on Joseph's Mac and
		// his phone (IPv4) couldn't reach it.
		listeners, err := listenLanCamera(lanCameraPort)
		if err != nil {
			fmt.Println("LAN camera endpoint unavailable:", err)
			return
		}
		lanHandler := s.lanMux()
		for _, ln := range listeners {
			fmt.Println("Cyberman LAN camera endpoint:",
				ln.Addr().String(),
				"(Mac-token auth, never port-forward)")
			go func(ln net.Listener) {
				if err := http.Serve(ln, lanHandler); err != nil {
					fmt.Println("LAN camera endpoint stopped:", err)
				}
			}(ln)
		}
	}()

	port := settings.Get().UIPort
	addr := fmt.Sprintf("127.0.0.1:%d", port) // localhost only, never LAN
	url := "http://" + addr + "/"
	fmt.Println("Cyberman Command Center:", url)
	if runtime.GOOS == "darwin" && os.Getenv("CCC_NO_OPEN") == "" {
		_ = exec.Command("open", url).Start()
	}
	log.Fatal(http.ListenAndServe(addr, security.LocalOnly(mux)))
}
