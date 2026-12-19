package app

import (
	"cyberman-command-center/internal/config"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// --- Phone delete false-success regression tests ---

func phoneDeleteServer(t *testing.T, handler http.HandlerFunc) *server {
	t.Helper()
	phone := httptest.NewServer(handler)
	t.Cleanup(phone.Close)
	phost, pport := splitHostPort(t, phone.URL)
	s, _ := alertsTestServer(t)
	_ = s.settings.Update(config.Settings{PhoneHost: phost})
	_ = s.settings.Update(config.Settings{PhonePort: pport})
	_ = s.settings.Update(config.Settings{PhoneToken: "phone-tok"})
	return s
}

func TestPhoneDeleteRequiresExplicitOk(t *testing.T) {
	cases := []struct {
		name       string
		status     int
		body       string
		wantCode   int
		wantOK     bool
		wantDelete int // entries in reported deleted list
	}{
		{"ok true", 200, `{"ok":true,"deleted":["cyberman-motion-1.mp4","cyberman-motion-1.jpg"]}`, 200, true, 2},
		{"ok false", 200, `{"ok":false,"error":"disk busy"}`, 502, false, 0},
		{"ok false partial", 200, `{"ok":false,"error":"thumb stuck","deleted":["cyberman-motion-1.mp4"]}`, 502, false, 1},
		{"missing ok", 200, `{"deleted":["cyberman-motion-1.mp4"]}`, 502, false, 0},
		{"ok not bool", 200, `{"ok":"true","deleted":["cyberman-motion-1.mp4"]}`, 502, false, 0},
		{"malformed json", 200, `{"ok":true,`, 502, false, 0},
		{"not an object", 200, `["ok"]`, 502, false, 0},
		{"missing deleted", 200, `{"ok":true}`, 502, false, 0},
		{"deleted wrong type", 200, `{"ok":true,"deleted":"cyberman-motion-1.mp4"}`, 502, false, 0},
		{"deleted entry wrong type", 200, `{"ok":true,"deleted":[42]}`, 502, false, 0},
		{"deleted entry traversal", 200, `{"ok":true,"deleted":["../evil.jpg"]}`, 502, false, 0},
		{"deleted empty", 200, `{"ok":true,"deleted":[]}`, 502, false, 0},
		{"401", 401, `{"ok":false,"error":"unauthorized"}`, 502, false, 0},
		{"403", 403, `{"ok":false,"error":"forbidden"}`, 502, false, 0},
		{"404", 404, `{"ok":false,"error":"not found"}`, 404, false, 0},
		{"500 with message", 500, `{"ok":false,"error":"storage exploded"}`, 502, false, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := phoneDeleteServer(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			})
			rec, out := postAlertDelete(t, s,
				`{"source":"phone","name":"cyberman-motion-1.mp4","thumbnailName":"cyberman-motion-1.jpg"}`)
			if rec.Code != tc.wantCode || out["ok"] != tc.wantOK {
				t.Fatalf("got %d ok=%v (%v), want %d ok=%v",
					rec.Code, out["ok"], out, tc.wantCode, tc.wantOK)
			}
			deleted, _ := out["deleted"].([]any)
			if len(deleted) != tc.wantDelete {
				t.Fatalf("reported deleted=%v, want %d entries", deleted, tc.wantDelete)
			}
			if strings.Contains(rec.Body.String(), "phone-tok") {
				t.Fatalf("response must never contain the token: %s", rec.Body.String())
			}
		})
	}
}

