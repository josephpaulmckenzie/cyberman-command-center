package app

import (
	"bytes"
	"cyberman-command-center/internal/apiclient"
	"cyberman-command-center/internal/config"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"
)

// Fake CybermanServer v5 over TLS: bearer auth on every endpoint,
// dashboard/lights/files HTML with absolute links, upload/download.
func fakeV5(t *testing.T) (*httptest.Server, *[]string, *sync.Mutex) {
	t.Helper()
	var mu sync.Mutex
	var seen []string
	mux := http.NewServeMux()
	auth := func(h http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			mu.Lock()
			seen = append(seen, r.Method+" "+r.URL.Path+" auth="+r.Header.Get("Authorization"))
			mu.Unlock()
			if r.Header.Get("Authorization") != "Bearer v5-secret-token" {
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = w.Write([]byte(`{"ok":false,"error":"unauthorized"}`))
				return
			}
			h(w, r)
		}
	}
	mux.HandleFunc("/", auth(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(`<a href="/lights/">Lights</a><a href="/files/">Files</a><form method="post" action="/logout"></form>`))
	}))
	mux.HandleFunc("/lights/", auth(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		if r.Method == http.MethodPost {
			_, _ = w.Write([]byte(`<p>lights updated</p><a href="/">Dashboard</a>`))
			return
		}
		_, _ = w.Write([]byte(`<form method="post" action="/lights/"><input name="action"></form>`))
	}))
	mux.HandleFunc("/api/status", auth(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "version": "5"})
	}))
	mux.HandleFunc("/api/files", auth(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "files": []any{
			map[string]any{"name": "snap-1.jpg", "size": 4}}})
	}))
	mux.HandleFunc("/files/", auth(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/files/" {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write([]byte(`<a href="/files/snap-1.jpg">snap</a><form method="post" action="/files/upload" enctype="multipart/form-data"></form>`))
			return
		}
		w.Header().Set("Content-Disposition", `attachment; filename="snap-1.jpg"`)
		_, _ = w.Write([]byte("jpeg"))
	}))
	mux.HandleFunc("/files/upload", auth(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	mux.HandleFunc("/redir-external", auth(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "https://example.com/evil", http.StatusFound)
	}))
	srv := httptest.NewTLSServer(mux)
	t.Cleanup(srv.Close)
	return srv, &seen, &mu
}

func v5Server(t *testing.T, srv *httptest.Server, token, fp string) *server {
	t.Helper()
	host, port, realFP := tlsHostPortFP(t, srv)
	if fp == "" {
		fp = realFP
	}
	return &server{settings: storeWith(t, config.Settings{
		ServerHost: host, ServerPort: port,
		ServerToken: token, ServerTLSFingerprint: fp,
	})}
}

