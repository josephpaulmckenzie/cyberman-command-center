package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPhonePathAllowlist(t *testing.T) {
	for _, p := range []string{"/api/status", "/api/lights", "/api/lights/status", "/api/texts/send", "/api/clips", "/api/camera/arm", "/api/camera/sensitivity", "/api/spark/reply", "/api/music/nowplaying"} {
		if !phonePathAllowed(p) {
			t.Errorf("expected allowed: %s", p)
		}
	}
	for _, p := range []string{
		"/api/shell", "/api/fs/delete", "/etc/passwd", "/api/lightsX",
		"/api/cameraX", "", "/api/camera/../../api/shell",
		"/api/camera/%2e%2e/%2e%2e/api/shell",
		"/api/camera/arm?next=/api/shell", "/api//camera/arm",
		"/api\\camera\\arm",
	} {
		if phonePathAllowed(p) {
			t.Errorf("expected blocked: %s", p)
		}
	}
}

func TestSettingsRoundTripAndMasking(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	st, err := loadSettings(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.update(Settings{PhoneHost: "192.168.1.50", MacToken: "sekret"}); err != nil {
		t.Fatal(err)
	}
	st2, _ := loadSettings(path)
	if st2.get().PhoneHost != "192.168.1.50" || st2.get().MacPort != 8765 || st2.get().PhonePort != 8770 {
		t.Fatalf("round trip wrong: %+v", st2.get())
	}
	view := st2.get().publicView()
	blob, _ := json.Marshal(view)
	if strings.Contains(string(blob), "sekret") {
		t.Fatal("token leaked in public view")
	}
	if view["macTokenSet"] != true || view["phoneTokenSet"] != false {
		t.Fatalf("masking wrong: %v", view)
	}
	// Empty token update must not wipe stored token.
	_ = st2.update(Settings{PhoneHost: "192.168.1.51"})
	if st2.get().MacToken != "sekret" {
		t.Fatal("token wiped by empty update")
	}
}

func TestSettingsRejectMalformedAndRepairPermissions(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte("{broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := loadSettings(path); err == nil {
		t.Fatal("malformed settings JSON must not be silently ignored")
	}
	if err := os.WriteFile(path, []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	st, err := loadSettings(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.update(Settings{PhoneHost: "192.168.1.51"}); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := fi.Mode().Perm(); got != 0o600 {
		t.Fatalf("config permissions = %04o, want 0600", got)
	}
}

func TestClipStore(t *testing.T) {
	cs := loadClips(filepath.Join(t.TempDir(), "clips.json"))
	cs.add("hello", "mac")
	cs.add("hello", "mac") // dedupe consecutive
	cs.add("Bob Dylan link", "phone")
	if got := cs.list("", 10); len(got) != 2 || got[0].Text != "Bob Dylan link" {
		t.Fatalf("list wrong: %+v", got)
	}
	if got := cs.list("dylan", 10); len(got) != 1 {
		t.Fatalf("search wrong: %+v", got)
	}
	for i := 0; i < 60; i++ {
		cs.add(strings.Repeat("x", i+1), "mac")
	}
	if got := cs.list("", 100); len(got) != maxClips {
		t.Fatalf("cap wrong: %d", len(got))
	}
	cs.clear()
	if got := cs.list("", 10); len(got) != 0 {
		t.Fatal("clear failed")
	}
}

func TestClientAuthAndErrors(t *testing.T) {
	var sawAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sawAuth = r.Header.Get("Authorization")
		if r.URL.Path == "/api/status" {
			w.Write([]byte(`{"ok":true,"battery":78}`))
			return
		}
		w.WriteHeader(401)
		w.Write([]byte(`{"error":"nope"}`))
	}))
	defer srv.Close()
	host := strings.TrimPrefix(srv.URL, "http://")
	parts := strings.Split(host, ":")
	var port int
	json.Unmarshal([]byte(parts[1]), &port)
	c := newClient(parts[0], port, "tok123")
	data, err := c.get("/api/status")
	if err != nil || data["battery"] != float64(78) {
		t.Fatalf("status: %v %v", data, err)
	}
	if sawAuth != "Bearer tok123" {
		t.Fatalf("auth header: %q", sawAuth)
	}
	if _, err := c.get("/api/other"); err == nil || !strings.Contains(err.Error(), "unauthorized") {
		t.Fatalf("expected unauthorized, got %v", err)
	}
	sec := fetchSection(newClient("127.0.0.1", 1, ""), "/api/status")
	if sec.Connected || sec.Reason == "" {
		t.Fatalf("offline section wrong: %+v", sec)
	}
}

func TestClientRejectsMalformedAndOversizedSuccessResponses(t *testing.T) {
	for name, handler := range map[string]http.HandlerFunc{
		"malformed JSON": func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("{not-json"))
		},
		"oversized JSON": func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(strings.Repeat("x", (8<<20)+1)))
		},
	} {
		t.Run(name, func(t *testing.T) {
			srv := httptest.NewServer(handler)
			defer srv.Close()
			host := strings.TrimPrefix(srv.URL, "http://")
			parts := strings.Split(host, ":")
			c := newClient(parts[0], 0, "")
			// Keep the ephemeral test-server port intact.
			c.base = srv.URL
			if _, err := c.get("/"); err == nil {
				t.Fatal("expected invalid response to fail")
			}
		})
	}
}

func TestStatusGracefulOffline(t *testing.T) {
	dir := t.TempDir()
	settings, _ := loadSettings(filepath.Join(dir, "config.json"))
	s := &server{settings: settings, clips: loadClips(filepath.Join(dir, "clips.json"))}
	rec := httptest.NewRecorder()
	s.handleStatus(rec, httptest.NewRequest("GET", "/api/ui/status", nil))
	var out map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"phone", "mac", "lights"} {
		sec := out[k].(map[string]any)
		if sec["connected"] != false || sec["reason"] == "" {
			t.Fatalf("%s should be offline with reason: %v", k, sec)
		}
	}
}