// Filename validation: success requires the requested name and
// only legitimate paired names (same stem jpg/jpeg/mp4 and
// -thumb variants, per CybermanWatch alertDeleteNames).
func TestPhoneDeleteFilenameValidation(t *testing.T) {
	cases := []struct {
		name       string
		status     int
		body       string
		wantCode   int
		wantOK     bool
		wantDelete []string
	}{
		{"correct requested", 200, `{"ok":true,"deleted":["cyberman-motion-1.mp4"]}`, 200, true, []string{"cyberman-motion-1.mp4"}},
		{"requested missing", 200, `{"ok":true,"deleted":["cyberman-motion-1.jpg"]}`, 502, false, []string{"cyberman-motion-1.jpg"}},
		{"unrelated filename", 200, `{"ok":true,"deleted":["other.jpg"]}`, 502, false, nil},
		{"different alert id", 200, `{"ok":true,"deleted":["cyberman-motion-2.mp4"]}`, 502, false, nil},
		{"paired photo video", 200, `{"ok":true,"deleted":["cyberman-motion-1.mp4","cyberman-motion-1.jpg","cyberman-motion-1.jpeg"]}`, 200, true, []string{"cyberman-motion-1.mp4", "cyberman-motion-1.jpg", "cyberman-motion-1.jpeg"}},
		{"thumbnail pairing", 200, `{"ok":true,"deleted":["cyberman-motion-1.mp4","cyberman-motion-1-thumb.jpg","cyberman-motion-1-thumb.jpeg"]}`, 200, true, []string{"cyberman-motion-1.mp4", "cyberman-motion-1-thumb.jpg", "cyberman-motion-1-thumb.jpeg"}},
		{"mixed valid unrelated", 200, `{"ok":true,"deleted":["cyberman-motion-1.mp4","cyberman-motion-9.jpg"]}`, 502, false, []string{"cyberman-motion-1.mp4"}},
		{"ok false partial", 200, `{"ok":false,"error":"thumb stuck","deleted":["cyberman-motion-1.jpg"]}`, 502, false, []string{"cyberman-motion-1.jpg"}},
		{"ok false partial 500", 500, `{"ok":false,"error":"could not delete","deleted":["cyberman-motion-1.mp4"]}`, 502, false, []string{"cyberman-motion-1.mp4"}},
		{"ok false unrelated", 200, `{"ok":false,"deleted":["cyberman-motion-2.mp4","other.jpg"]}`, 502, false, nil},
		{"malformed traversal", 200, `{"ok":true,"deleted":["cyberman-motion-1.mp4","../evil.jpg"]}`, 502, false, nil},
		{"unexpected extension", 200, `{"ok":true,"deleted":["cyberman-motion-1.mp4","cyberman-motion-1.txt"]}`, 502, false, nil},
		{"duplicates deduped", 200, `{"ok":true,"deleted":["cyberman-motion-1.mp4","cyberman-motion-1.mp4","cyberman-motion-1.jpg","cyberman-motion-1.jpg"]}`, 200, true, []string{"cyberman-motion-1.mp4", "cyberman-motion-1.jpg"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := phoneDeleteServer(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			})
			rec, out := postAlertDelete(t, s,
				`{"source":"phone","name":"cyberman-motion-1.mp4","thumbnailName":"cyberman-motion-1.jpg"}`)
			if rec.Code != tc.wantCode || out["ok"] != tc.wantOK {
				t.Fatalf("got %d ok=%v (%v), want %d ok=%v", rec.Code, out["ok"], out, tc.wantCode, tc.wantOK)
			}
			deleted, _ := out["deleted"].([]any)
			if len(deleted) != len(tc.wantDelete) {
				t.Fatalf("reported deleted=%v, want %v", deleted, tc.wantDelete)
			}
			for i, want := range tc.wantDelete {
				if deleted[i] != want {
					t.Fatalf("reported deleted=%v, want %v", deleted, tc.wantDelete)
				}
			}
		})
	}
}

func TestPhoneDeleteUnreachable(t *testing.T) {
	phone := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	phost, pport := splitHostPort(t, phone.URL)
	phone.Close() // nothing listening now
	s, _ := alertsTestServer(t)
	_ = s.settings.Update(config.Settings{PhoneHost: phost})
	_ = s.settings.Update(config.Settings{PhonePort: pport})
	_ = s.settings.Update(config.Settings{PhoneToken: "phone-tok"})
	rec, out := postAlertDelete(t, s, `{"source":"phone","name":"cyberman-motion-1.jpg"}`)
	if rec.Code != 502 || out["ok"] != false {
		t.Fatalf("unreachable phone: %d %v", rec.Code, out)
	}
	if deleted, _ := out["deleted"].([]any); len(deleted) != 0 {
		t.Fatalf("unreachable must report nothing deleted: %v", deleted)
	}
}

func TestPhoneDeleteUpstreamErrorSanitized(t *testing.T) {
	s := phoneDeleteServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
		_, _ = w.Write([]byte("{\"ok\":false,\"error\":\"bad token phone-tok\\u0007here\"}"))
	})
	rec, out := postAlertDelete(t, s, `{"source":"phone","name":"cyberman-motion-1.jpg"}`)
	if rec.Code != 502 || out["ok"] != false {
		t.Fatalf("got %d %v", rec.Code, out)
	}
	if strings.Contains(rec.Body.String(), "phone-tok") {
		t.Fatalf("upstream error leaked token: %s", rec.Body.String())
	}
}

// --- Local delete filesystem-race tests ---

