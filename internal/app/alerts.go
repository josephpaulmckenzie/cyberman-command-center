package app

// Camera Alerts gallery (v1.8.4, video v1.8.8): Mac-local motion
// snapshots/clips in ~/.cyberman-command-center/snapshots are the
// primary source and always viewable on their own. Phone alerts
// (CybermanWatch GET /api/camera/alerts) and CybermanServer files
// merge in when reachable (same filename deduped, local copy
// preferred, then phone, then server); when either is offline it
// is quietly omitted and the gallery keeps working.
//
// Alert JSON (shared with Android):
// {name,timeUnixMs,size,source:"mac"|"phone"|"server",
//  type:"photo"|"video",thumbnailName?,durationSec?}
// A paired jpg+mp4 (same stem) is ONE video alert (name=mp4,
// thumbnailName=jpg, size=mp4 size, durationSec=12); mp4 +
// -thumb.jpg likewise; a lone jpg is a photo; a lone mp4 is a
// video without thumbnail; *-thumb.jpg is thumbnail-only and
// never a standalone alert.
//
// Serving is strict: plain basename only, image/mp4-extension
// allowlist, no traversal, no symlink escape, 8 MB image / 25 MB
// video caps. Local files serve via http.ServeContent (Range
// seeking); server/phone proxies forward Range when the upstream
// honors it. The LAN variants in lan.go expose local ("mac")
// alerts only, behind the existing Mac-token guard.

import (
	"crypto/rand"
	"cyberman-command-center/internal/apiclient"
	"cyberman-command-center/internal/camera"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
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
	alertCap        = 60       // max alerts listed (UI + LAN)
	alertSizeCap    = 8 << 20  // max image bytes served / base64'd
	alertVideoCap   = 25 << 20 // max mp4 bytes served / base64'd
	alertLANLimit   = 30       // default LAN list limit
	alertClipDurSec = camera.ClipSeconds
)

type cameraAlert struct {
	Name          string `json:"name"`
	TimeUnixMs    int64  `json:"timeUnixMs"`
	Size          int64  `json:"size"`
	Source        string `json:"source"` // "mac" | "phone" | "server"
	Type          string `json:"type"`   // "photo" | "video"
	ThumbnailName string `json:"thumbnailName,omitempty"`
	DurationSec   int    `json:"durationSec,omitempty"`
}

func isVideoName(name string) bool {
	return strings.ToLower(filepath.Ext(name)) == ".mp4"
}

// isThumbName: *-thumb.jpg thumbnails are never standalone alerts.
func isThumbName(name string) bool {
	if !isImageName(name) {
		return false
	}
	stem := strings.TrimSuffix(name, filepath.Ext(name))
	return strings.HasSuffix(strings.ToLower(stem), "-thumb")
}

func alertCapFor(name string) int64 {
	if isVideoName(name) {
		return alertVideoCap
	}
	return alertSizeCap
}

func alertContentType(name string) string {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".mp4":
		return "video/mp4"
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".png":
		return "image/png"
	case ".gif":
		return "image/gif"
	case ".webp":
		return "image/webp"
	}
	return "application/octet-stream"
}