func TestCybermanServerV5PairingEndToEnd(t *testing.T) {
	srv, seen, mu := fakeV5(t)
	s := v5Server(t, srv, "v5-secret-token", "")

	// Status + files + test endpoint.
	if sec := s.serverSection(); !sec.Connected || sec.Data["version"] != "5" {
		t.Fatalf("status = %+v", sec)
	}
	if out := serverTest(t, s); out["ok"] != true {
		t.Fatalf("test endpoint = %v", out)
	}
	rec := httptest.NewRecorder()
	s.handleServerFiles(rec, httptest.NewRequest("GET", "/api/ui/server/files", nil))
	if !strings.Contains(rec.Body.String(), "snap-1.jpg") {
		t.Fatalf("files = %s", rec.Body)
	}
	// Download + alert-file proxy.
	for _, h := range []http.HandlerFunc{s.handleServerDownload, s.handleCameraAlertServer} {
		rec = httptest.NewRecorder()
		h(rec, httptest.NewRequest("GET", "/x?name=snap-1.jpg", nil))
		if rec.Code != 200 || rec.Body.String() != "jpeg" {
			t.Fatalf("download/alert = %d %q", rec.Code, rec.Body)
		}
	}
	// Upload via UI handler + camera upload.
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
		t.Fatalf("upload = %s", rec.Body)
	}
	if err := s.uploadToServer("snap-2.jpg", []byte("jpeg")); err != nil {
		t.Fatalf("camera upload: %v", err)
	}
	// Browser proxy: dashboard + lights + form POST, links rewritten,
	// token nowhere in browser-visible output.
	for _, tc := range []struct{ method, path, body, ct, want string }{
		{"GET", "/api/ui/server/proxy/", "", "", `href="/api/ui/server/proxy/lights/"`},
		{"GET", "/api/ui/server/proxy/lights/", "", "", `action="/api/ui/server/proxy/lights/"`},
		{"POST", "/api/ui/server/proxy/lights/", "action=on", "application/x-www-form-urlencoded", "lights updated"},
		{"GET", "/api/ui/server/proxy/files/snap-1.jpg", "", "", "jpeg"},
	} {
		rec = httptest.NewRecorder()
		r := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
		if tc.ct != "" {
			r.Header.Set("Content-Type", tc.ct)
		}
		// Browser-supplied credentials must be ignored, not forwarded.
		r.Header.Set("Authorization", "Bearer browser-junk")
		r.Header.Set("Cookie", "session=junk")
		s.handleServerProxy(rec, r)
		if rec.Code != 200 || !strings.Contains(rec.Body.String(), tc.want) {
			t.Fatalf("proxy %s %s = %d %q", tc.method, tc.path, rec.Code, rec.Body)
		}
		if strings.Contains(rec.Body.String(), "v5-secret-token") ||
			strings.Contains(fmt.Sprint(rec.Header()), "v5-secret-token") {
			t.Fatal("proxy leaked token to browser")
		}
	}
	mu.Lock()
	defer mu.Unlock()
	for _, line := range *seen {
		if !strings.HasSuffix(line, "auth=Bearer v5-secret-token") {
			t.Fatalf("upstream saw wrong/absent auth: %q", line)
		}
	}
}

func TestCybermanServerV5Negative(t *testing.T) {
	srv, seen, mu := fakeV5(t)

	// Wrong token: 401, error names the setting, never the value.
	s := v5Server(t, srv, "wrong-token-value", "")
	sec := s.serverSection()
	if sec.Connected || !strings.Contains(sec.Reason, "401") ||
		strings.Contains(sec.Reason, "wrong-token-value") {
		t.Fatalf("wrong token = %+v", sec)
	}
	// Missing token against v5: rejected.
	s = v5Server(t, srv, "", "")
	if sec := s.serverSection(); sec.Connected {
		t.Fatal("missing token must be rejected by v5")
	}
	// Wrong fingerprint: request never reaches the server (no auth
	// transmitted to an unverified peer), no HTTP fallback.
	mu.Lock()
	before := len(*seen)
	mu.Unlock()
	s = v5Server(t, srv, "v5-secret-token", strings.Repeat("00", 32))
	sec = s.serverSection()
	if sec.Connected || !strings.Contains(sec.Reason, "fingerprint mismatch") {
		t.Fatalf("wrong pin = %+v", sec)
	}
	mu.Lock()
	if len(*seen) != before {
		t.Fatal("request reached server despite pin mismatch")
	}
	mu.Unlock()
	// Unavailable server: useful error, no token leak.
	s = &server{settings: storeWith(t, config.Settings{
		ServerHost: "127.0.0.1", ServerPort: 1,
		ServerToken:          "v5-secret-token",
		ServerTLSFingerprint: strings.Repeat("ab", 32),
	})}
	sec = s.serverSection()
	if sec.Connected || sec.Reason == "" ||
		strings.Contains(sec.Reason, "v5-secret-token") {
		t.Fatalf("unavailable = %+v", sec)
	}
	// Proxy allowlist: traversal, SSRF shapes, login/logout, query
	// tokens, wrong methods all refused before any upstream call.
	s = v5Server(t, srv, "v5-secret-token", "")
	for _, tc := range []struct{ method, path string }{
		{"GET", "/api/ui/server/proxy/login"},
		{"POST", "/api/ui/server/proxy/logout"},
		{"GET", "/api/ui/server/proxy/files/../api/status"},
		{"GET", "/api/ui/server/proxy//evil.example/x"},
		{"GET", "/api/ui/server/proxy/api/status?token=v5-secret-token"},
		{"DELETE", "/api/ui/server/proxy/lights/"},
		{"GET", "/api/ui/server/proxy/admin"},
		{"POST", "/api/ui/server/proxy/api/status"},
	} {
		rec := httptest.NewRecorder()
		s.handleServerProxy(rec, httptest.NewRequest(tc.method, tc.path, nil))
		if rec.Code != http.StatusNotFound {
			t.Fatalf("proxy %s %s = %d, want 404", tc.method, tc.path, rec.Code)
		}
		if strings.Contains(rec.Body.String(), "v5-secret-token") {
			t.Fatal("proxy error leaked token")
		}
	}
	// Legacy pre-v5 HTTP still works when explicitly configured
	// (no fingerprint, no token).
	legacy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "version": "3"})
	}))
	defer legacy.Close()
	u, _ := url.Parse(legacy.URL)
	port, _ := strconv.Atoi(u.Port())
	s = &server{settings: storeWith(t, config.Settings{
		ServerHost: u.Hostname(), ServerPort: port})}
	if sec := s.serverSection(); !sec.Connected {
		t.Fatalf("legacy HTTP = %+v", sec)
	}
}

