package app

import (
	"cyberman-command-center/internal/camera"
	"cyberman-command-center/internal/config"
	"cyberman-command-center/internal/version"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func writeAlert(t *testing.T, dir, name string, data []byte, mod time.Time) {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, mod, mod); err != nil {
		t.Fatal(err)
	}
}

// alertsTestServer: local snapshots dir + CybermanServer pointed at a
// dead port (offline) unless the caller rewires settings.
func alertsTestServer(t *testing.T) (*server, string) {
	t.Helper()
	dir := t.TempDir()
	st, err := config.Load(filepath.Join(t.TempDir(), "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	_ = st.Update(config.Settings{ServerHost: "127.0.0.1"})
	_ = st.Update(config.Settings{ServerPort: 1}) // nothing listening: server offline
	_ = st.Update(config.Settings{MacToken: "test-mac-token"})
	return &server{settings: st, macCam: camera.New(), alertsDir: dir}, dir
}

func decodeAlerts(t *testing.T, rec *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var out map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("bad JSON %q: %v", rec.Body.String(), err)
	}
	return out
}

func alertNames(t *testing.T, out map[string]any) []string {
	t.Helper()
	raw, _ := out["alerts"].([]any)
	names := []string{}
	for _, a := range raw {
		names = append(names, a.(map[string]any)["name"].(string))
	}
	return names
}

func TestCameraAlertsLocalOnlyServerOffline(t *testing.T) {
	s, dir := alertsTestServer(t)
	base := time.Unix(1765000000, 0)
	writeAlert(t, dir, "mac-motion-old.jpg", []byte("\xff\xd8old"), base)
	writeAlert(t, dir, "mac-motion-new.jpg", []byte("\xff\xd8newer!"), base.Add(time.Hour))
	writeAlert(t, dir, "notes.txt", []byte("not an image"), base.Add(2*time.Hour))

	rec := httptest.NewRecorder()
	s.handleCameraAlerts(rec, httptest.NewRequest("GET", "/api/camera/alerts", nil))
	if rec.Code != 200 {
		t.Fatalf("alerts: got %d body %s", rec.Code, rec.Body)
	}
	out := decodeAlerts(t, rec)
	if out["ok"] != true || out["serverOnline"] != false {
		t.Fatalf("offline server must be reported, local still ok: %v", out)
	}
	if _, ok := out["serverError"].(string); !ok || out["serverError"] == "" {
		t.Fatalf("serverError missing: %v", out)
	}
	names := alertNames(t, out)
	if len(names) != 2 || names[0] != "mac-motion-new.jpg" || names[1] != "mac-motion-old.jpg" {
		t.Fatalf("want newest-first local images only, got %v", names)
	}
	first := out["alerts"].([]any)[0].(map[string]any)
	if first["source"] != "mac" || first["size"].(float64) != 8 ||
		int64(first["timeUnixMs"].(float64)) != base.Add(time.Hour).UnixMilli() {
		t.Fatalf("alert metadata wrong: %v", first)
	}

	// Local image serving: inline by default, attachment on download.
	rec = httptest.NewRecorder()
	s.handleCameraAlertLocal(rec, httptest.NewRequest("GET",
		"/api/camera/alert/local?name=mac-motion-new.jpg", nil))
	if rec.Code != 200 || rec.Header().Get("Content-Type") != "image/jpeg" ||
		!strings.Contains(rec.Header().Get("Content-Disposition"), "inline") ||
		rec.Body.String() != "\xff\xd8newer!" {
		t.Fatalf("local serve: %d %q %q", rec.Code,
			rec.Header().Get("Content-Type"), rec.Body.String())
	}
	rec = httptest.NewRecorder()
	s.handleCameraAlertLocal(rec, httptest.NewRequest("GET",
		"/api/camera/alert/local?download=1&name=mac-motion-new.jpg", nil))
	if !strings.Contains(rec.Header().Get("Content-Disposition"), "attachment") {
		t.Fatalf("download disposition: %q", rec.Header().Get("Content-Disposition"))
	}
}

func TestCameraAlertsMergeDedupeServer(t *testing.T) {
	// Fake CybermanServer: one name that also exists locally (dedupe,
	// local wins), one server-only image, one non-image, one bad name.
	mux := http.NewServeMux()
	mux.HandleFunc("/api/files", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "files": []any{
			map[string]any{"name": "mac-motion-dup.jpg", "size": 999, "modified": 1765003600},
			map[string]any{"name": "phone-motion-1.jpg", "size": 555, "modified": 1765007200},
			map[string]any{"name": "readme.txt", "size": 10, "modified": 1765010800},
			map[string]any{"name": "../evil.jpg", "size": 10, "modified": 1765010800},
		}})
	})
	mux.HandleFunc("/files/", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("\xff\xd8serverjpeg"))
	})
	ts := httptest.NewServer(mux)
	defer ts.Close()
	u, _ := url.Parse(ts.URL)
	port, _ := strconv.Atoi(u.Port())

	s, dir := alertsTestServer(t)
	_ = s.settings.Update(config.Settings{ServerHost: u.Hostname()})
	_ = s.settings.Update(config.Settings{ServerPort: port})
	writeAlert(t, dir, "mac-motion-dup.jpg", []byte("\xff\xd8local"),
		time.Unix(1765000000, 0))

	rec := httptest.NewRecorder()
	s.handleCameraAlerts(rec, httptest.NewRequest("GET", "/api/camera/alerts", nil))
	out := decodeAlerts(t, rec)
	if out["serverOnline"] != true || out["serverError"] != "" {
		t.Fatalf("server should be online: %v", out)
	}
	names := alertNames(t, out)
	if len(names) != 2 || names[0] != "phone-motion-1.jpg" || names[1] != "mac-motion-dup.jpg" {
		t.Fatalf("merged newest-first deduped list wrong: %v", names)
	}
	alerts := out["alerts"].([]any)
	if alerts[0].(map[string]any)["source"] != "server" {
		t.Fatalf("server-only alert source: %v", alerts[0])
	}
	dup := alerts[1].(map[string]any)
	if dup["source"] != "mac" || dup["size"].(float64) != 7 {
		t.Fatalf("dedupe must prefer local copy: %v", dup)
	}

	// Server image proxy serves images only.
	rec = httptest.NewRecorder()
	s.handleCameraAlertServer(rec, httptest.NewRequest("GET",
		"/api/camera/alert/server?name=phone-motion-1.jpg", nil))
	if rec.Code != 200 || rec.Body.String() != "\xff\xd8serverjpeg" ||
		rec.Header().Get("Content-Type") != "image/jpeg" {
		t.Fatalf("server serve: %d %q", rec.Code, rec.Body.String())
	}
	for _, bad := range []string{"../evil.jpg", "readme.txt", "a/b.jpg", ""} {
		rec = httptest.NewRecorder()
		s.handleCameraAlertServer(rec, httptest.NewRequest("GET",
			"/api/camera/alert/server?name="+url.QueryEscape(bad), nil))
		if rec.Code != 400 {
			t.Fatalf("server bad name %q: got %d", bad, rec.Code)
		}
	}

	// mergeAlerts cap.
	many := []cameraAlert{}
	for i := 0; i < 70; i++ {
		many = append(many, cameraAlert{
			Name:       fmt.Sprintf("mac-motion-%02d.jpg", i),
			TimeUnixMs: int64(i), Source: "mac"})
	}
	if got := mergeAlerts(many, nil, alertCap); len(got) != 60 ||
		got[0].Name != "mac-motion-69.jpg" {
		t.Fatalf("merge cap/order: len=%d first=%v", len(got), got[0])
	}
}