// validAlertName: strict basename + image/mp4-extension allowlist.
// Snapshot names look like mac-motion-20261215-131500.jpg/.mp4 or
// mac-motion-20261215-131500-thumb.jpg; allow letters, digits,
// dot, dash, underscore, space and parentheses.
func validAlertName(name string) bool {
	if name == "" || len(name) > 200 || name != strings.TrimSpace(name) ||
		strings.HasPrefix(name, ".") || strings.Contains(name, "..") ||
		sanitizeServerFilename(name) != name ||
		(!isImageName(name) && !isVideoName(name)) {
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
	return camera.SnapshotsDir()
}

func sortAlerts(alerts []cameraAlert) {
	sort.Slice(alerts, func(i, j int) bool {
		if alerts[i].TimeUnixMs != alerts[j].TimeUnixMs {
			return alerts[i].TimeUnixMs > alerts[j].TimeUnixMs // newest first
		}
		return alerts[i].Name > alerts[j].Name
	})
}

// alertFile is one raw file before photo/video pairing.
type alertFile struct {
	name string
	size int64
	ms   int64
}

// pairAlertFiles folds a raw file list into alerts: mp4 + paired
// jpg (or -thumb.jpg) becomes one video alert; thumbnails and
// paired photos never list standalone. Video time is the
// thumbnail/photo time (motion moment) when present, else the
// mp4 time; size is always the mp4 size.
func pairAlertFiles(files []alertFile, source string) []cameraAlert {
	byName := map[string]alertFile{}
	for _, f := range files {
		byName[f.name] = f
	}
	consumed := map[string]bool{}
	alerts := []cameraAlert{}
	for _, f := range files {
		if !isVideoName(f.name) {
			continue
		}
		stem := strings.TrimSuffix(f.name, filepath.Ext(f.name))
		thumb := ""
		for _, cand := range []string{
			stem + ".jpg", stem + ".jpeg",
			stem + "-thumb.jpg", stem + "-thumb.jpeg",
		} {
			if _, ok := byName[cand]; ok {
				thumb = cand
				break
			}
		}
		ms := f.ms
		if thumb != "" {
			consumed[thumb] = true
			if byName[thumb].ms > 0 {
				ms = byName[thumb].ms
			}
		}
		alerts = append(alerts, cameraAlert{
			Name: f.name, TimeUnixMs: ms, Size: f.size,
			Source: source, Type: "video",
			ThumbnailName: thumb, DurationSec: alertClipDurSec,
		})
	}
	for _, f := range files {
		if isVideoName(f.name) || consumed[f.name] || isThumbName(f.name) {
			continue
		}
		alerts = append(alerts, cameraAlert{
			Name: f.name, TimeUnixMs: f.ms, Size: f.size,
			Source: source, Type: "photo",
		})
	}
	sortAlerts(alerts)
	return alerts
}

// listLocalAlerts reads the Mac snapshots dir. A missing dir is an
// empty gallery, not an error. Symlinks and non-regular files are
// skipped so nothing outside the dir can be listed or served.
func (s *server) listLocalAlerts() []cameraAlert {
	files := []alertFile{}
	entries, err := os.ReadDir(s.alertsDirPath())
	if err != nil {
		return []cameraAlert{}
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
		files = append(files, alertFile{
			name: name, size: info.Size(),
			ms: info.ModTime().UnixMilli(),
		})
	}
	return pairAlertFiles(files, "mac")
}

// listServerAlerts fetches CybermanServer's file list and pairs
// its image/mp4 files into alerts. Any failure (offline, not
// configured, bad JSON) is returned for the caller to report
// quietly.
func (s *server) listServerAlerts() ([]cameraAlert, error) {
	data, err := s.serverGetJSON("/api/files")
	if err != nil {
		return nil, err
	}
	raw, _ := data["files"].([]any)
	files := []alertFile{}
	for _, f := range raw {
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
		files = append(files, alertFile{name: name, size: size, ms: ms})
	}
	return pairAlertFiles(files, "server"), nil
}

// phoneAlertsClient is the phone-API client for alert listing.
// It MUST honor PhoneTLSFingerprint like every other phone call:
// a configured fingerprint means pinned HTTPS, never plaintext.
func (s *server) phoneAlertsClient() (*apiclient.Client, error) {
	st := s.settings.Get()
	host := strings.TrimSpace(st.PhoneHost)
	if host == "" || strings.ContainsAny(host, "/\\ \t") ||
		strings.Contains(host, "://") || st.PhoneToken == "" {
		return nil, fmt.Errorf("phone IP/token not set in Settings")
	}
	port := st.PhonePort
	if port <= 0 || port > 65535 {
		port = 8770
	}
	return apiclient.NewPinnedTimeout(host, port, st.PhoneToken, st.PhoneTLSFingerprint, 4*time.Second), nil
}

// listPhoneAlerts fetches the phone's own alert list
// (GET /api/camera/alerts, Bearer phone token). Names/types are
// re-validated and source is forced to "phone" — the phone's
// word on its own files is never trusted for paths.
func (s *server) listPhoneAlerts() ([]cameraAlert, error) {
	client, err := s.phoneAlertsClient()
	if err != nil {
		return nil, err
	}
	data, err := client.Get("/api/camera/alerts")
	if err != nil {
		if strings.Contains(err.Error(), "unauthorized") {
			return nil, fmt.Errorf("phone unauthorized — check token in Settings")
		}
		return nil, fmt.Errorf("phone unreachable")
	}
	raw, _ := data["alerts"].([]any)
	alerts := []cameraAlert{}
	for _, a := range raw {
		m, ok := a.(map[string]any)
		if !ok {
			continue
		}
		name, _ := m["name"].(string)
		if !validAlertName(name) || isThumbName(name) {
			continue
		}
		typ, _ := m["type"].(string)
		if typ != "photo" && typ != "video" {
			typ = "photo"
			if isVideoName(name) {
				typ = "video"
			}
		}
		thumb, _ := m["thumbnailName"].(string)
		if thumb != "" && (!validAlertName(thumb) || !isImageName(thumb)) {
			thumb = ""
		}
		var size, ms int64
		var dur int
		if v, ok := m["size"].(float64); ok && v > 0 {
			size = int64(v)
		}
		if v, ok := m["timeUnixMs"].(float64); ok && v > 0 {
			ms = int64(v)
		}
		if v, ok := m["durationSec"].(float64); ok && v > 0 {
			dur = int(v)
		}
		alerts = append(alerts, cameraAlert{
			Name: name, TimeUnixMs: ms, Size: size, Source: "phone",
			Type: typ, ThumbnailName: thumb, DurationSec: dur,
		})
	}
	sortAlerts(alerts)
	return alerts, nil
}

// mergeAlerts dedupes by filename (earlier source wins: local,
// then phone, then server), folds a photo that is another
// alert's thumbnail into that video alert (upgrading a lone
// photo to the video when the clip only exists remotely), sorts
// newest first and caps the list.
func mergeAlerts(local, remote []cameraAlert, capN int) []cameraAlert {
	merged := []cameraAlert{}
	indexByName := map[string]int{}
	indexByThumb := map[string]int{}
	add := func(a cameraAlert) {
		if a.Type == "" {
			a.Type = "photo"
			if isVideoName(a.Name) {
				a.Type = "video"
			}
		}
		if _, dup := indexByName[a.Name]; dup {
			return
		}
		// This alert is the thumbnail of an existing video.
		if _, dup := indexByThumb[a.Name]; dup {
			return
		}
		// This video's thumbnail already listed as a photo:
		// replace the photo with the video alert.
		if a.ThumbnailName != "" {
			if i, ok := indexByName[a.ThumbnailName]; ok {
				delete(indexByName, merged[i].Name)
				merged[i] = a
				indexByName[a.Name] = i
				indexByThumb[a.ThumbnailName] = i
				return
			}
		}
		indexByName[a.Name] = len(merged)
		if a.ThumbnailName != "" {
			indexByThumb[a.ThumbnailName] = len(merged)
		}
		merged = append(merged, a)
	}
	for _, a := range local {
		add(a)
	}
	for _, a := range remote {
		add(a)
	}
	sortAlerts(merged)
	if capN > 0 && len(merged) > capN {
		merged = merged[:capN]
	}
	return merged
}

// handleCameraAlerts: GET /api/camera/alerts (localhost UI).
// Local alerts always list; phone and CybermanServer alerts
// merge in when reachable (fetched in parallel), otherwise they
// are quietly omitted with online=false notes.
func (s *server) handleCameraAlerts(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSON(w, 405, map[string]any{"ok": false, "error": "GET only"})
		return
	}
	local := s.listLocalAlerts()
	type result struct {
		alerts []cameraAlert
		err    error
	}
	serverCh := make(chan result, 1)
	phoneCh := make(chan result, 1)
	go func() {
		a, err := s.listServerAlerts()
		serverCh <- result{a, err}
	}()
	go func() {
		a, err := s.listPhoneAlerts()
		phoneCh <- result{a, err}
	}()
	srv, phn := <-serverCh, <-phoneCh
	serverError, phoneError := "", ""
	if srv.err != nil {
		serverError = srv.err.Error()
		srv.alerts = nil
	}
	if phn.err != nil {
		phoneError = phn.err.Error()
		phn.alerts = nil
	}
	remote := append(phn.alerts, srv.alerts...)
	writeJSON(w, 200, map[string]any{
		"ok":           true,
		"alerts":       mergeAlerts(local, remote, alertCap),
		"serverOnline": srv.err == nil,
		"serverError":  serverError,
		"phoneOnline":  phn.err == nil,
		"phoneError":   phoneError,
	})
}

