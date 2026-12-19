package app

// Regression tests for the upload-streaming lifecycle: an early
// upstream response (or upstream failure / client cancellation)
// must never leave the handler — or its producer goroutine —
// blocked reading a stalled incoming upload. Both sides are real
// httptest servers so request-body reads, read deadlines, and
// full-duplex behavior are genuine transport behavior, not
// recorder stand-ins. Oversized (100 MiB cap) and concurrent-gate
// cases live in upload_memory_test.go.

import (
	"bytes"
	"context"
	"cyberman-command-center/internal/config"
	"fmt"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

const uploadTestDeadline = 10 * time.Second

// multipartFramingLen measures the exact multipart overhead
// (boundary lines + part headers) for one file part, so tests
// can declare a Content-Length for a file of a chosen size.
func multipartFramingLen(boundary, name string) int64 {
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	_ = mw.SetBoundary(boundary)
	_, _ = mw.CreateFormFile("file", name)
	_ = mw.Close()
	return int64(buf.Len())
}

// serveUploadHandler exposes a handler on a real server and
// signals every handler return, so tests can prove the handler
// (and therefore its producer goroutine, which it joins) exited.
func serveUploadHandler(t *testing.T, h http.HandlerFunc) (*httptest.Server, chan struct{}) {
	t.Helper()
	done := make(chan struct{}, 16)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() { done <- struct{}{} }()
		h(w, r)
	}))
	t.Cleanup(func() {
		srv.CloseClientConnections()
		srv.Close()
	})
	return srv, done
}

func waitHandlerDone(t *testing.T, done chan struct{}, what string) {
	t.Helper()
	select {
	case <-done:
	case <-time.After(uploadTestDeadline):
		t.Fatalf("%s: handler did not return within %s (blocked producer?)", what, uploadTestDeadline)
	}
}

func waitGateReleased(t *testing.T, s *server, what string) {
	t.Helper()
	deadline := time.Now().Add(uploadTestDeadline)
	for s.downloadGate.inUse() != 0 {
		if time.Now().After(deadline) {
			t.Fatalf("%s: gate leaked, inUse=%d", what, s.downloadGate.inUse())
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// stalledUpload is a client multipart upload that sends the file
// header plus a little data, then stalls with the pipe held open:
// the receiving handler's producer blocks reading the file part.
type stalledUpload struct {
	release   chan struct{}
	once      sync.Once
	cancel    context.CancelFunc
	result    chan uploadClientResult
	writerErr chan error
}

type uploadClientResult struct {
	resp *http.Response
	err  error
}

func startStalledUpload(t *testing.T, url string) *stalledUpload {
	t.Helper()
	pr, pw := io.Pipe()
	mw := multipart.NewWriter(pw)
	su := &stalledUpload{
		release:   make(chan struct{}),
		result:    make(chan uploadClientResult, 1),
		writerErr: make(chan error, 1),
	}
	go func() {
		fw, err := mw.CreateFormFile("file", "stalled.bin")
		if err == nil {
			_, err = fw.Write([]byte("partial-data"))
		}
		if err != nil {
			_ = pw.CloseWithError(err)
			su.writerErr <- err
			return
		}
		<-su.release // stall: file part never completes
		_ = pw.Close()
		su.writerErr <- nil
	}()
	ctx, cancel := context.WithCancel(context.Background())
	su.cancel = cancel
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, pr)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	// Declared length, like browser FormData: the handler derives
	// the file size from it and streams upstream immediately, so
	// early-upstream interruption is exercised. (Unknown-length
	// uploads spool first and never contact upstream mid-stall;
	// that path has its own cancellation test.)
	req.ContentLength = multipartFramingLen(mw.Boundary(), "stalled.bin") + (1 << 20)
	go func() {
		resp, err := http.DefaultClient.Do(req)
		su.result <- uploadClientResult{resp, err}
	}()
	t.Cleanup(su.stop)
	return su
}

func (su *stalledUpload) stop() {
	su.once.Do(func() { close(su.release) })
	su.cancel()
}

// awaitResponse returns status+body, failing if the client does
// not get a response promptly despite its upload still stalling.
func (su *stalledUpload) awaitResponse(t *testing.T, what string) (int, string) {
	t.Helper()
	select {
	case res := <-su.result:
		if res.err != nil {
			t.Fatalf("%s: client error: %v", what, res.err)
		}
		defer res.resp.Body.Close()
		body, err := io.ReadAll(res.resp.Body)
		if err != nil {
			t.Fatalf("%s: reading response: %v", what, err)
		}
		return res.resp.StatusCode, string(body)
	case <-time.After(uploadTestDeadline):
		t.Fatalf("%s: no response within %s while upload stalled", what, uploadTestDeadline)
		return 0, ""
	}
}

// earlyUpstream responds on the wire without consuming the
// request body. It hijacks the connection because a Go handler
// that simply writes and returns does not actually send the
// response until the server discards the unread body — which
// blocks on a stalled upload. CybermanServer (Python) does send
// early responses (e.g. 401) without reading the body, and that
// is the behavior under test.
func earlyUpstream(t *testing.T, status int, body string, started chan struct{}) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		select {
		case started <- struct{}{}:
		default:
		}
		hj, ok := w.(http.Hijacker)
		if !ok {
			w.WriteHeader(status)
			_, _ = io.WriteString(w, body)
			return
		}
		conn, buf, err := hj.Hijack()
		if err != nil {
			return
		}
		t.Cleanup(func() { _ = conn.Close() })
		_, _ = fmt.Fprintf(buf, "HTTP/1.1 %d %s\r\nContent-Type: application/json\r\nContent-Length: %d\r\n\r\n%s",
			status, http.StatusText(status), len(body), body)
		_ = buf.Flush()
		// Keep the connection open: the client must cope with an
		// early response on a live connection, not just a close.
	}
}

