package app

import (
	"bytes"
	"cyberman-command-center/internal/config"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func fakeCybermanServer(t *testing.T) (*server, *[]string) {
	t.Helper()
	var uploaded []string
	mux := http.NewServeMux()
	mux.HandleFunc("/api/status", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "name": "CybermanServer", "version": 3,
			"battery":    map[string]any{"percent": 97, "charging": false, "health": 85, "cycles": 805, "text": "on battery · health 85% · 805 cycles"},
			"uptimeText": "2d 3h", "storage": map[string]any{"text": "18.1 GB used of 32.0 GB (13.9 GB free)"},
			"load": []float64{0.1, 0.2, 0.3}, "address": "192.168.254.82", "port": 8000})
	})
	mux.HandleFunc("/api/files", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "files": []any{
			map[string]any{"name": "snap-1.jpg", "size": 12345, "modified": 1765000000}}})
	})
	mux.HandleFunc("/files/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/jpeg")
		_, _ = w.Write([]byte("\xff\xd8fakejpeg"))
	})
	mux.HandleFunc("/files/upload", func(w http.ResponseWriter, r *http.Request) {
		_, header, err := r.FormFile("file")
		if err != nil {
			http.Error(w, "bad", 400)
			return
		}
		uploaded = append(uploaded, header.Filename)
		w.WriteHeader(200)
	})
	ts := httptest.NewServer(mux)
	t.Cleanup(ts.Close)
	u, _ := url.Parse(ts.URL)
	port, _ := strconv.Atoi(u.Port())
	st, err := config.Load(filepath.Join(t.TempDir(), "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	_ = st.Update(config.Settings{ServerHost: u.Hostname()})
	_ = st.Update(config.Settings{ServerPort: port})
	return &server{settings: st}, &uploaded
}

func TestCybermanServerProxy(t *testing.T) {
	s, uploaded := fakeCybermanServer(t)

	sec := s.serverSection()
	if !sec.Connected {
		t.Fatalf("server section not connected: %s", sec.Reason)
	}
	if _, err := s.serverGetJSON("/etc/passwd"); err == nil {
		t.Fatal("non-allowlisted path must be refused")
	}

	rec := httptest.NewRecorder()
	s.handleServerFiles(rec, httptest.NewRequest("GET", "/api/ui/server/files", nil))
	if !strings.Contains(rec.Body.String(), "snap-1.jpg") {
		t.Fatalf("files list missing snap: %s", rec.Body.String())
	}

	rec = httptest.NewRecorder()
	s.handleServerDownload(rec, httptest.NewRequest("GET", "/api/ui/server/download?thumb=1&name=snap-1.jpg", nil))
	if rec.Code != 200 || !strings.Contains(rec.Header().Get("Content-Disposition"), "inline") {
		t.Fatalf("thumb download failed: %d %s", rec.Code, rec.Header().Get("Content-Disposition"))
	}

	for _, bad := range []string{"../etc/passwd", ".hidden", "a/b.jpg", ""} {
		rec = httptest.NewRecorder()
		s.handleServerDownload(rec, httptest.NewRequest("GET", "/api/ui/server/download?name="+url.QueryEscape(bad), nil))
		if rec.Code != 400 {
			t.Fatalf("bad name %q: got %d", bad, rec.Code)
		}
	}
	rec = httptest.NewRecorder()
	s.handleServerDownload(rec, httptest.NewRequest("GET", "/api/ui/server/download?thumb=1&name=notes.txt", nil))
	if rec.Code != 400 {
		t.Fatalf("non-image thumb: got %d", rec.Code)
	}

	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	part, _ := mw.CreateFormFile("file", "hello.txt")
	_, _ = part.Write([]byte("hi"))
	_ = mw.Close()
	req := httptest.NewRequest("POST", "/api/ui/server/upload", &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	rec = httptest.NewRecorder()
	s.handleServerUpload(rec, req)
	if !strings.Contains(rec.Body.String(), `"ok":true`) || len(*uploaded) != 1 || (*uploaded)[0] != "hello.txt" {
		t.Fatalf("upload failed: %s uploaded=%v", rec.Body.String(), *uploaded)
	}
	_ = io.Discard
}

func TestCybermanServerOfflineHonest(t *testing.T) {
	st, err := config.Load(filepath.Join(t.TempDir(), "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	_ = st.Update(config.Settings{ServerHost: "127.0.0.1"})
	_ = st.Update(config.Settings{ServerPort: 1}) // nothing listening
	s := &server{settings: st}
	sec := s.serverSection()
	if sec.Connected || !strings.Contains(sec.Reason, "re-jailbreak") {
		t.Fatalf("offline reason not honest: %+v", sec)
	}
}

func TestSanitizeServerFilename(t *testing.T) {
	if sanitizeServerFilename("snap 1.jpg") == "" {
		t.Fatal("plain name refused")
	}
	for _, bad := range []string{"../x", ".x", "a/b", `a\b`, ""} {
		if sanitizeServerFilename(bad) != "" {
			t.Fatalf("bad name %q accepted", bad)
		}
	}
}