// resolveLocalAlert validates a local snapshot/clip name and
// returns its real path + info, refusing traversal and symlink
// escape. The returned status is the HTTP code to use on error.
func (s *server) resolveLocalAlert(name string) (string, os.FileInfo, int, error) {
	if !validAlertName(name) {
		return "", nil, 400, fmt.Errorf("bad file name")
	}
	dir := s.alertsDirPath()
	realDir, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return "", nil, 404, fmt.Errorf("alert not found")
	}
	path := filepath.Join(dir, name)
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() {
		return "", nil, 404, fmt.Errorf("alert not found")
	}
	realPath, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", nil, 404, fmt.Errorf("alert not found")
	}
	rel, err := filepath.Rel(realDir, realPath)
	if err != nil || rel != name {
		return "", nil, 400, fmt.Errorf("bad file name")
	}
	if info.Size() > alertCapFor(name) {
		return "", nil, 413, fmt.Errorf("alert file too large")
	}
	return realPath, info, 200, nil
}

// readLocalAlert returns the bytes for a validated local alert
// (LAN base64 path), with the per-type size cap.
func (s *server) readLocalAlert(name string) ([]byte, int, error) {
	path, _, status, err := s.resolveLocalAlert(name)
	if err != nil {
		return nil, status, err
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, 404, fmt.Errorf("alert not found")
	}
	defer f.Close()
	capBytes := alertCapFor(name)
	data, err := io.ReadAll(io.LimitReader(f, capBytes+1))
	if err != nil {
		return nil, 500, fmt.Errorf("could not read alert")
	}
	if int64(len(data)) > capBytes {
		return nil, 413, fmt.Errorf("alert file too large")
	}
	return data, 200, nil
}

func setAlertHeaders(w http.ResponseWriter, r *http.Request, name string) {
	disposition := "inline"
	if r.URL.Query().Get("download") == "1" {
		disposition = "attachment"
	}
	w.Header().Set("Content-Type", alertContentType(name))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Disposition",
		fmt.Sprintf("%s; filename*=UTF-8''%s", disposition, url.PathEscape(name)))
}