func TestCameraAlertTraversalAndSymlink(t *testing.T) {
	s, dir := alertsTestServer(t)
	outside := t.TempDir()
	writeAlert(t, outside, "secret.jpg", []byte("\xff\xd8secret"), time.Now())
	writeAlert(t, dir, "mac-motion-ok.jpg", []byte("\xff\xd8ok"), time.Now())
	if err := os.Symlink(filepath.Join(outside, "secret.jpg"),
		filepath.Join(dir, "link.jpg")); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, "subdir.jpg"), 0o700); err != nil {
		t.Fatal(err)
	}

	// Symlink + directory never listed.
	local := s.listLocalAlerts()
	if len(local) != 1 || local[0].Name != "mac-motion-ok.jpg" {
		t.Fatalf("local list must skip symlink/dir: %v", local)
	}

	for _, bad := range []string{
		"../secret.jpg", "..\\secret.jpg", "a/b.jpg", "/etc/passwd.jpg",
		".hidden.jpg", "notes.txt", "mac-motion-ok.jpg\x00.png",
		"link.jpg", "subdir.jpg", "", "..", "mac-motion-ok",
		"mac-motion-ok.jpg/extra", "evil;.jpg",
	} {
		rec := httptest.NewRecorder()
		s.handleCameraAlertLocal(rec, httptest.NewRequest("GET",
			"/api/camera/alert/local?name="+url.QueryEscape(bad), nil))
		if rec.Code == 200 || strings.Contains(rec.Body.String(), "secret") {
			t.Fatalf("bad name %q served: %d %q", bad, rec.Code, rec.Body.String())
		}
		if _, status, err := s.readLocalAlert(bad); err == nil || status == 200 {
			t.Fatalf("readLocalAlert(%q) must fail", bad)
		}
	}
	// Missing but well-formed name is a clean 404.
	rec := httptest.NewRecorder()
	s.handleCameraAlertLocal(rec, httptest.NewRequest("GET",
		"/api/camera/alert/local?name=mac-motion-missing.jpg", nil))
	if rec.Code != 404 {
		t.Fatalf("missing: got %d want 404", rec.Code)
	}

	// Oversize image refused (sparse file just over the cap).
	big := filepath.Join(dir, "mac-motion-big.jpg")
	f, err := os.Create(big)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate(alertSizeCap + 1); err != nil {
		t.Fatal(err)
	}
	_ = f.Close()
	rec = httptest.NewRecorder()
	s.handleCameraAlertLocal(rec, httptest.NewRequest("GET",
		"/api/camera/alert/local?name=mac-motion-big.jpg", nil))
	if rec.Code != 413 {
		t.Fatalf("oversize: got %d want 413", rec.Code)
	}
}

