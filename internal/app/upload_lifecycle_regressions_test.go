package app

// Final upload-lifecycle verification (spec Tests A–D plus
// malformed-input and upstream-failure coverage).
//
// Mapping to the spec, all over real HTTP connections
// (httptest.NewServer on both sides, never ResponseRecorder for
// deadline/full-duplex behavior):
//   A direct early upstream, flowing client — TestUploadEarlyUpstreamFlowingClient
//   B direct early upstream, stalled client — TestUploadEarlyUpstreamStalledClient
//     (upload_cancellation_test.go)
//   C proxy early upstream, flowing client — TestProxyUploadEarlyUpstreamFlowingClient
//   D proxy early upstream, stalled client — TestProxyUploadEarlyUpstreamStalledClient
//     (upload_cancellation_test.go)
// Client cancellation, oversized-413, and concurrent-gate cases
// live in upload_cancellation_test.go / upload_memory_test.go.
// Every case here proves handler return within a deadline (the
// direct handler joins its producer goroutine before returning,
// so handler return proves producer termination) and that the
// full gate reservation is reusable afterwards.

import (
	"bytes"
	"context"
	"cyberman-command-center/internal/config"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// assertGateReusable proves no reservation leaked: the entire
// 100 MiB upload reservation can be acquired again immediately.
func assertGateReusable(t *testing.T, s *server, what string) {
	t.Helper()
	waitGateReleased(t, s, what)
	release, ok := s.downloadGate.acquire(context.Background(), serverFileCap)
	if !ok {
		t.Fatalf("%s: gate capacity not reusable after cleanup", what)
	}
	release()
	if got := s.downloadGate.inUse(); got != 0 {
		t.Fatalf("%s: gate inUse=%d after reuse probe", what, got)
	}
}

// flowingUpload is a client that keeps writing file data
// continuously (never stalls, never finishes) until the server
// side terminates the exchange or stop is called.
type flowingUpload struct {
	pr     *io.PipeReader
	cancel context.CancelFunc
	result chan uploadClientResult
	once   sync.Once
}

func startFlowingUpload(t *testing.T, url string) *flowingUpload {
	t.Helper()
	pr, pw := io.Pipe()
	mw := multipart.NewWriter(pw)
	fu := &flowingUpload{pr: pr, result: make(chan uploadClientResult, 1)}
	go func() {
		fw, err := mw.CreateFormFile("file", "flowing.bin")
		chunk := bytes.Repeat([]byte("cyberman"), 8192) // 64 KiB
		for err == nil {
			_, err = fw.Write(chunk)
		}
		_ = pw.CloseWithError(err)
	}()
	ctx, cancel := context.WithCancel(context.Background())
	fu.cancel = cancel
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, pr)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.ContentLength = -1
	go func() {
		resp, err := http.DefaultClient.Do(req)
		fu.result <- uploadClientResult{resp, err}
	}()
	t.Cleanup(fu.stop)
	return fu
}

func (fu *flowingUpload) stop() {
	fu.once.Do(func() {
		_ = fu.pr.Close() // unblock the writer goroutine
		fu.cancel()
	})
}

func (fu *flowingUpload) awaitResponse(t *testing.T, what string) (int, string) {
	t.Helper()
	select {
	case res := <-fu.result:
		if res.err != nil {
			// Closing a connection with upload data still in
			// flight can RST-clobber the early response before
			// the client reads it; that is inherent to early
			// termination, not a handler failure. The strict
			// proofs are handler return + gate reuse below;
			// when a response does arrive it is checked fully.
			return 0, ""
		}
		defer res.resp.Body.Close()
		body, err := io.ReadAll(res.resp.Body)
		if err != nil {
			t.Fatalf("%s: reading response: %v", what, err)
		}
		return res.resp.StatusCode, string(body)
	case <-time.After(uploadTestDeadline):
		t.Fatalf("%s: no response within %s while upload flowing", what, uploadTestDeadline)
		return 0, ""
	}
}

// Test A: direct upload, upstream responds early while the client
// is actively flowing data. No false success, handler (and its
// producer) terminates, gate reusable.
func TestUploadEarlyUpstreamFlowingClient(t *testing.T) {
	started := make(chan struct{}, 4)
	mux := http.NewServeMux()
	mux.HandleFunc("/files/upload", earlyUpstream(t, 401, `{"ok":false}`, started))
	s := downloadTestServer(t, mux)
	srv, handlerDone := serveUploadHandler(t, s.handleServerUpload)

	up := startFlowingUpload(t, srv.URL+"/api/ui/server/upload")
	<-started
	code, body := up.awaitResponse(t, "direct early/flowing")
	if code != 0 && (code != 200 || !strings.Contains(body, `"ok":false`) ||
		!strings.Contains(body, "returned 401") || strings.Contains(body, `"ok":true`)) {
		t.Fatalf("direct early/flowing: %d %q", code, body)
	}
	waitHandlerDone(t, handlerDone, "direct early/flowing")
	assertGateReusable(t, s, "direct early/flowing")
	up.stop()
}