// handleCameraAlertLocal: GET /api/camera/alert/local?name= (UI).
// http.ServeContent gives Range support for <video> seeking.
func (s *server) handleCameraAlertLocal(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSON(w, 405, map[string]any{"ok": false, "error": "GET only"})
		return
	}
	name := r.URL.Query().Get("name")
	path, info, status, err := s.resolveLocalAlert(name)
	if err != nil {
		writeJSON(w, status, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	f, err := os.Open(path)
	if err != nil {
		writeJSON(w, 404, map[string]any{"ok": false, "error": "alert not found"})
		return
	}
	defer f.Close()
	setAlertHeaders(w, r, name)
	http.ServeContent(w, r, name, info.ModTime(), f)
}

// proxyAlert relays one validated alert file from an upstream
// (CybermanServer or phone), forwarding the browser's Range
// header and passing through 206/Content-Range when the upstream
// honors it (an upstream that ignores Range simply returns the
// whole file with 200, which browsers still play).
//
// Size enforcement is exact: the body is buffered up to cap+1
// bytes BEFORE any success header is written, so an oversized,
// truncated, or interrupted upstream response is reported as an
// error instead of a silently truncated "complete" file, and
// never more than the cap is transmitted. Buffering is bounded
// by the same 8/25 MB caps the LAN base64 path already uses.
func (s *server) proxyAlert(w http.ResponseWriter, r *http.Request, name, upstream string,
	headers map[string]string, timeout time.Duration, offlineMsg, fingerprint string) {
	proxyAlertWithGate(w, r, name, upstream, headers, timeout, offlineMsg,
		fingerprint, alertCapFor(name), s)
}

func proxyAlertWithCap(w http.ResponseWriter, r *http.Request, name, upstream string,
	headers map[string]string, timeout time.Duration, offlineMsg, fingerprint string,
	capBytes int64) {
	proxyAlertWithGate(w, r, name, upstream, headers, timeout, offlineMsg,
		fingerprint, capBytes, nil)
}

func proxyAlertWithGate(w http.ResponseWriter, r *http.Request, name, upstream string,
	headers map[string]string, timeout time.Duration, offlineMsg, fingerprint string,
	capBytes int64, gateSrv *server) {
	if gateSrv != nil {
		release, ok := gateSrv.acquireDownloadBudget(w, r, capBytes)
		if !ok {
			return
		}
		defer release()
	}
	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, upstream, nil)
	if err != nil {
		writeJSON(w, 502, map[string]any{"ok": false, "error": offlineMsg})
		return
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	if rng := r.Header.Get("Range"); rng != "" {
		req.Header.Set("Range", rng)
	}
	client := apiclient.PinnedHTTPClient(timeout, fingerprint)
	resp, err := client.Do(req)
	if err != nil {
		writeJSON(w, 502, map[string]any{"ok": false, "error": offlineMsg})
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 && resp.StatusCode != 206 {
		status := resp.StatusCode
		if status == 401 || status == 403 {
			status = 502
		}
		writeJSON(w, status, map[string]any{
			"ok": false, "error": fmt.Sprintf("upstream returned %d", resp.StatusCode)})
		return
	}
	tooLarge := func() {
		writeJSON(w, 413, map[string]any{"ok": false, "error": "alert file too large"})
	}
	badUpstream := func(msg string) {
		writeJSON(w, 502, map[string]any{"ok": false, "error": msg})
	}
	// Declared sizes are checked before reading, but never trusted:
	// the buffered body length is verified against them below.
	if resp.ContentLength > capBytes {
		tooLarge()
		return
	}
	var rangeLen int64 = -1
	if resp.StatusCode == 206 {
		start, end, total, ok := parseContentRange(resp.Header.Get("Content-Range"))
		if !ok {
			badUpstream("upstream sent an invalid Content-Range")
			return
		}
		// The cap applies to the whole file, not just this range:
		// an unknown total cannot prove the file is within cap.
		if total < 0 || total > capBytes {
			tooLarge()
			return
		}
		rangeLen = end - start + 1
		if rangeLen > capBytes {
			tooLarge()
			return
		}
		if resp.ContentLength >= 0 && resp.ContentLength != rangeLen {
			badUpstream("upstream Content-Length does not match Content-Range")
			return
		}
	} else if resp.Header.Get("Content-Range") != "" {
		badUpstream("upstream sent Content-Range with a 200 response")
		return
	}
	data, err := readVerifiedBody(resp, capBytes)
	if err != nil {
		if errors.Is(err, errBodyTooLarge) {
			tooLarge()
		} else {
			badUpstream("upstream response was interrupted")
		}
		return
	}
	if rangeLen >= 0 && int64(len(data)) != rangeLen {
		badUpstream("upstream response length does not match Content-Range")
		return
	}
	setAlertHeaders(w, r, name)
	if cr := resp.Header.Get("Content-Range"); cr != "" {
		w.Header().Set("Content-Range", cr)
	}
	if resp.StatusCode == 206 || resp.Header.Get("Accept-Ranges") != "" {
		w.Header().Set("Accept-Ranges", "bytes")
	}
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	w.WriteHeader(resp.StatusCode)
	_, _ = w.Write(data)
}

// parseContentRange parses "bytes start-end/total" strictly.
// total is -1 for "*". ok is false for any malformed or
// inconsistent value (start>end, end>=total, negatives, junk).
func parseContentRange(cr string) (start, end, total int64, ok bool) {
	rest, found := strings.CutPrefix(strings.TrimSpace(cr), "bytes ")
	if !found {
		return 0, 0, 0, false
	}
	rangePart, totalPart, found := strings.Cut(rest, "/")
	if !found {
		return 0, 0, 0, false
	}
	startPart, endPart, found := strings.Cut(rangePart, "-")
	if !found {
		return 0, 0, 0, false
	}
	parse := func(v string) (int64, bool) {
		v = strings.TrimSpace(v)
		if v == "" {
			return 0, false
		}
		n, err := strconv.ParseInt(v, 10, 64)
		return n, err == nil && n >= 0
	}
	var okS, okE bool
	start, okS = parse(startPart)
	end, okE = parse(endPart)
	if !okS || !okE || start > end {
		return 0, 0, 0, false
	}
	if strings.TrimSpace(totalPart) == "*" {
		return start, end, -1, true
	}
	total, ok = parse(totalPart)
	if !ok || total == 0 || end >= total {
		return 0, 0, 0, false
	}
	return start, end, total, true
}

// contentRangeTotal parses the total from "bytes start-end/total"
// (0 when absent, "*", or invalid).
func contentRangeTotal(cr string) int64 {
	_, _, total, ok := parseContentRange(cr)
	if !ok || total < 0 {
		return 0
	}
	return total
}

// handleCameraAlertServer: GET /api/camera/alert/server?name= (UI).
// Proxies one validated image/clip from CybermanServer /files/<name>.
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
	var headers map[string]string
	if tok := s.settings.Get().ServerToken; tok != "" {
		headers = map[string]string{"Authorization": "Bearer " + tok}
	}
	s.proxyAlert(w, r, name, base+"/files/"+url.PathEscape(name),
		headers, 60*time.Second, serverOfflineMsg, s.settings.Get().ServerTLSFingerprint)
}

// handleCameraAlertPhone: GET /api/camera/alert/phone?name= (UI).
// Proxies raw jpg/mp4 bytes from the phone's
// GET /api/camera/alert?name= (Bearer phone token), forwarding
// Range for <video> seeking; download=1 sets attachment.
func (s *server) handleCameraAlertPhone(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSON(w, 405, map[string]any{"ok": false, "error": "GET only"})
		return
	}
	name := r.URL.Query().Get("name")
	if !validAlertName(name) {
		writeJSON(w, 400, map[string]any{"ok": false, "error": "bad file name"})
		return
	}
	st := s.settings.Get()
	host := strings.TrimSpace(st.PhoneHost)
	if host == "" || strings.ContainsAny(host, "/\\ \t") || strings.Contains(host, "://") || st.PhoneToken == "" {
		writeJSON(w, 502, map[string]any{"ok": false, "error": "phone IP/token not set in Settings"})
		return
	}
	port := st.PhonePort
	if port <= 0 || port > 65535 {
		port = 8770
	}
	scheme := "http"
	if strings.TrimSpace(st.PhoneTLSFingerprint) != "" {
		scheme = "https"
	}
	s.proxyAlert(w, r, name,
		apiclient.BaseURL(scheme, host, port)+"/api/camera/alert?name="+url.QueryEscape(name),
		map[string]string{"Authorization": "Bearer " + st.PhoneToken},
		60*time.Second, "phone unreachable", st.PhoneTLSFingerprint)
}

