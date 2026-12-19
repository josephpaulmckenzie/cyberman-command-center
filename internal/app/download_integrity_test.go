package app

// Real-HTTP integration tests for download integrity + the
// concurrent large-download budget. Upstreams are httptest
// servers speaking actual transport behavior (chunked encoding,
// declared-but-truncated Content-Length, hijacked interruptions),
// complementing the synthetic-response unit tests.

import (
	"context"
	"cyberman-command-center/internal/config"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func downloadTestServer(t *testing.T, upstream http.Handler) *server {
	t.Helper()
	ts := httptest.NewServer(upstream)
	t.Cleanup(ts.Close)
	u, _ := url.Parse(ts.URL)
	port, _ := strconv.Atoi(u.Port())
	st, err := config.Load(filepath.Join(t.TempDir(), "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	_ = st.Update(config.Settings{ServerHost: u.Hostname(), ServerPort: port})
	return &server{settings: st,
		downloadGate: newDownloadGate(downloadGateBudget, 100*time.Millisecond)}
}

func chunkedWrite(w http.ResponseWriter, total int) {
	fl, _ := w.(http.Flusher)
	chunk := []byte(strings.Repeat("x", 64<<10))
	for total > 0 {
		n := len(chunk)
		if total < n {
			n = total
		}
		_, _ = w.Write(chunk[:n])
		total -= n
		if fl != nil {
			fl.Flush() // forces chunked, no Content-Length
		}
	}
}

func TestProxyDownloadIntegrityIntegration(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Query().Get("mode") {
		default:
			w.Header().Set("Content-Type", "text/html")
			_, _ = w.Write([]byte("<html>ok</html>"))
		}
	})
	// Modes are selected by path via separate servers below; this
	// mux covers the valid cases.
	mux.HandleFunc("/files/small.bin", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/octet-stream")
		_, _ = w.Write([]byte("small-file"))
	})
	s := downloadTestServer(t, mux)

	rec := httptest.NewRecorder()
	s.handleServerProxy(rec, httptest.NewRequest("GET", "/files/small.bin", nil))
	if rec.Code != 200 || rec.Body.String() != "small-file" ||
		!strings.Contains(rec.Header().Get("Content-Disposition"), "attachment") ||
		rec.Header().Get("Content-Length") != "10" {
		t.Fatalf("valid proxy download: %d %q %v", rec.Code, rec.Body.String(), rec.Header())
	}
	if got := s.downloadGate.inUse(); got != 0 {
		t.Fatalf("gate leaked after download: %d MiB in use", got)
	}
}

func TestProxyOversizedChunkedHTML(t *testing.T) {
	// Unknown-length (chunked) body exceeding the 2 MiB HTML cap.
	s := downloadTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		chunkedWrite(w, serverHTMLCap+1)
	}))
	rec := httptest.NewRecorder()
	s.handleServerProxy(rec, httptest.NewRequest("GET", "/", nil))
	if rec.Code != 413 || strings.Contains(rec.Body.String(), "xxxx") {
		t.Fatalf("oversized chunked: %d bodylen=%d", rec.Code, rec.Body.Len())
	}
}

func TestProxyExactlyAtCapHTML(t *testing.T) {
	s := downloadTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		chunkedWrite(w, serverHTMLCap)
	}))
	rec := httptest.NewRecorder()
	s.handleServerProxy(rec, httptest.NewRequest("GET", "/", nil))
	if rec.Code != 200 || rec.Body.Len() != serverHTMLCap {
		t.Fatalf("exactly at cap: %d len=%d", rec.Code, rec.Body.Len())
	}
}

func truncatedHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Length", "1000")
	w.WriteHeader(200)
	_, _ = w.Write([]byte("short"))
	// Returning with fewer bytes than declared: transport closes,
	// client sees unexpected EOF.
}

func interruptedHandler(w http.ResponseWriter, r *http.Request) {
	hj, ok := w.(http.Hijacker)
	if !ok {
		return
	}
	conn, buf, err := hj.Hijack()
	if err != nil {
		return
	}
	fmt.Fprintf(buf, "HTTP/1.1 200 OK\r\nContent-Type: application/octet-stream\r\nTransfer-Encoding: chunked\r\n\r\n5\r\nhello\r\n")
	_ = buf.Flush()
	_ = conn.Close() // die mid-chunked-body
}

func TestProxyTruncatedAndInterrupted(t *testing.T) {
	for name, h := range map[string]http.HandlerFunc{
		"truncated": truncatedHandler, "interrupted": interruptedHandler,
	} {
		s := downloadTestServer(t, h)
		rec := httptest.NewRecorder()
		s.handleServerProxy(rec, httptest.NewRequest("GET", "/files/a.bin", nil))
		if rec.Code != 502 || rec.Header().Get("Content-Disposition") != "" ||
			strings.Contains(rec.Body.String(), "short") ||
			strings.Contains(rec.Body.String(), "hello") {
			t.Fatalf("%s proxy: %d dispo=%q body=%q", name, rec.Code,
				rec.Header().Get("Content-Disposition"), rec.Body.String())
		}
		if got := s.downloadGate.inUse(); got != 0 {
			t.Fatalf("%s: gate leaked %d MiB", name, got)
		}
	}
}