// Test C: proxy upload, upstream responds early while the browser
// upload is actively flowing. Upstream status passes through,
// capped reader/transport terminate, gate reusable.
func TestProxyUploadEarlyUpstreamFlowingClient(t *testing.T) {
	started := make(chan struct{}, 4)
	mux := http.NewServeMux()
	mux.HandleFunc("/files/upload", earlyUpstream(t, 500, "upstream boom", started))
	s := downloadTestServer(t, mux)
	srv, handlerDone := serveUploadHandler(t, s.handleServerProxy)

	up := startFlowingUpload(t, srv.URL+"/files/upload")
	<-started
	code, body := up.awaitResponse(t, "proxy early/flowing")
	if code != 0 && (code != 500 || !strings.Contains(body, "upstream boom")) {
		t.Fatalf("proxy early/flowing: %d %q", code, body)
	}
	waitHandlerDone(t, handlerDone, "proxy early/flowing")
	assertGateReusable(t, s, "proxy early/flowing")
	up.stop()
}

// Malformed, truncated, and wrong-field multipart input is
// rejected without contacting success paths, and a valid upload
// still succeeds afterwards (gate + handler reusable).
func TestUploadMalformedMultipartRejected(t *testing.T) {
	var upstreamHits int
	mux := http.NewServeMux()
	mux.HandleFunc("/files/upload", func(w http.ResponseWriter, r *http.Request) {
		upstreamHits++
		_, _ = io.Copy(io.Discard, r.Body)
		_, _ = w.Write([]byte(`{"ok":true}`))
	})
	s := downloadTestServer(t, mux)
	srv, handlerDone := serveUploadHandler(t, s.handleServerUpload)
	url := srv.URL + "/api/ui/server/upload"

	post := func(ct string, body io.Reader) (int, string) {
		t.Helper()
		resp, err := http.Post(url, ct, body)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if !resp.Close {
			t.Fatal("upload response must close the connection (unread-body reuse panics in net/http)")
		}
		data, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(data)
	}

	// Not multipart at all.
	if code, body := post("text/plain", strings.NewReader("hello")); code != 400 ||
		!strings.Contains(body, `"ok":false`) {
		t.Fatalf("non-multipart: %d %q", code, body)
	}
	waitHandlerDone(t, handlerDone, "non-multipart")
	assertGateReusable(t, s, "non-multipart")

	// Wrong field name.
	var wrong bytes.Buffer
	mw := multipart.NewWriter(&wrong)
	fw, _ := mw.CreateFormFile("notfile", "x.bin")
	_, _ = fw.Write([]byte("data"))
	_ = mw.Close()
	if code, body := post(mw.FormDataContentType(), &wrong); code != 400 ||
		!strings.Contains(body, `"ok":false`) {
		t.Fatalf("wrong field: %d %q", code, body)
	}
	waitHandlerDone(t, handlerDone, "wrong field")
	assertGateReusable(t, s, "wrong field")

	// Truncated multipart: file part starts, then EOF with no
	// closing boundary. Must not report success.
	var trunc bytes.Buffer
	mw2 := multipart.NewWriter(&trunc)
	fw2, _ := mw2.CreateFormFile("file", "trunc.bin")
	_, _ = fw2.Write([]byte("partial, no boundary follows"))
	// deliberately no mw2.Close()
	if code, body := post(mw2.FormDataContentType(), &trunc); strings.Contains(body, `"ok":true`) {
		t.Fatalf("truncated multipart reported success: %d %q", code, body)
	}
	waitHandlerDone(t, handlerDone, "truncated multipart")
	assertGateReusable(t, s, "truncated multipart")

	// Valid upload still succeeds after every failure above.
	rec := httptest.NewRecorder()
	s.handleServerUpload(rec, streamingUploadRequest(context.Background(), "/up", "after.bin", 10))
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"ok":true`) {
		t.Fatalf("valid upload after malformed failures: %d %q", rec.Code, rec.Body.String())
	}
	assertGateReusable(t, s, "after malformed reuse")
}

// Independent upstream connection failure (nothing listening) for
// both paths with complete, well-formed uploads: prompt failure,
// never 413, never success, gate reusable.
func TestUploadUpstreamConnectionFailureBothPaths(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()
	st, err := config.Load(filepath.Join(t.TempDir(), "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	_ = st.Update(config.Settings{ServerHost: "127.0.0.1", ServerPort: port})
	s := &server{settings: st,
		downloadGate: newDownloadGate(downloadGateBudget, 100*time.Millisecond)}

	run := func(what string, h http.HandlerFunc, req *http.Request) (int, string) {
		t.Helper()
		rec := httptest.NewRecorder()
		done := make(chan struct{})
		go func() { defer close(done); h(rec, req) }()
		select {
		case <-done:
		case <-time.After(uploadTestDeadline):
			t.Fatalf("%s: handler blocked on upstream failure", what)
		}
		return rec.Code, rec.Body.String()
	}

	code, body := run("direct upstream failure", s.handleServerUpload,
		streamingUploadRequest(context.Background(), "/up", "a.bin", 4096))
	if code == 413 || strings.Contains(body, `"ok":true`) || strings.Contains(body, "too large") {
		t.Fatalf("direct upstream failure misclassified: %d %q", code, body)
	}
	assertGateReusable(t, s, "direct upstream failure")

	code, body = run("proxy upstream failure", s.handleServerProxy,
		streamingUploadRequest(context.Background(), "/files/upload", "a.bin", 4096))
	if code == 413 || code == 200 {
		t.Fatalf("proxy upstream failure misclassified: %d %q", code, body)
	}
	assertGateReusable(t, s, "proxy upstream failure")
}