// --- Alert delete (localhost UI; Mac-local also on LAN mux) ---
// One alert may be two files (paired mp4 + jpg/-thumb.jpg); both
// go. Routing by source: "mac" removes validated files from the
// snapshots dir, "phone" calls CybermanWatch
// DELETE /api/camera/alerts/<name> (the phone removes its own
// photo+video+thumb set), "server" calls CybermanServer v6
// DELETE /api/files/<name> per file. Tokens and TLS pinning ride
// the same clients as listing/proxying; nothing here weakens them.

type alertDeleteRequest struct {
	Source        string `json:"source"`
	Name          string `json:"name"`
	ThumbnailName string `json:"thumbnailName,omitempty"`
}

// alertDeleteFiles validates the request and returns the file
// names to delete (main first). A thumbnail must pair with the
// main file's stem so a request can never name two unrelated
// files.
func alertDeleteFiles(req alertDeleteRequest) ([]string, error) {
	if req.Source != "mac" && req.Source != "phone" && req.Source != "server" {
		return nil, fmt.Errorf("bad source")
	}
	if !validAlertName(req.Name) || isThumbName(req.Name) {
		return nil, fmt.Errorf("bad file name")
	}
	files := []string{req.Name}
	if req.ThumbnailName != "" && req.ThumbnailName != req.Name {
		thumb := req.ThumbnailName
		if !validAlertName(thumb) || !isImageName(thumb) {
			return nil, fmt.Errorf("bad thumbnail name")
		}
		stem := strings.TrimSuffix(req.Name, filepath.Ext(req.Name))
		tstem := strings.TrimSuffix(thumb, filepath.Ext(thumb))
		if tstem != stem && tstem != stem+"-thumb" {
			return nil, fmt.Errorf("thumbnail does not pair with alert")
		}
		files = append(files, thumb)
	}
	return files, nil
}

// Local alert deletion and filesystem races.
//
// Directory-relative no-follow deletion (openat/unlinkat) is not
// available portably here: Go 1.23's syscall package has no
// Openat/Unlinkat on darwin, golang.org/x/sys would be a new
// dependency, and the darwin build is CGO_ENABLED=0. Instead the
// verified file is claimed by an atomic rename to a random
// quarantine name in the same directory, its identity is
// re-checked against the opened file, and only then removed:
//
//   - rename/remove act on a symlink itself, never its target,
//     so a symlink swapped in at any point cannot redirect the
//     deletion outside the snapshots directory;
//   - identity mismatch (replacement file/symlink/directory)
//     aborts and restores the quarantined entry when the
//     original name is still free;
//   - concurrent deletions race on the rename: exactly one
//     claims the file, the rest see it missing (404).
//
// Remaining limitation: an attacker who can write the snapshots
// directory itself could swap entries during the tiny windows
// above; the worst case is deleting/restoring a same-directory
// entry, never a file outside it. Replacing the snapshots
// directory itself (write access to its parent) is outside the
// threat model, as with listing/serving.
type localAlertDelete struct {
	dir        string
	name       string
	path       string
	quarantine string
	file       *os.File
	info       os.FileInfo
}