func TestLocalDeleteTraversalAndDirectoryAndMissing(t *testing.T) {
	s, dir := alertsTestServer(t)
	if err := os.Mkdir(filepath.Join(dir, "mac-motion-dir.jpg"), 0o755); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]int{
		"../evil.jpg":           400,
		"sub/evil.jpg":          400,
		"mac-motion-dir.jpg":    404,
		"mac-motion-absent.jpg": 404,
	} {
		ok, status, _ := s.deleteLocalAlertFile(name)
		if ok || status != want {
			t.Fatalf("delete %q: ok=%v status=%d want %d", name, ok, status, want)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "mac-motion-dir.jpg")); err != nil {
		t.Fatalf("directory must survive: %v", err)
	}
}

func TestLocalDeleteSymlinkReplacementCannotEscape(t *testing.T) {
	s, dir := alertsTestServer(t)
	base := time.Unix(1765000000, 0)
	writeAlert(t, dir, "mac-motion-a.jpg", []byte("jpg"), base)
	outside := filepath.Join(t.TempDir(), "outside.jpg")
	if err := os.WriteFile(outside, []byte("secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	prepared, status, err := s.prepareLocalAlertDelete("mac-motion-a.jpg")
	if err != nil {
		t.Fatalf("prepare: %d %v", status, err)
	}
	// Attacker swaps the verified file for a symlink outside.
	if err := os.Rename(filepath.Join(dir, "mac-motion-a.jpg"),
		filepath.Join(dir, "mac-motion-moved.jpg")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(dir, "mac-motion-a.jpg")); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	ok, status, _ := prepared.execute()
	if ok {
		t.Fatalf("swapped symlink must not report success (status %d)", status)
	}
	if data, err := os.ReadFile(outside); err != nil || string(data) != "secret" {
		t.Fatalf("outside target must survive untouched: %q %v", data, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "mac-motion-moved.jpg")); err != nil {
		t.Fatalf("original file must survive: %v", err)
	}
	// The symlink itself is restored to its name, not deleted.
	if info, err := os.Lstat(filepath.Join(dir, "mac-motion-a.jpg")); err != nil ||
		info.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("symlink should be restored: %v %v", info, err)
	}
}

func TestLocalDeleteConcurrentExactlyOneWins(t *testing.T) {
	s, dir := alertsTestServer(t)
	writeAlert(t, dir, "mac-motion-a.jpg", []byte("jpg"), time.Unix(1765000000, 0))
	const n = 16
	var wg sync.WaitGroup
	results := make(chan int, n)
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ok, status, _ := s.deleteLocalAlertFile("mac-motion-a.jpg")
			if ok {
				results <- 200
			} else {
				results <- status
			}
		}()
	}
	wg.Wait()
	close(results)
	wins, notFound := 0, 0
	for status := range results {
		switch status {
		case 200:
			wins++
		case 404:
			notFound++
		default:
			t.Fatalf("unexpected concurrent delete status %d", status)
		}
	}
	if wins != 1 || notFound != n-1 {
		t.Fatalf("wins=%d notFound=%d, want 1/%d", wins, notFound, n-1)
	}
	if _, err := os.Stat(filepath.Join(dir, "mac-motion-a.jpg")); !os.IsNotExist(err) {
		t.Fatalf("file must be gone: %v", err)
	}
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".cc-delete-") {
			t.Fatalf("quarantine leftover: %s", e.Name())
		}
	}
}

// --- Proxy exact size-limit tests (small cap via proxyAlertWithCap) ---

func runProxy(t *testing.T, handler http.HandlerFunc, capBytes int64, rangeHdr string) *httptest.ResponseRecorder {
	t.Helper()
	up := httptest.NewServer(handler)
	t.Cleanup(up.Close)
	req := httptest.NewRequest("GET", "/api/camera/alert/phone?name=a.jpg", nil)
	if rangeHdr != "" {
		req.Header.Set("Range", rangeHdr)
	}
	rec := httptest.NewRecorder()
	proxyAlertWithCap(rec, req, "a.jpg", up.URL+"/a.jpg", nil,
		5*time.Second, "offline", "", capBytes)
	return rec
}

