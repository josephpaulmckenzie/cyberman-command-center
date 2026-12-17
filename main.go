// Cyberman Command Center — Mac-side control panel for phone/watch/lights.
//
// Pure-Go (stdlib only) so it cross-compiles to darwin/amd64 from any
// machine: serves a dark Cyberman web UI on 127.0.0.1 only, polls the
// CybermanMac agent (works today) and the CybermanWatch phone API
// (CybermanWatch v1.9 phone API, DESIGN.md) with graceful
// offline states. A native menu-bar shell needs cgo/Cocoa and must be
// built on a Mac — see DESIGN.md "Menu-bar shell".
package main

import (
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
	settings  *settingsStore
	clips     *clipStore
	macCam    *macCamera
	lyrics    *lyricsClient
	artwork   *artworkClient
	alertsDir string    // snapshots dir override (tests); "" = ~/.cyberman-command-center/snapshots
	videoRun  osaRunner // osascript runner override (tests); nil = real osascript
	videoGOOS string    // GOOS override (tests); "" = runtime.GOOS
}

func (s *server) phoneClient() *apiClient {
	st := s.settings.get()
	return newClient(st.PhoneHost, st.PhonePort, st.PhoneToken)
}
func (s *server) macClient() *apiClient {
	st := s.settings.get()
	return newClient(st.MacHost, st.MacPort, st.MacToken)
}

// macClients: configured host first, then this Mac's LAN IPv4s.
// The CybermanMac agent binds LAN/Tailscale addresses, NOT
// 127.0.0.1 (verified on Joseph's Mac 2026-12-14), so the old
// localhost default could never connect.
func (s *server) macClients() []*apiClient {
	st := s.settings.get()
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
	var out []*apiClient
	for _, h := range hosts {
		if h != "" {
			out = append(out, newClient(h, st.MacPort, st.MacToken))
		}
	}
	return out
}

func (s *server) macDo(method, path string, body any) (map[string]any, error) {
	var lastErr error
	for _, c := range s.macClients() {
		data, err := c.do(method, path, body)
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
	st := s.settings.get()
	phone := section{Connected: false, Reason: "phone IP not set — add it in Settings (enable the API in CybermanWatch, Command Center card)"}
	lights := section{Connected: false, Reason: "lights route through the phone API; AiDot app still works meanwhile"}
	if strings.TrimSpace(st.PhoneHost) != "" {
		phone = fetchSection(s.phoneClient(), "/api/status")
		if phone.Connected {
			lights = fetchSection(s.phoneClient(), "/api/lights/status")
		} else {
			lights.Reason = "phone not connected"
		}
	}
	mac := section{Connected: false, Reason: "agent token not set — add it in Settings"}
	if st.MacToken != "" {
		if data, err := s.macDo("GET", "/api/status", nil); err == nil {
			mac = section{Connected: true, Data: data}
		} else {
			mac = section{Connected: false, Reason: friendlyErr(err)}
		}
	}
	writeJSON(w, 200, map[string]any{"phone": phone, "mac": mac, "lights": lights, "settings": st.publicView(), "macCamera": s.macCam.status(), "system": collectSystemStatus(), "server": s.serverSection()})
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
	st := s.settings.get()
	if strings.TrimSpace(st.PhoneHost) == "" {
		writeJSON(w, 200, map[string]any{"ok": false, "error": "phone IP not set — add it in Settings (enable the API in CybermanWatch, Command Center card)"})
		return
	}
	// Record outgoing clips in local history.
	if req.Path == "/api/clipboard" {
		if t, ok := req.Body["text"].(string); ok {
			s.clips.add(t, "phone")
		}
	}
	data, err := s.phoneClient().post(req.Path, req.Body)
	if err != nil {
		writeJSON(w, 200, map[string]any{"ok": false, "error": friendlyErr(err)})
		return
	}
	data["ok"] = true
	writeJSON(w, 200, data)
}

func (s *server) handleMacClipboard(w http.ResponseWriter, r *http.Request) {
	if s.settings.get().MacToken == "" {
		writeJSON(w, 200, map[string]any{"ok": false, "error": "agent token not set — add it in Settings"})
		return
	}
	if r.Method == http.MethodGet {
		data, err := s.macDo("GET", "/api/clipboard", nil)
		if err != nil {
			writeJSON(w, 200, map[string]any{"ok": false, "error": friendlyErr(err)})
			return
		}
		if t, ok := data["text"].(string); ok {
			s.clips.add(t, "mac")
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
		writeJSON(w, 200, map[string]any{"ok": false, "error": friendlyErr(err)})
		return
	}
	s.clips.add(req.Text, "command-center")
	data["ok"] = true
	writeJSON(w, 200, data)
}

func (s *server) handleSettings(w http.ResponseWriter, r *http.Request) {
	var in Settings
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeJSON(w, 400, map[string]any{"ok": false, "error": "bad JSON"})
		return
	}
	if err := s.settings.update(in); err != nil {
		writeJSON(w, 500, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true, "settings": s.settings.get().publicView()})
}

func (s *server) handleClips(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPost { // clear
		s.clips.clear()
		writeJSON(w, 200, map[string]any{"ok": true})
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true, "clips": s.clips.list(r.URL.Query().Get("q"), 20)})
}