// prepareLocalAlertDelete validates name and pins the file's
// identity by opening it. Returns (nil, status, err) on failure.
func (s *server) prepareLocalAlertDelete(name string) (*localAlertDelete, int, error) {
	if !validAlertName(name) {
		return nil, 400, fmt.Errorf("bad file name")
	}
	dir := s.alertsDirPath()
	realDir, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return nil, 404, fmt.Errorf("alert not found")
	}
	dirInfo, err := os.Stat(realDir)
	if err != nil || !dirInfo.IsDir() {
		return nil, 404, fmt.Errorf("alert not found")
	}
	// The configured dir must still be the directory we resolved.
	if cur, err := os.Stat(dir); err != nil || !os.SameFile(dirInfo, cur) {
		return nil, 400, fmt.Errorf("bad file name")
	}
	path := filepath.Join(dir, name)
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() {
		// Missing, symlink, directory, device: never deletable.
		return nil, 404, fmt.Errorf("alert not found")
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, 404, fmt.Errorf("alert not found")
	}
	finfo, err := f.Stat()
	if err != nil || !finfo.Mode().IsRegular() || !os.SameFile(info, finfo) {
		_ = f.Close()
		return nil, 400, fmt.Errorf("alert changed during delete")
	}
	var rnd [16]byte
	if _, err := rand.Read(rnd[:]); err != nil {
		_ = f.Close()
		return nil, 500, fmt.Errorf("could not delete alert")
	}
	quarantine := filepath.Join(dir, ".cc-delete-"+hex.EncodeToString(rnd[:])+".tmp")
	if _, err := os.Lstat(quarantine); !errors.Is(err, os.ErrNotExist) {
		_ = f.Close()
		return nil, 500, fmt.Errorf("could not delete alert")
	}
	return &localAlertDelete{
		dir: dir, name: name, path: path, quarantine: quarantine,
		file: f, info: finfo,
	}, 200, nil
}

// execute claims the prepared file by rename, re-verifies its
// identity under the quarantine name, and removes it.
func (d *localAlertDelete) execute() (bool, int, error) {
	defer d.file.Close()
	if err := os.Rename(d.path, d.quarantine); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return false, 404, fmt.Errorf("alert not found")
		}
		return false, 500, fmt.Errorf("could not delete alert")
	}
	qinfo, err := os.Lstat(d.quarantine)
	if err != nil || !qinfo.Mode().IsRegular() || !os.SameFile(d.info, qinfo) {
		// What we claimed is not the verified file (swapped
		// symlink/replacement). Put it back if the name is free;
		// never delete it, and never follow it anywhere.
		if _, lerr := os.Lstat(d.path); errors.Is(lerr, os.ErrNotExist) {
			_ = os.Rename(d.quarantine, d.path)
		}
		return false, 400, fmt.Errorf("alert changed during delete")
	}
	if err := os.Remove(d.quarantine); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			// Already gone; the verified file no longer exists.
			return true, 200, nil
		}
		if _, lerr := os.Lstat(d.path); errors.Is(lerr, os.ErrNotExist) {
			_ = os.Rename(d.quarantine, d.path)
		}
		return false, 500, fmt.Errorf("could not delete alert")
	}
	return true, 200, nil
}

// deleteLocalAlertFile removes one validated snapshots-dir file.
// Same traversal/symlink containment as resolveLocalAlert but no
// size cap — an oversized alert must still be deletable.
// Returns (deleted, httpStatus, err); missing file is 404.
func (s *server) deleteLocalAlertFile(name string) (bool, int, error) {
	prepared, status, err := s.prepareLocalAlertDelete(name)
	if err != nil {
		return false, status, err
	}
	return prepared.execute()
}

// deleteServerAlertFile calls CybermanServer v6
// DELETE /api/files/<name> with bearer token + pinned TLS.
// Returns (deleted, httpStatus, err); missing file is 404 so the
// caller can tolerate an already-gone thumbnail.
func (s *server) deleteServerAlertFile(name string) (bool, int, error) {
	base, err := s.serverBase()
	if err != nil {
		return false, 502, err
	}
	client := apiclient.PinnedHTTPClient(10*time.Second, s.settings.Get().ServerTLSFingerprint)
	req, err := http.NewRequest(http.MethodDelete, base+"/api/files/"+url.PathEscape(name), nil)
	if err != nil {
		return false, 502, fmt.Errorf("%s", serverOfflineMsg)
	}
	s.addServerAuth(req)
	resp, err := client.Do(req)
	if err != nil {
		if strings.Contains(err.Error(), "certificate fingerprint mismatch") ||
			strings.Contains(err.Error(), "server presented no certificate") {
			return false, 502, fmt.Errorf("CybermanServer TLS fingerprint mismatch — re-pair with the fingerprint from the server update output")
		}
		return false, 502, fmt.Errorf("%s", serverOfflineMsg)
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
	switch resp.StatusCode {
	case 200:
		return true, 200, nil
	case 404:
		return false, 404, fmt.Errorf("alert not found on CybermanServer")
	case 401, 403:
		return false, 502, fmt.Errorf("CybermanServer rejected the token — paste the current serverToken in Settings and Save")
	case 429:
		return false, 502, fmt.Errorf("CybermanServer returned 429 — too many wrong-token attempts; wait a minute, then try again")
	default:
		return false, 502, fmt.Errorf("CybermanServer returned %d deleting %s (needs CybermanServer v6 for delete)", resp.StatusCode, name)
	}
}

// sanitizeUpstreamError keeps a useful upstream message without
// leaking the token or control characters into our response.
func sanitizeUpstreamError(msg, token string) string {
	if token != "" {
		msg = strings.ReplaceAll(msg, token, "[redacted]")
	}
	msg = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return ' '
		}
		return r
	}, msg)
	msg = strings.TrimSpace(msg)
	if len(msg) > 200 {
		msg = msg[:200]
	}
	return msg
}

// relatedAlertNames returns every filename belonging to the same
// alert as name, using CybermanWatch's actual pairing rule
// (alertDeleteNames): same stem photo/video/thumbnail variants,
// whichever member was requested. Nothing else is related — a
// similar name or matching extension is not enough.
func relatedAlertNames(name string) map[string]bool {
	stem := strings.TrimSuffix(name, filepath.Ext(name))
	if strings.HasSuffix(strings.ToLower(stem), "-thumb") {
		stem = stem[:len(stem)-len("-thumb")]
	}
	related := map[string]bool{}
	if stem == "" {
		return related
	}
	for _, cand := range []string{
		stem + ".jpg", stem + ".jpeg", stem + ".mp4",
		stem + "-thumb.jpg", stem + "-thumb.jpeg",
	} {
		related[cand] = true
	}
	return related
}