// saveSettings regression: credentials are cleared only after a
// confirmed successful save; failures/network errors keep them.
// (JS behavior asserted on the shipped UI source + ordering.)
func TestSaveSettingsPreservesCredentialsOnFailure(t *testing.T) {
	i := strings.Index(uiHTML, "async function saveSettings()")
	j := strings.Index(uiHTML, "async function testServer()")
	if i < 0 || j < 0 || j < i {
		t.Fatal("saveSettings not found in UI")
	}
	fn := uiHTML[i:j]
	for _, want := range []string{
		"resp.ok", "data.ok!==true", "catch(e)",
		"nothing saved; your entries are kept",
		"clear credentials only after confirmed successful persistence",
	} {
		if !strings.Contains(fn, want) {
			t.Fatalf("saveSettings missing %q", want)
		}
	}
	clearAt := strings.Index(fn, "$('phoneToken').value=''")
	failAt := strings.Index(fn, "data.ok!==true")
	if clearAt < 0 || failAt < 0 || clearAt < failAt {
		t.Fatal("credentials cleared before failure check")
	}
	if strings.Count(fn, ".value=''") != 3 {
		t.Fatal("expected exactly the three credential clears, on success only")
	}
	// Dashboard links use the authenticated proxy, never direct.
	for _, want := range []string{
		`href="/api/ui/server/proxy/"`, `href="/api/ui/server/proxy/lights/"`,
		"Legacy HTTP (unencrypted)", "never downgrades to HTTP",
	} {
		if !strings.Contains(uiHTML, want) {
			t.Fatalf("uiHTML missing %q", want)
		}
	}
	if strings.Contains(uiHTML, "serverDashLink').href=scheme") {
		t.Fatal("direct server dashboard link still present")
	}
}

func TestClassifyTransportStates(t *testing.T) {
	fp := strings.Repeat("ab", 32)
	cases := []struct {
		fp   string
		err  error
		want string
	}{
		{"", nil, "http-legacy"},
		{fp, nil, "https-pinned"},
		{fp, fmt.Errorf("certificate fingerprint mismatch"), "https-pin-mismatch"},
		{fp, fmt.Errorf("connection refused"), "https-configured-unavailable"},
	}
	for _, c := range cases {
		if got := apiclient.ClassifyTransport(c.fp, c.err); got != c.want {
			t.Fatalf("ClassifyTransport(%q,%v) = %q, want %q", c.fp, c.err, got, c.want)
		}
	}
}