func TestLanCameraAlertsAuthListAndImage(t *testing.T) {
	s, dir := alertsTestServer(t)
	base := time.Unix(1765000000, 0)
	for i := 0; i < 65; i++ {
		writeAlert(t, dir, fmt.Sprintf("mac-motion-%02d.jpg", i),
			[]byte(fmt.Sprintf("\xff\xd8img-%02d", i)),
			base.Add(time.Duration(i)*time.Minute))
	}
	mux := s.lanMux()
	auth := func(req *http.Request) *http.Request {
		req.Header.Set("Authorization", "Bearer test-mac-token")
		return req
	}

	// Both LAN alert routes need the Mac token.
	for _, path := range []string{
		"/api/lan/camera/alerts",
		"/api/lan/camera/alert?name=mac-motion-64.jpg",
	} {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
		if rec.Code != 401 {
			t.Fatalf("%s no token: got %d want 401", path, rec.Code)
		}
		rec = httptest.NewRecorder()
		req := httptest.NewRequest("GET", path, nil)
		req.Header.Set("Authorization", "Bearer wrong")
		mux.ServeHTTP(rec, req)
		if rec.Code != 401 {
			t.Fatalf("%s wrong token: got %d want 401", path, rec.Code)
		}
	}

	// Default limit 30, newest first, source mac.
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, auth(httptest.NewRequest("GET",
		"/api/lan/camera/alerts", nil)))
	out := decodeAlerts(t, rec)
	names := alertNames(t, out)
	if out["ok"] != true || len(names) != 30 ||
		names[0] != "mac-motion-64.jpg" || names[29] != "mac-motion-35.jpg" {
		t.Fatalf("LAN default list: ok=%v len=%d names=%v", out["ok"], len(names), names)
	}
	first := out["alerts"].([]any)[0].(map[string]any)
	if first["source"] != "mac" ||
		int64(first["timeUnixMs"].(float64)) != base.Add(64*time.Minute).UnixMilli() ||
		first["size"].(float64) <= 0 {
		t.Fatalf("LAN alert shape: %v", first)
	}

	// limit honored and capped at 60.
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, auth(httptest.NewRequest("GET",
		"/api/lan/camera/alerts?limit=2", nil)))
	if names := alertNames(t, decodeAlerts(t, rec)); len(names) != 2 {
		t.Fatalf("limit=2: %v", names)
	}
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, auth(httptest.NewRequest("GET",
		"/api/lan/camera/alerts?limit=500", nil)))
	if names := alertNames(t, decodeAlerts(t, rec)); len(names) != 60 {
		t.Fatalf("limit cap 60: got %d", len(names))
	}

	// Single image as base64; traversal refused even with auth.
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, auth(httptest.NewRequest("GET",
		"/api/lan/camera/alert?name=mac-motion-64.jpg", nil)))
	out = decodeAlerts(t, rec)
	decoded, err := base64.StdEncoding.DecodeString(out["imageBase64"].(string))
	if out["ok"] != true || out["name"] != "mac-motion-64.jpg" ||
		err != nil || string(decoded) != "\xff\xd8img-64" {
		t.Fatalf("LAN image: %v decoded=%q err=%v", out, decoded, err)
	}
	for _, bad := range []string{"../secret.jpg", "notes.txt", "a/b.jpg"} {
		rec = httptest.NewRecorder()
		mux.ServeHTTP(rec, auth(httptest.NewRequest("GET",
			"/api/lan/camera/alert?name="+url.QueryEscape(bad), nil)))
		if rec.Code != 400 {
			t.Fatalf("LAN bad name %q: got %d want 400", bad, rec.Code)
		}
	}

	// UI-only alert routes do not exist on the LAN mux.
	for _, path := range []string{"/api/camera/alerts", "/api/camera/alert/local?name=mac-motion-64.jpg"} {
		rec = httptest.NewRecorder()
		mux.ServeHTTP(rec, auth(httptest.NewRequest("GET", path, nil)))
		if rec.Code != 404 {
			t.Fatalf("LAN %s: got %d want 404", path, rec.Code)
		}
	}
}

