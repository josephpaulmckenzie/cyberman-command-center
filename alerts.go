package main

// Camera Alerts gallery (v1.8.4): Mac-local motion snapshots in
// ~/.cyberman-command-center/snapshots are the primary source and
// always viewable on their own. CybermanServer snapshot images are
// merged in when the iPhone server happens to be reachable (same
// filename deduped, local copy preferred); when it is offline the
// gallery just says so quietly and keeps working from local files.
//
// Serving is strict: plain basename only, image-extension allowlist,
// no traversal, no symlink escape, 8 MB cap. The LAN variants in
// lan.go expose local ("mac") alerts only, behind the existing
// Mac-token guard.

import (
	"encoding/base64"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	alertCap      = 60      // max alerts listed (UI + LAN)
	alertSizeCap  = 8 << 20 // max image bytes served / base64'd
	alertLANLimit = 30      // default LAN list limit
)

type cameraAlert struct {
	Name       string `json:"name"`
	TimeUnixMs int64  `json:"timeUnixMs"`
	Size       int64  `json:"size"`
	Source     string `json:"source"` // "mac" (local) or "server" (CybermanServer)
}

// validAlertName: strict basename + image-extension allowlist.
// Snapshot names look like mac-motion-20261215-131500.jpg; allow
// letters, digits, dot, dash, underscore, space and parentheses.
func validAlertName(name string) bool {
	if name == "" || len(name) > 200 || name != strings.TrimSpace(name) ||
		strings.HasPrefix(name, ".") || strings.Contains(name, "..") ||
		sanitizeServerFilename(name) != name || !isImageName(name) {
		return false
	}
	for _, r := range name {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
		case r == '.' || r == '-' || r == '_' || r == ' ' || r == '(' || r == ')':
		default:
			return false
		}
	}
	return true
}

func (s *server) alertsDirPath() string {
	if s.alertsDir != "" {
		return s.alertsDir
	}
	return snapshotsDir()
}

func sortAlerts(alerts []cameraAlert) {
	sort.Slice(alerts, func(i, j int) bool {
		if alerts[i].TimeUnixMs != alerts[j].TimeUnixMs {
			return alerts[i].TimeUnixMs > alerts[j].TimeUnixMs // newest first
		}
		return alerts[i].Name > alerts[j].Name
	})
}

// listLocalAlerts reads the Mac snapshots dir. A missing dir is an
// empty gallery, not an error. Symlinks and non-regular files are
// skipped so nothing outside the dir can be listed or served.
func (s *server) listLocalAlerts() []cameraAlert {
	alerts := []cameraAlert{}
	entries, err := os.ReadDir(s.alertsDirPath())
	if err != nil {
		return alerts
	}
	for _, e := range entries {
		name := e.Name()
		if !validAlertName(name) {
			continue
		}
		info, err := os.Lstat(filepath.Join(s.alertsDirPath(), name))
		if err != nil || !info.Mode().IsRegular() {
			continue // skips symlinks, dirs, devices
		}
		alerts = append(alerts, cameraAlert{
			Name:       name,
			TimeUnixMs: info.ModTime().UnixMilli(),
			Size:       info.Size(),
			Source:     "mac",
		})
	}
	sortAlerts(alerts)
	return alerts
}

// listServerAlerts fetches CybermanServer's file list and keeps the
// image files. Any failure (offline, not configured, bad JSON) is
// returned as an error for the caller to report quietly.
func (s *server) listServerAlerts() ([]cameraAlert, error) {
	data, err := s.serverGetJSON("/api/files")
	if err != nil {
		return nil, err
	}
	files, _ := data["files"].([]any)
	alerts := []cameraAlert{}
	for _, f := range files {
		m, ok := f.(map[string]any)
		if !ok {
			continue
		}
		name, _ := m["name"].(string)
		if !validAlertName(name) {
			continue
		}
		var size int64
		if v, ok := m["size"].(float64); ok && v > 0 {
			size = int64(v)
		}
		// CybermanServer reports "modified" as epoch seconds;
		// tolerate milliseconds if that ever changes.
		var ms int64
		if v, ok := m["modified"].(float64); ok && v > 0 {
			if v > 1e12 {
				ms = int64(v)
			} else {
				ms = int64(v) * 1000
			}
		}
		alerts = append(alerts, cameraAlert{
			Name: name, TimeUnixMs: ms, Size: size, Source: "server",
		})
	}
	sortAlerts(alerts)
	return alerts, nil
}

// mergeAlerts dedupes by filename (local Mac copy wins), sorts
// newest first and caps the list.
func mergeAlerts(local, remote []cameraAlert, capN int) []cameraAlert {
	seen := map[string]bool{}
	merged := []cameraAlert{}
	for _, a := range local {
		seen[a.Name] = true
		merged = append(merged, a)
	}
	for _, a := range remote {
		if seen[a.Name] {
			continue
		}
		seen[a.Name] = true
		merged = append(merged, a)
	}
	sortAlerts(merged)
	if capN > 0 && len(merged) > capN {
		merged = merged[:capN]
	}
	return merged
}

// handleCameraAlerts: GET /api/camera/alerts (localhost UI).
// Local alerts always list; CybermanServer images merge in when
// reachable, otherwise serverOnline=false with a quiet error note.
func (s *server) handleCameraAlerts(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSON(w, 405, map[string]any{"ok": false, "error": "GET only"})
		return
	}
	local := s.listLocalAlerts()
	remote, err := s.listServerAlerts()
	serverOnline := err == nil
	serverError := ""
	if err != nil {
		serverError = err.Error()
		remote = nil
	}
	writeJSON(w, 200, map[string]any{
		"ok":           true,
		"alerts":       mergeAlerts(local, remote, alertCap),
		"serverOnline": serverOnline,
		"serverError":  serverError,
	})
}