// parsePhoneDeleted strictly validates the phone's "deleted"
// field against the requested alert: a non-empty array of valid
// alert names (duplicates deduplicated), partitioned into names
// related to the requested alert and unrelated names. Malformed
// structure/names return ok=false and confirm nothing.
func parsePhoneDeleted(out map[string]any, requested string) (related, unrelated []string, ok bool) {
	raw, isArray := out["deleted"].([]any)
	if !isArray || len(raw) == 0 {
		return nil, nil, false
	}
	allowed := relatedAlertNames(requested)
	seen := map[string]bool{}
	for _, v := range raw {
		name, isString := v.(string)
		if !isString || !validAlertName(name) {
			return nil, nil, false
		}
		if seen[name] {
			continue
		}
		seen[name] = true
		if allowed[name] {
			related = append(related, name)
		} else {
			unrelated = append(unrelated, name)
		}
	}
	return related, unrelated, true
}

func containsName(names []string, want string) bool {
	for _, n := range names {
		if n == want {
			return true
		}
	}
	return false
}

// deletePhoneAlert calls CybermanWatch
// DELETE /api/camera/alerts/<name> (token + pinned TLS) and
// requires an explicit application-level success: HTTP 200 with
// ok:true and a well-formed deleted list containing the
// requested filename and only its legitimate paired
// photo/video/thumbnail names. Missing/false ok, malformed
// JSON/deleted field, a missing requested name, or unrelated
// filenames are failures; unrelated names are never reported
// (a well-formed related partial list on explicit ok:false is
// reported accurately). Returns (deleted, httpStatus, err).
func (s *server) deletePhoneAlert(name string) ([]string, int, error) {
	st := s.settings.Get()
	host := strings.TrimSpace(st.PhoneHost)
	if host == "" || strings.ContainsAny(host, "/\\ \t") ||
		strings.Contains(host, "://") || st.PhoneToken == "" {
		return nil, 502, fmt.Errorf("phone IP/token not set in Settings")
	}
	port := st.PhonePort
	if port <= 0 || port > 65535 {
		port = 8770
	}
	scheme := "http"
	if strings.TrimSpace(st.PhoneTLSFingerprint) != "" {
		scheme = "https"
	}
	upstream := apiclient.BaseURL(scheme, host, port) +
		"/api/camera/alerts/" + url.PathEscape(name)
	req, err := http.NewRequest(http.MethodDelete, upstream, nil)
	if err != nil {
		return nil, 502, fmt.Errorf("phone unreachable or delete unsupported (needs CybermanWatch v2.3.1+)")
	}
	req.Header.Set("Authorization", "Bearer "+st.PhoneToken)
	client := apiclient.PinnedHTTPClient(10*time.Second, st.PhoneTLSFingerprint)
	resp, err := client.Do(req)
	if err != nil {
		if strings.Contains(err.Error(), "certificate fingerprint mismatch") ||
			strings.Contains(err.Error(), "server presented no certificate") {
			return nil, 502, fmt.Errorf("phone TLS fingerprint mismatch — re-pair it in Settings")
		}
		return nil, 502, fmt.Errorf("phone unreachable or delete unsupported (needs CybermanWatch v2.3.1+)")
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, (64<<10)+1))
	if err != nil || len(data) > 64<<10 {
		return nil, 502, fmt.Errorf("phone sent an unreadable delete response")
	}
	var out map[string]any
	decodeErr := json.Unmarshal(data, &out)
	upstreamMsg := ""
	if decodeErr == nil && out != nil {
		if m, ok := out["error"].(string); ok {
			upstreamMsg = sanitizeUpstreamError(m, st.PhoneToken)
		}
	}
	switch {
	case resp.StatusCode == 401 || resp.StatusCode == 403:
		return nil, 502, fmt.Errorf("phone unauthorized — check token in Settings")
	case resp.StatusCode == 404:
		return nil, 404, fmt.Errorf("alert not found on phone")
	case resp.StatusCode == 429:
		return nil, 502, fmt.Errorf("phone returned 429 — too many attempts; wait a minute, then try again")
	case resp.StatusCode != 200:
		// CybermanWatch reports partial deletion as HTTP 500 with
		// ok:false + deleted list; report only confirmed files
		// related to the requested alert.
		if decodeErr == nil && out != nil {
			if okVal, isBool := out["ok"].(bool); isBool && !okVal {
				if related, _, deletedOK := parsePhoneDeleted(out, name); deletedOK && len(related) > 0 {
					if upstreamMsg != "" {
						return related, 502, fmt.Errorf("phone delete failed: %s", upstreamMsg)
					}
					return related, 502, fmt.Errorf("phone did not confirm deletion")
				}
			}
		}
		if upstreamMsg != "" {
			return nil, 502, fmt.Errorf("phone delete failed: %s", upstreamMsg)
		}
		return nil, 502, fmt.Errorf("phone delete failed (HTTP %d; needs CybermanWatch v2.3.1+)", resp.StatusCode)
	}
	if decodeErr != nil || out == nil {
		return nil, 502, fmt.Errorf("phone sent a malformed delete response — deletion not confirmed")
	}
	okVal, isBool := out["ok"].(bool)
	related, unrelated, deletedOK := parsePhoneDeleted(out, name)
	if !isBool || !okVal {
		// Explicit ok:false may carry a well-formed partial list;
		// report only confirmed files related to this alert.
		// Missing/non-bool ok confirms nothing.
		if isBool && deletedOK && len(related) > 0 {
			if upstreamMsg != "" {
				return related, 502, fmt.Errorf("phone delete failed: %s", upstreamMsg)
			}
			return related, 502, fmt.Errorf("phone did not confirm deletion")
		}
		if upstreamMsg != "" {
			return nil, 502, fmt.Errorf("phone delete failed: %s", upstreamMsg)
		}
		return nil, 502, fmt.Errorf("phone did not confirm deletion")
	}
	if !deletedOK {
		return nil, 502, fmt.Errorf("phone sent a malformed deleted list — deletion not confirmed")
	}
	if len(unrelated) > 0 {
		// Phone claims files outside this alert were deleted;
		// never report those, and do not call this a success.
		return related, 502, fmt.Errorf("phone reported deleting unrelated files — deletion not confirmed")
	}
	if !containsName(related, name) {
		return related, 502, fmt.Errorf("phone did not confirm deleting %s", name)
	}
	return related, 200, nil
}