func TestProxyExactLimits(t *testing.T) {
	body := []byte("0123456789") // 10 bytes
	cases := []struct {
		name     string
		handler  http.HandlerFunc
		capBytes int64
		rangeHdr string
		wantCode int
		wantBody string // exact body when wantCode is 200/206
	}{
		{"known length valid", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Length", "10")
			_, _ = w.Write(body)
		}, 10, "", 200, string(body)},
		{"unknown length valid", func(w http.ResponseWriter, r *http.Request) {
			w.(http.Flusher).Flush() // chunked, no Content-Length
			_, _ = w.Write(body)
		}, 10, "", 200, string(body)},
		{"exactly at limit", func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write(body)
		}, 10, "", 200, string(body)},
		{"one byte over known", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Length", "11")
			_, _ = w.Write(append(body, '!'))
		}, 10, "", 413, ""},
		{"one byte over unknown", func(w http.ResponseWriter, r *http.Request) {
			w.(http.Flusher).Flush()
			_, _ = w.Write(append(body, '!'))
		}, 10, "", 413, ""},
		{"valid range", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Range", "bytes 2-5/10")
			w.Header().Set("Content-Length", "4")
			w.WriteHeader(206)
			_, _ = w.Write(body[2:6])
		}, 10, "bytes=2-5", 206, "2345"},
		{"oversized file range", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Range", "bytes 0-3/11")
			w.Header().Set("Content-Length", "4")
			w.WriteHeader(206)
			_, _ = w.Write(body[:4])
		}, 10, "bytes=0-3", 413, ""},
		{"range unknown total", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Range", "bytes 0-3/*")
			w.WriteHeader(206)
			_, _ = w.Write(body[:4])
		}, 10, "bytes=0-3", 413, ""},
		{"invalid content-range text", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Range", "items 0-3/10")
			w.WriteHeader(206)
			_, _ = w.Write(body[:4])
		}, 10, "bytes=0-3", 502, ""},
		{"content-range end past total", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Range", "bytes 0-10/10")
			w.WriteHeader(206)
			_, _ = w.Write(body)
		}, 10, "bytes=0-10", 502, ""},
		{"content-range start after end", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Range", "bytes 5-2/10")
			w.WriteHeader(206)
		}, 10, "bytes=5-2", 502, ""},
		{"range body shorter than range", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Range", "bytes 0-9/10")
			w.WriteHeader(206)
			_, _ = w.Write(body[:4])
		}, 10, "bytes=0-9", 502, ""},
		{"range body longer than range", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Range", "bytes 0-3/10")
			w.WriteHeader(206)
			_, _ = w.Write(body[:8])
		}, 10, "bytes=0-3", 502, ""},
		{"range length header mismatch", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Range", "bytes 0-3/10")
			w.Header().Set("Content-Length", "8")
			w.WriteHeader(206)
			_, _ = w.Write(body[:8])
		}, 10, "bytes=0-3", 502, ""},
		{"206 without content-range", func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(206)
			_, _ = w.Write(body[:4])
		}, 10, "bytes=0-3", 502, ""},
		{"200 with content-range", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Range", "bytes 0-9/10")
			_, _ = w.Write(body)
		}, 10, "", 502, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := runProxy(t, tc.handler, tc.capBytes, tc.rangeHdr)
			if rec.Code != tc.wantCode {
				t.Fatalf("code=%d want %d body=%q", rec.Code, tc.wantCode, rec.Body.String())
			}
			if tc.wantCode == 200 || tc.wantCode == 206 {
				if rec.Body.String() != tc.wantBody {
					t.Fatalf("body=%q want %q", rec.Body.String(), tc.wantBody)
				}
				if got := rec.Header().Get("Content-Length"); got != fmt.Sprint(len(tc.wantBody)) {
					t.Fatalf("Content-Length=%q want %d", got, len(tc.wantBody))
				}
			} else if strings.Contains(rec.Body.String(), string(body)) {
				t.Fatalf("error response must not contain file bytes: %q", rec.Body.String())
			}
			if int64(rec.Body.Len()) > tc.capBytes && tc.wantCode != 413 && tc.wantCode != 502 {
				t.Fatalf("transmitted %d bytes over cap %d", rec.Body.Len(), tc.capBytes)
			}
		})
	}
}

func TestProxyUpstreamInterruption(t *testing.T) {
	rec := runProxy(t, func(w http.ResponseWriter, r *http.Request) {
		hj, ok := w.(http.Hijacker)
		if !ok {
			t.Error("no hijacker")
			return
		}
		conn, buf, err := hj.Hijack()
		if err != nil {
			t.Error(err)
			return
		}
		// Declare 10 bytes, deliver 4, drop the connection.
		_, _ = buf.WriteString("HTTP/1.1 200 OK\r\nContent-Length: 10\r\n\r\n0123")
		_ = buf.Flush()
		_ = conn.Close()
	}, 10, "")
	if rec.Code != 502 {
		t.Fatalf("interrupted upstream: code=%d body=%q, want 502", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "0123") {
		t.Fatalf("partial bytes must not be relayed as success: %q", rec.Body.String())
	}
}