func TestCameraAlertsUIV184(t *testing.T) {
	if version.Version != "1.10.3" {
		t.Fatalf("version.Version = %q, want 1.10.3", version.Version)
	}
	for _, want := range []string{
		// Recent-alerts strips integrated into the existing camera
		// cards (Joseph: no new Camera Alerts box/card), each with
		// View all opening the full per-camera history.
		`id="phoneRecentAlerts"`, `id="phoneAlertStrip"`,
		`id="macRecentAlerts"`, `id="macAlertStrip"`,
		`Recent alerts`,
		`onclick="openAlertHistory('phone')"`, `onclick="openAlertHistory('mac')"`,
		`>View all</button>`,
		`class="rastrip"`, `.rastrip{display:grid;grid-template-columns:repeat(3`,
		`const ALERT_PAGE=12,RECENT_ALERTS=3;`,
		// Mac = local snapshots; Phone = server phone-motion
		// snapshots (cyberman-motion-*/phone-*), silently absent
		// when CybermanServer is offline.
		`function alertKind(a)`, `'cyberman-motion-'`, `'phone-'`,
		`No Mac alerts yet`, `No phone alerts yet`,
		`'Phone Camera'`, `'Mac Camera'`, `alertWhen(a.timeUnixMs)`,
		`'Today '+t`, `'Yesterday '+t`,
		// View-all history overlay + pagination + lightbox/download
		`id="alertHistory"`, `id="alertHistoryTitle"`, `id="alertHistoryBody"`,
		`openAlertHistory(`, `closeAlertHistory()`, `renderAlertHistory()`,
		`onclick="loadCameraAlerts()"`, `>Refresh</button>`,
		`id="alertPager"`, `alertHistoryPageGo(-1)`, `alertHistoryPageGo(1)`,
		`/api/camera/alerts`, `/api/camera/alert/`,
		`id="alertLightbox"`, `openCameraAlert(`, `closeCameraAlert()`,
		`id="alertLightboxDownload"`, `&download=1`,
		`alertSrcLabel`, `fmtBytes(a.size)`,
	} {
		if !strings.Contains(uiHTML, want) {
			t.Fatalf("uiHTML missing %q", want)
		}
	}
	// Placement: phone strip inside Phone Security Camera card,
	// Mac strip inside Mac Camera card — and no separate alerts
	// card anywhere on the dashboard.
	idx := func(needle string) int {
		i := strings.Index(uiHTML, needle)
		if i < 0 {
			t.Fatalf("uiHTML missing %q", needle)
		}
		return i
	}
	phoneCard, phoneStrip := idx(`id="card-cameras"`), idx(`id="phoneAlertStrip"`)
	macCard, macStrip := idx(`id="card-maccamera"`), idx(`id="macAlertStrip"`)
	music := idx(`id="card-music"`)
	if !(phoneCard < phoneStrip && phoneStrip < macCard && macCard < macStrip && macStrip < music) {
		t.Fatalf("recent-alerts placement wrong: phoneCard=%d phoneStrip=%d macCard=%d macStrip=%d music=%d",
			phoneCard, phoneStrip, macCard, macStrip, music)
	}
	for _, banned := range []string{
		`id="card-camera-alerts"`, `alertscard`, `CAMERA ALERTS`,
		`href="#card-camera-alerts"`,
		// no server nag
		`id="alertServerNote"`, `id="alertCount"`,
		`CybermanServer offline — showing Mac snapshots.`,
		`Includes CybermanServer snapshots.`,
	} {
		if strings.Contains(uiHTML, banned) {
			t.Fatalf("uiHTML contains banned %q", banned)
		}
	}
}
