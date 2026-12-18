package app

import (
	"bytes"
	"cyberman-command-center/internal/config"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"
)

// CybermanServer v5 auth: a configured serverToken must ride as
// Authorization: Bearer on EVERY CybermanServer request — status,
// files list, file download, UI upload, camera uploadToServer,
// and the alert-file proxy. No token configured = no header
// (legacy pre-v5 server, unchanged behavior).
func TestServerTokenSentOnAllCybermanServerRequests(t *testing.T) {
	var mu sync.Mutex
	authByPath := map[string][]string{}
	record := func(r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		authByPath[r.URL.Path] = append(authByPath[r.URL.Path],
			r.Header.Get("Authorization"))
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/api/status", func(w http.ResponseWriter, r *http.Request) {
		record(r)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "version": 5})
	})
	mux.HandleFunc("/api/files", func(w http.ResponseWriter, r *http.Request) {
		record(r)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "files": []any{}})
	})
	mux.HandleFunc("/files/upload", func(w http.ResponseWriter, r *http.Request) {
		record(r)
		w.WriteHeader(200)
	})
	mux.HandleFunc("/files/", func(w http.ResponseWriter, r *http.Request) {
		record(r)
		_, _ = w.Write([]byte("\xff\xd8fakejpeg"))
	})
	ts := httptest.NewServer(mux)
	defer ts.Close()
	u, _ := url.Parse(ts.URL)
	port, _ := strconv.Atoi(u.Port())

	s := &server{settings: storeWith(t, config.Settings{
		ServerHost: u.Hostname(), ServerPort: port,
		ServerToken: "server-secret-token",
	})}

	if sec := s.serverSection(); !sec.Connected {
		t.Fatalf("status not connected: %s", sec.Reason)
	}
	rec := httptest.NewRecorder()
	s.handleServerFiles(rec, httptest.NewRequest("GET", "/api/ui/server/files", nil))
	if !strings.Contains(rec.Body.String(), `"ok":true`) {
		t.Fatalf("files list failed: %s", rec.Body.String())
	}
	rec = httptest.NewRecorder()
	s.handleServerDownload(rec, httptest.NewRequest("GET",
		"/api/ui/server/download?name=snap-1.jpg", nil))
	if rec.Code != 200 {
		t.Fatalf("download failed: %d %s", rec.Code, rec.Body.String())
	}
	rec = httptest.NewRecorder()
	s.handleCameraAlertServer(rec, httptest.NewRequest("GET",
		"/api/camera/alert/server?name=snap-1.jpg", nil))
	if rec.Code != 200 {
		t.Fatalf("alert proxy failed: %d %s", rec.Code, rec.Body.String())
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
	if !strings.Contains(rec.Body.String(), `"ok":true`) {
		t.Fatalf("UI upload failed: %s", rec.Body.String())
	}
	if err := s.uploadToServer("snap-2.jpg", []byte("jpeg")); err != nil {
		t.Fatalf("camera upload failed: %v", err)
	}

	mu.Lock()
	defer mu.Unlock()
	want := map[string]int{
		"/api/status": 1, "/api/files": 1,
		"/files/snap-1.jpg": 2, // download + alert proxy
		"/files/upload":     2, // UI upload + camera upload
	}
	for path, n := range want {
		got := authByPath[path]
		if len(got) != n {
			t.Fatalf("%s: %d requests, want %d (all: %v)", path, len(got), n, authByPath)
		}
		for _, auth := range got {
			if auth != "Bearer server-secret-token" {
				t.Fatalf("%s: Authorization %q, want bearer server token", path, auth)
			}
		}
	}
}

// No serverToken configured: no Authorization header at all, so a
// legacy pre-v5 CybermanServer keeps working exactly as before.
// A 401 from a v5 server names serverToken as the thing to check
// without ever echoing a token value.
func TestServerTokenAbsentLegacyAndUnauthorizedHint(t *testing.T) {
	var gotAuth []string
	var mu sync.Mutex
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		gotAuth = append(gotAuth, r.Header.Get("Authorization"))
		mu.Unlock()
		if r.URL.Path == "/api/status" && r.Header.Get("Authorization") != "" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "version": 3})
	}))
	defer srv.Close()
	u, _ := url.Parse(srv.URL)
	port, _ := strconv.Atoi(u.Port())

	legacy := &server{settings: storeWith(t, config.Settings{
		ServerHost: u.Hostname(), ServerPort: port,
	})}
	if sec := legacy.serverSection(); !sec.Connected {
		t.Fatalf("legacy status not connected: %s", sec.Reason)
	}
	mu.Lock()
	if len(gotAuth) != 1 || gotAuth[0] != "" {
		t.Fatalf("legacy request Authorization = %v, want one empty header", gotAuth)
	}
	mu.Unlock()

	wrong := &server{settings: storeWith(t, config.Settings{
		ServerHost: u.Hostname(), ServerPort: port,
		ServerToken: "wrong-token-value",
	})}
	sec := wrong.serverSection()
	if sec.Connected {
		t.Fatal("401 status must not report connected")
	}
	if !strings.Contains(sec.Reason, "401") ||
		!strings.Contains(sec.Reason, "serverToken") {
		t.Fatalf("401 reason lacks serverToken hint: %q", sec.Reason)
	}
	if strings.Contains(sec.Reason, "wrong-token-value") {
		t.Fatal("401 reason leaks token value")
	}
}