func TestDirectDownloadIntegrityIntegration(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/files/", func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "snap.jpg"):
			w.Header().Set("Content-Type", "image/jpeg")
			_, _ = w.Write([]byte("jpegdata"))
		case strings.HasSuffix(r.URL.Path, "big.jpg"):
			w.Header().Set("Content-Type", "image/jpeg")
			chunkedWrite(w, serverThumbCap+1) // unknown-length, over thumb cap
		case strings.HasSuffix(r.URL.Path, "trunc.bin"):
			truncatedHandler(w, r)
		case strings.HasSuffix(r.URL.Path, "cut.bin"):
			interruptedHandler(w, r)
		}
	})
	s := downloadTestServer(t, mux)
	get := func(q string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		s.handleServerDownload(rec, httptest.NewRequest("GET", "/api/ui/server/download?"+q, nil))
		return rec
	}
	// Valid ordinary download: attachment.
	rec := get("name=snap.jpg")
	if rec.Code != 200 || rec.Body.String() != "jpegdata" ||
		!strings.Contains(rec.Header().Get("Content-Disposition"), "attachment") {
		t.Fatalf("valid download: %d %q", rec.Code, rec.Body.String())
	}
	// Valid thumbnail: inline.
	rec = get("thumb=1&name=snap.jpg")
	if rec.Code != 200 || !strings.Contains(rec.Header().Get("Content-Disposition"), "inline") {
		t.Fatalf("thumb: %d %q", rec.Code, rec.Header().Get("Content-Disposition"))
	}
	// Unknown-length oversized thumbnail: 413, no partial body.
	rec = get("thumb=1&name=big.jpg")
	if rec.Code != 413 || strings.Contains(rec.Body.String(), "xxxx") ||
		rec.Header().Get("Content-Disposition") != "" {
		t.Fatalf("oversized thumb: %d len=%d", rec.Code, rec.Body.Len())
	}
	// Truncated / interrupted: 502, no partial content, no disposition.
	for _, name := range []string{"trunc.bin", "cut.bin"} {
		rec = get("name=" + name)
		if rec.Code != 502 || rec.Header().Get("Content-Disposition") != "" ||
			strings.Contains(rec.Body.String(), "short") ||
			strings.Contains(rec.Body.String(), "hello") {
			t.Fatalf("%s: %d body=%q", name, rec.Code, rec.Body.String())
		}
	}
	if got := s.downloadGate.inUse(); got != 0 {
		t.Fatalf("gate leaked: %d MiB", got)
	}
}

func TestDownloadGateConcurrency(t *testing.T) {
	started := make(chan struct{}, 4)
	releaseUpstream := make(chan struct{})
	s := downloadTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		started <- struct{}{}
		<-releaseUpstream
		w.Header().Set("Content-Type", "application/octet-stream")
		_, _ = w.Write([]byte("big"))
	}))
	// First 100 MiB download occupies most of the 128 MiB budget.
	done := make(chan int, 1)
	go func() {
		rec := httptest.NewRecorder()
		s.handleServerDownload(rec, httptest.NewRequest("GET", "/x?name=a.bin", nil))
		done <- rec.Code
	}()
	<-started
	if got := s.downloadGate.inUse(); got != 100 {
		t.Fatalf("budget in use = %d MiB, want 100", got)
	}
	// Second concurrent 100 MiB download: retryable 503, no upstream hit.
	rec := httptest.NewRecorder()
	s.handleServerDownload(rec, httptest.NewRequest("GET", "/x?name=b.bin", nil))
	if rec.Code != 503 || rec.Header().Get("Retry-After") == "" {
		t.Fatalf("second download: %d retry-after=%q", rec.Code, rec.Header().Get("Retry-After"))
	}
	// Small proxy response still works while budget is held.
	// (HTML cap is exempt; upstream blocks too, so use gate directly.)
	if rel, ok := s.downloadGate.acquire(context.Background(), serverHTMLCap); !ok {
		t.Fatal("small response must be exempt from gate")
	} else {
		rel()
	}
	close(releaseUpstream)
	if code := <-done; code != 200 {
		t.Fatalf("first download code %d", code)
	}
	if got := s.downloadGate.inUse(); got != 0 {
		t.Fatalf("gate leaked after completion: %d", got)
	}
	// Capacity available again.
	rec = httptest.NewRecorder()
	s.handleServerDownload(rec, httptest.NewRequest("GET", "/x?name=c.bin", nil))
	if rec.Code != 200 {
		t.Fatalf("download after release: %d", rec.Code)
	}
}

func TestDownloadGateCancellationAndErrorRelease(t *testing.T) {
	g := newDownloadGate(downloadGateBudget, 5*time.Second)
	rel, ok := g.acquire(context.Background(), serverFileCap)
	if !ok {
		t.Fatal("first acquire failed")
	}
	// Canceled waiter must roll back partial acquisition.
	ctx, cancel := context.WithCancel(context.Background())
	waiterDone := make(chan bool, 1)
	go func() {
		_, ok := g.acquire(ctx, serverFileCap)
		waiterDone <- ok
	}()
	// Give the waiter a chance to grab the remaining 28 MiB, then cancel.
	deadline := time.Now().Add(2 * time.Second)
	for g.inUse() <= 100 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	cancel()
	if ok := <-waiterDone; ok {
		t.Fatal("canceled acquire reported success")
	}
	if got := g.inUse(); got != 100 {
		t.Fatalf("partial acquisition leaked: inUse=%d want 100", got)
	}
	rel()
	rel() // double release must be a no-op
	if got := g.inUse(); got != 0 {
		t.Fatalf("after release inUse=%d", got)
	}
	// Full budget reusable after error/cancel paths.
	rel2, ok := g.acquire(context.Background(), downloadGateBudget)
	if !ok {
		t.Fatal("full-budget acquire after release failed")
	}
	rel2()
}