// readLocalAlert returns the image bytes for a validated local
// snapshot, refusing traversal, symlink escape and oversize files.
// The returned status is the HTTP code to use on error.
func (s *server) readLocalAlert(name string) ([]byte, int, error) {
	if !validAlertName(name) {
		return nil, 400, fmt.Errorf("bad file name")
	}
	dir := s.alertsDirPath()
	realDir, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return nil, 404, fmt.Errorf("alert not found")
	}
	path := filepath.Join(dir, name)
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() {
		return nil, 404, fmt.Errorf("alert not found")
	}
	realPath, err := filepath.EvalSymlinks(path)
	if err != nil {
		return nil, 404, fmt.Errorf("alert not found")
	}
	rel, err := filepath.Rel(realDir, realPath)
	if err != nil || rel != name {
		return nil, 400, fmt.Errorf("bad file name")
	}
	if info.Size() > alertSizeCap {
		return nil, 413, fmt.Errorf("image too large")
	}
	f, err := os.Open(realPath)
	if err != nil {
		return nil, 404, fmt.Errorf("alert not found")
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, alertSizeCap+1))
	if err != nil {
		return nil, 500, fmt.Errorf("could not read alert")
	}
	if int64(len(data)) > alertSizeCap {
		return nil, 413, fmt.Errorf("image too large")
	}
	return data, 200, nil
}

func serveAlertImage(w http.ResponseWriter, r *http.Request, name string, data []byte) {
	ctype := mime.TypeByExtension(strings.ToLower(filepath.Ext(name)))
	if ctype == "" {
		ctype = "application/octet-stream"
	}
	disposition := "inline"
	if r.URL.Query().Get("download") == "1" {
		disposition = "attachment"
	}
	w.Header().Set("Content-Type", ctype)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Disposition",
		fmt.Sprintf("%s; filename*=UTF-8''%s", disposition, url.PathEscape(name)))
	w.WriteHeader(200)
	_, _ = w.Write(data)
}

// handleCameraAlertLocal: GET /api/camera/alert/local?name= (UI).
func (s *server) handleCameraAlertLocal(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSON(w, 405, map[string]any{"ok": false, "error": "GET only"})
		return
	}
	name := r.URL.Query().Get("name")
	data, status, err := s.readLocalAlert(name)
	if err != nil {
		writeJSON(w, status, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	serveAlertImage(w, r, name, data)
}

// handleCameraAlertServer: GET /api/camera/alert/server?name= (UI).
// Proxies one validated image from CybermanServer /files/<name>.
func (s *server) handleCameraAlertServer(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSON(w, 405, map[string]any{"ok": false, "error": "GET only"})
		return
	}
	name := r.URL.Query().Get("name")
	if !validAlertName(name) {
		writeJSON(w, 400, map[string]any{"ok": false, "error": "bad file name"})
		return
	}
	base, err := s.serverBase()
	if err != nil {
		writeJSON(w, 502, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	client := &http.Client{Timeout: 15 * time.Second}
	resp, err := client.Get(base + "/files/" + url.PathEscape(name))
	if err != nil {
		writeJSON(w, 502, map[string]any{"ok": false, "error": serverOfflineMsg})
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		writeJSON(w, resp.StatusCode, map[string]any{
			"ok": false, "error": fmt.Sprintf("CybermanServer returned %d", resp.StatusCode)})
		return
	}
	if resp.ContentLength > alertSizeCap {
		writeJSON(w, 413, map[string]any{"ok": false, "error": "image too large"})
		return
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, alertSizeCap+1))
	if err != nil {
		writeJSON(w, 502, map[string]any{"ok": false, "error": "could not read CybermanServer image"})
		return
	}
	if int64(len(data)) > alertSizeCap {
		writeJSON(w, 413, map[string]any{"ok": false, "error": "image too large"})
		return
	}
	serveAlertImage(w, r, name, data)
}

// --- LAN variants (Mac-token guard applied in lan.go) ---
// Local Mac alerts only; the phone/watch never needs the iPhone
// server to see what the Mac camera caught.

// handleLanCameraAlerts: GET /api/lan/camera/alerts?limit=30
func (s *server) handleLanCameraAlerts(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSON(w, 405, map[string]any{"ok": false, "error": "GET only"})
		return
	}
	limit := alertLANLimit
	if v := r.URL.Query().Get("limit"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			limit = n
		}
	}
	if limit > alertCap {
		limit = alertCap
	}
	alerts := s.listLocalAlerts()
	if len(alerts) > limit {
		alerts = alerts[:limit]
	}
	writeJSON(w, 200, map[string]any{"ok": true, "alerts": alerts})
}

// handleLanCameraAlert: GET /api/lan/camera/alert?name=<basename>
func (s *server) handleLanCameraAlert(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSON(w, 405, map[string]any{"ok": false, "error": "GET only"})
		return
	}
	name := r.URL.Query().Get("name")
	data, status, err := s.readLocalAlert(name)
	if err != nil {
		writeJSON(w, status, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	writeJSON(w, 200, map[string]any{
		"ok":          true,
		"name":        name,
		"imageBase64": base64.StdEncoding.EncodeToString(data),
	})
}