// Case 1+2: early upstream error while the incoming client is
// stalled mid-file. Handler must return promptly, report the
// upstream failure (not oversized, not success), release the
// gate, and leave capacity reusable.
func TestUploadEarlyUpstreamStalledClient(t *testing.T) {
	started := make(chan struct{}, 4)
	var mode atomic.Int32 // 0 = early 500, 1 = accept
	mux := http.NewServeMux()
	mux.HandleFunc("/files/upload", func(w http.ResponseWriter, r *http.Request) {
		if mode.Load() == 0 {
			earlyUpstream(t, 500, `{"ok":false}`, started)(w, r)
			return
		}
		_, _ = io.Copy(io.Discard, r.Body)
		_, _ = w.Write([]byte(`{"ok":true}`))
	})
	s := downloadTestServer(t, mux)
	srv, handlerDone := serveUploadHandler(t, s.handleServerUpload)

	up := startStalledUpload(t, srv.URL+"/api/ui/server/upload")
	<-started
	code, body := up.awaitResponse(t, "early upstream")
	if code != 200 || !strings.Contains(body, `"ok":false`) ||
		!strings.Contains(body, "returned 500") {
		t.Fatalf("early upstream: %d %q", code, body)
	}
	waitHandlerDone(t, handlerDone, "early upstream")
	waitGateReleased(t, s, "early upstream")
	up.stop()

	// Capacity reusable: a normal upload succeeds afterwards.
	mode.Store(1)
	rec := httptest.NewRecorder()
	s.handleServerUpload(rec, streamingUploadRequest(context.Background(), "/up", "after.bin", 10))
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"ok":true`) {
		t.Fatalf("upload after early-response cleanup: %d %q", rec.Code, rec.Body.String())
	}
	waitGateReleased(t, s, "after reuse")
}

// Early upstream 2xx before the upload was fully transmitted must
// not be reported as a successful upload.
func TestUploadEarlyUpstreamSuccessNotAccepted(t *testing.T) {
	started := make(chan struct{}, 4)
	s := downloadTestServer(t, earlyUpstream(t, 200, `{"ok":true}`, started))
	srv, handlerDone := serveUploadHandler(t, s.handleServerUpload)

	up := startStalledUpload(t, srv.URL+"/api/ui/server/upload")
	<-started
	code, body := up.awaitResponse(t, "early 2xx")
	if strings.Contains(body, `"ok":true`) {
		t.Fatalf("early 2xx reported as success: %d %q", code, body)
	}
	waitHandlerDone(t, handlerDone, "early 2xx")
	waitGateReleased(t, s, "early 2xx")
	up.stop()
}

// Case 3: upstream connection failure with a stalled client.
func TestUploadUpstreamFailureStalledClient(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close() // nothing listening: connection refused
	st, err := config.Load(filepath.Join(t.TempDir(), "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	_ = st.Update(config.Settings{ServerHost: "127.0.0.1", ServerPort: port})
	s := &server{settings: st,
		downloadGate: newDownloadGate(downloadGateBudget, 100*time.Millisecond)}
	srv, handlerDone := serveUploadHandler(t, s.handleServerUpload)

	up := startStalledUpload(t, srv.URL+"/api/ui/server/upload")
	code, body := up.awaitResponse(t, "upstream failure")
	if code != 200 || !strings.Contains(body, `"ok":false`) ||
		strings.Contains(body, "too large") {
		t.Fatalf("upstream failure misclassified: %d %q", code, body)
	}
	waitHandlerDone(t, handlerDone, "upstream failure")
	waitGateReleased(t, s, "upstream failure")
	up.stop()
}

// Case 4: client cancellation while upstream waits for the body.
func TestUploadClientCancellationRealConn(t *testing.T) {
	started := make(chan struct{}, 4)
	s := downloadTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case started <- struct{}{}:
		default:
		}
		_, _ = io.Copy(io.Discard, r.Body) // waits for full upload
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	srv, handlerDone := serveUploadHandler(t, s.handleServerUpload)

	up := startStalledUpload(t, srv.URL+"/api/ui/server/upload")
	<-started
	up.cancel() // client goes away mid-upload
	waitHandlerDone(t, handlerDone, "client cancellation")
	waitGateReleased(t, s, "client cancellation")
	up.stop()
}

// Case 5: successful upload preserves filename, exact contents,
// size, and multipart field.
func TestUploadSuccessPreservesContents(t *testing.T) {
	var gotName, gotContent atomic.Value
	s := downloadTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f, h, err := r.FormFile("file")
		if err != nil {
			w.WriteHeader(400)
			return
		}
		defer f.Close()
		data, _ := io.ReadAll(f)
		gotName.Store(h.Filename)
		gotContent.Store(string(data))
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	srv, handlerDone := serveUploadHandler(t, s.handleServerUpload)

	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	fw, _ := mw.CreateFormFile("file", "note.txt")
	_, _ = fw.Write([]byte("hello cyberman"))
	_ = mw.Close()
	resp, err := http.Post(srv.URL+"/api/ui/server/upload", mw.FormDataContentType(), &body)
	if err != nil {
		t.Fatal(err)
	}
	respBody, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != 200 || !strings.Contains(string(respBody), `"ok":true`) ||
		!strings.Contains(string(respBody), `"size":14`) ||
		gotName.Load() != "note.txt" || gotContent.Load() != "hello cyberman" {
		t.Fatalf("success upload: %d %q name=%v content=%v",
			resp.StatusCode, respBody, gotName.Load(), gotContent.Load())
	}
	waitHandlerDone(t, handlerDone, "success upload")
	waitGateReleased(t, s, "success upload")
}

// Proxy: early upstream response with stalled browser upload must
// return promptly with the upstream status, gate released.
func TestProxyUploadEarlyUpstreamStalledClient(t *testing.T) {
	started := make(chan struct{}, 4)
	mux := http.NewServeMux()
	mux.HandleFunc("/files/upload", earlyUpstream(t, 500, "upstream boom", started))
	s := downloadTestServer(t, mux)
	srv, handlerDone := serveUploadHandler(t, s.handleServerProxy)

	up := startStalledUpload(t, srv.URL+"/files/upload")
	<-started
	code, body := up.awaitResponse(t, "proxy early upstream")
	if code != 500 || !strings.Contains(body, "upstream boom") {
		t.Fatalf("proxy early upstream: %d %q", code, body)
	}
	waitHandlerDone(t, handlerDone, "proxy early upstream")
	waitGateReleased(t, s, "proxy early upstream")
	up.stop()
}

// Proxy: client cancellation while upstream waits for the body.
func TestProxyUploadClientCancellationRealConn(t *testing.T) {
	started := make(chan struct{}, 4)
	s := downloadTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case started <- struct{}{}:
		default:
		}
		_, _ = io.Copy(io.Discard, r.Body)
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte("<html>ok</html>"))
	}))
	srv, handlerDone := serveUploadHandler(t, s.handleServerProxy)

	up := startStalledUpload(t, srv.URL+"/files/upload")
	<-started
	up.cancel()
	waitHandlerDone(t, handlerDone, "proxy client cancellation")
	waitGateReleased(t, s, "proxy client cancellation")
	up.stop()
}