// handleCameraAlertDelete: POST /api/camera/alert/delete
// {source,name,thumbnailName?}. The UI confirms first; this
// handler validates strictly and deletes the paired set.
// A missing thumbnail is tolerated (already gone); a missing
// main file is 404. Partial deletes report what was removed.
func (s *server) handleCameraAlertDelete(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, 405, map[string]any{"ok": false, "error": "POST only"})
		return
	}
	var req alertDeleteRequest
	if !decodeStrictJSON(w, r, 4096, &req) {
		return
	}
	files, err := alertDeleteFiles(req)
	if err != nil {
		writeJSON(w, 400, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	deleted := []string{}
	fail := func(status int, err error) {
		writeJSON(w, status, map[string]any{
			"ok": false, "error": err.Error(),
			"source": req.Source, "deleted": deleted,
		})
	}
	switch req.Source {
	case "phone":
		// The phone deletes its whole photo+video+thumb set and
		// must explicitly confirm with ok:true + deleted list.
		phoneDeleted, status, err := s.deletePhoneAlert(req.Name)
		deleted = append(deleted, phoneDeleted...)
		if err != nil {
			fail(status, err)
			return
		}
	case "mac", "server":
		for i, name := range files {
			var ok bool
			var status int
			var err error
			if req.Source == "mac" {
				ok, status, err = s.deleteLocalAlertFile(name)
			} else {
				ok, status, err = s.deleteServerAlertFile(name)
			}
			if ok {
				deleted = append(deleted, name)
				continue
			}
			if i > 0 && status == 404 {
				continue // thumbnail already gone; main deleted
			}
			fail(status, err)
			return
		}
	}
	writeJSON(w, 200, map[string]any{
		"ok": true, "source": req.Source, "deleted": deleted,
	})
}

// --- LAN variants (Mac-token guard applied in lan.go) ---
// Local Mac alerts only; the phone/watch never needs the iPhone
// server to see what the Mac camera caught.

// handleLanCameraAlertDelete: POST /api/lan/camera/alert/delete
// {name,thumbnailName?} — Mac-token guard in lan.go. Source is
// forced to local Mac snapshots; paired variants go too, missing
// paired files tolerated, missing main is 404.
func (s *server) handleLanCameraAlertDelete(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, 405, map[string]any{"ok": false, "error": "POST only"})
		return
	}
	var req alertDeleteRequest
	if !decodeStrictJSON(w, r, 4096, &req) {
		return
	}
	req.Source = "mac"
	files, err := alertDeleteFiles(req)
	if err != nil {
		writeJSON(w, 400, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	// Paired variants the caller may not have named.
	stem := strings.TrimSuffix(req.Name, filepath.Ext(req.Name))
	for _, cand := range []string{stem + ".jpg", stem + ".jpeg",
		stem + "-thumb.jpg", stem + "-thumb.jpeg", stem + ".mp4"} {
		found := false
		for _, f := range files {
			if f == cand {
				found = true
			}
		}
		if !found {
			files = append(files, cand)
		}
	}
	deleted := []string{}
	for i, name := range files {
		ok, status, err := s.deleteLocalAlertFile(name)
		if ok {
			deleted = append(deleted, name)
			continue
		}
		if i > 0 && status == 404 {
			continue
		}
		writeJSON(w, status, map[string]any{
			"ok": false, "error": err.Error(), "deleted": deleted})
		return
	}
	writeJSON(w, 200, map[string]any{
		"ok": true, "source": "mac", "deleted": deleted})
}

// handleLanCameraAlerts: GET /api/lan/camera/alerts?limit=30
// Video alerts carry type/thumbnailName/durationSec.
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
// Images (incl. thumbnails) return {ok,name,imageBase64} as
// before; mp4 returns {ok,name,type:"video",videoBase64}
// (25 MB cap via readLocalAlert).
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
	if isVideoName(name) {
		writeJSON(w, 200, map[string]any{
			"ok":          true,
			"name":        name,
			"type":        "video",
			"videoBase64": base64.StdEncoding.EncodeToString(data),
		})
		return
	}
	writeJSON(w, 200, map[string]any{
		"ok":          true,
		"name":        name,
		"imageBase64": base64.StdEncoding.EncodeToString(data),
	})
}