func main() {
	dir := configDir()
	settings, err := loadSettings(filepath.Join(dir, "config.json"))
	if err != nil {
		log.Fatal(err)
	}
	s := &server{settings: settings, clips: loadClips(filepath.Join(dir, "clips.json")), macCam: newMacCamera(), lyrics: newLyricsClient(), artwork: newArtworkClient()}
	s.macCam.notify = s.notifyPhone
	s.macCam.saveSnapshot = saveSnapshotLocal
	s.macCam.upload = s.uploadToServer
	s.macCam.devicePref = func() int { return settings.get().MacCameraDevice }
	s.macCam.setSensitivity(settings.get().MacCameraSensitivity)
	s.macCam.setCaptureMode(settings.get().MacCameraCaptureMode)
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprint(w, renderUI())
	})
	mux.HandleFunc("/icon.jpg", handleIcon)
	mux.HandleFunc("/favicon.png", handleFavicon)
	mux.HandleFunc("/api/ui/status", methodOnly(http.MethodGet, s.handleStatus))
	mux.HandleFunc("/api/ui/settings", methodOnly(http.MethodPost, s.handleSettings))
	mux.HandleFunc("/api/ui/phone/action", methodOnly(http.MethodPost, s.handlePhoneAction))
	mux.HandleFunc("/api/ui/mac/clipboard", methodsOnly([]string{http.MethodGet, http.MethodPost}, s.handleMacClipboard))
	mux.HandleFunc("/api/ui/clips", methodsOnly([]string{http.MethodGet, http.MethodPost}, s.handleClips))
	mux.HandleFunc("/api/ui/maccamera/status", methodOnly(http.MethodGet, s.handleMacCameraStatus))
	mux.HandleFunc("/api/ui/maccamera/arm", methodOnly(http.MethodPost, s.handleMacCameraArm))
	mux.HandleFunc("/api/ui/maccamera/sensitivity", s.handleMacCameraSensitivity)
	mux.HandleFunc("/api/ui/maccamera/capture-mode", s.handleMacCameraCaptureMode)
	mux.HandleFunc("/api/ui/maccamera/preview", methodOnly(http.MethodPost, s.handleMacCameraPreview))
	mux.HandleFunc("/api/ui/maccamera/frame", methodOnly(http.MethodGet, s.handleMacCameraFrame))
	mux.HandleFunc("/api/ui/maccamera/snapshot", methodOnly(http.MethodPost, s.handleMacCameraSnapshot))
	mux.HandleFunc("/api/ui/server/status", methodOnly(http.MethodGet, s.handleServerStatus))
	mux.HandleFunc("/api/ui/server/files", methodOnly(http.MethodGet, s.handleServerFiles))
	mux.HandleFunc("/api/ui/server/download", methodOnly(http.MethodGet, s.handleServerDownload))
	mux.HandleFunc("/api/ui/server/upload", methodOnly(http.MethodPost, s.handleServerUpload))
	mux.HandleFunc("/api/camera/alerts", methodOnly(http.MethodGet, s.handleCameraAlerts))
	mux.HandleFunc("/api/camera/alert/local", methodOnly(http.MethodGet, s.handleCameraAlertLocal))
	mux.HandleFunc("/api/camera/alert/server", methodOnly(http.MethodGet, s.handleCameraAlertServer))
	mux.HandleFunc("/api/camera/alert/phone", methodOnly(http.MethodGet, s.handleCameraAlertPhone))
	mux.HandleFunc("/api/ui/video/mac", methodOnly(http.MethodPost, s.handleMacVideo))
	mux.HandleFunc("/api/ui/video/mac/status", methodOnly(http.MethodGet, s.handleMacVideoStatus))
	mux.HandleFunc("/api/ui/lyrics", methodOnly(http.MethodGet, s.handleLyrics))
	mux.HandleFunc("/api/ui/artwork", methodOnly(http.MethodGet, s.handleArtwork))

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

	port := settings.get().UIPort
	addr := fmt.Sprintf("127.0.0.1:%d", port) // localhost only, never LAN
	url := "http://" + addr + "/"
	fmt.Println("Cyberman Command Center:", url)
	if runtime.GOOS == "darwin" && os.Getenv("CCC_NO_OPEN") == "" {
		_ = exec.Command("open", url).Start()
	}
	log.Fatal(http.ListenAndServe(addr, localOnly(mux)))
}
