package app

// Remaining real-HTTP upload lifecycle gaps after PR #22/#23:
// exact file-size limit and one byte over, through both the
// direct handler and the /files/upload proxy, over real
// connections with streamed zero fixtures (no 100 MiB
// allocations); plus a subsequent independent proxy upload
// succeeding after a stalled-client early-response cleanup,
// with a goroutine-settle check. Scenarios A–D, stalled
// clients, client cancellation, malformed/truncated input,
// upstream failure, auth, and byte-for-byte integrity are
// covered in upload_cancellation_test.go,
// upload_lifecycle_regressions_test.go, and
// upload_memory_test.go.

import (
	"bytes"
	"context"
	"io"
	"mime/multipart"
	"net/http"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// streamMultipartUpload POSTs a multipart file of exactly size
// zero bytes over a real connection, streaming so the fixture
// itself never allocates the file.
func streamMultipartUpload(t *testing.T, url string, size int64) (int, string, bool) {
	t.Helper()
	// Bounded request context: a blocked upload fails the test
	// instead of hanging it, and cancellation unblocks the
	// transport's pipe reads.
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	pr, pw := io.Pipe()
	mw := multipart.NewWriter(pw)
	writerDone := make(chan struct{})
	go func() {
		defer close(writerDone)
		fw, err := mw.CreateFormFile("file", "big.bin")
		if err == nil {
			_, err = io.CopyN(fw, zeroReader{}, size)
		}
		if err == nil {
			err = mw.Close()
		}
		_ = pw.CloseWithError(err)
	}()
	// joinWriter closes the pipe reader (unblocking a writer
	// stuck writing after an early/failed response) and proves
	// the writer goroutine terminated, on every exit path.
	joinWriter := func() {
		t.Helper()
		_ = pr.Close()
		select {
		case <-writerDone:
		case <-time.After(uploadTestDeadline):
			t.Fatal("streamMultipartUpload: writer goroutine blocked after pipe close")
		}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, pr)
	if err != nil {
		joinWriter()
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.ContentLength = -1
	type result struct {
		code  int
		body  string
		close bool
		err   error
	}
	done := make(chan result, 1)
	go func() {
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			done <- result{err: err}
			return
		}
		defer resp.Body.Close()
		data, _ := io.ReadAll(resp.Body)
		done <- result{resp.StatusCode, string(data), resp.Close, nil}
	}()
	select {
	case res := <-done:
		// Success or failure: close the pipe and join the
		// writer so it can never outlive this helper blocked
		// on a write nobody is reading.
		joinWriter()
		if res.err != nil {
			t.Fatalf("upload client: %v", res.err)
		}
		return res.code, res.body, res.close
	case <-ctx.Done():
		cancel() // interrupt the transport
		joinWriter()
		select {
		case <-done: // client goroutine exited too
		case <-time.After(uploadTestDeadline):
			t.Fatal("streamMultipartUpload: client goroutine blocked after cancel")
		}
		t.Fatalf("upload did not complete within 60s (blocked producer?): %v", ctx.Err())
		return 0, "", false
	}
}

// countingUpstream records how many file bytes it received.
func countingUpstream(received *atomic.Int64) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		f, _, err := r.FormFile("file")
		if err != nil {
			// Oversized uploads abort mid-stream; drain what
			// arrived so the count reflects partial receipt.
			n, _ := io.Copy(io.Discard, r.Body)
			received.Store(n)
			w.WriteHeader(400)
			return
		}
		defer f.Close()
		n, _ := io.Copy(io.Discard, f)
		received.Store(n)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}
}

func TestDirectUploadExactCapAndOverRealHTTP(t *testing.T) {
	var received atomic.Int64
	mux := http.NewServeMux()
	mux.HandleFunc("/files/upload", countingUpstream(&received))
	s := downloadTestServer(t, mux)
	srv, handlerDone := serveUploadHandler(t, s.handleServerUpload)
	url := srv.URL + "/api/ui/server/upload"

	code, body, closed := streamMultipartUpload(t, url, serverFileCap)
	if code != 200 || !strings.Contains(body, `"ok":true`) || received.Load() != serverFileCap {
		t.Fatalf("exact cap: %d %q received=%d", code, body, received.Load())
	}
	if !closed {
		t.Fatal("exact cap: upload connection must close")
	}
	waitHandlerDone(t, handlerDone, "exact cap")
	assertGateReusable(t, s, "exact cap")

	code, body, _ = streamMultipartUpload(t, url, serverFileCap+1)
	if code != 413 || strings.Contains(body, `"ok":true`) {
		t.Fatalf("cap+1: %d %q", code, body)
	}
	waitHandlerDone(t, handlerDone, "cap+1")
	assertGateReusable(t, s, "cap+1")
}

func TestProxyUploadExactCapAndOverRealHTTP(t *testing.T) {
	var received atomic.Int64
	mux := http.NewServeMux()
	mux.HandleFunc("/files/upload", countingUpstream(&received))
	s := downloadTestServer(t, mux)
	srv, handlerDone := serveUploadHandler(t, s.handleServerProxy)
	url := srv.URL + "/files/upload"

	// File exactly at the 100 MiB cap fits within the proxy's
	// multipart overhead allowance and must succeed intact.
	code, body, closed := streamMultipartUpload(t, url, serverFileCap)
	if code != 200 || !strings.Contains(body, `"ok":true`) || received.Load() != serverFileCap {
		t.Fatalf("proxy exact cap: %d %q received=%d", code, body, received.Load())
	}
	if !closed {
		t.Fatal("proxy exact cap: upload connection must close")
	}
	waitHandlerDone(t, handlerDone, "proxy exact cap")
	assertGateReusable(t, s, "proxy exact cap")

	// Well past cap+overhead: rejected 413, never success.
	code, body, _ = streamMultipartUpload(t, url, serverFileCap+(2<<20))
	if code != 413 || strings.Contains(body, `"ok":true`) {
		t.Fatalf("proxy oversized: %d %q", code, body)
	}
	waitHandlerDone(t, handlerDone, "proxy oversized")
	assertGateReusable(t, s, "proxy oversized")
}

// After a stalled proxy upload is interrupted by an early
// upstream response, a subsequent independent upload succeeds
// and goroutines settle back to baseline (no leaked transport
// or producer goroutine).
func TestProxyStalledThenSubsequentUploadSucceeds(t *testing.T) {
	started := make(chan struct{}, 4)
	var mode atomic.Int32 // 0 = early 500, 1 = accept
	mux := http.NewServeMux()
	mux.HandleFunc("/files/upload", func(w http.ResponseWriter, r *http.Request) {
		if mode.Load() == 0 {
			earlyUpstream(t, 500, "upstream boom", started)(w, r)
			return
		}
		_, _ = io.Copy(io.Discard, r.Body)
		_, _ = w.Write([]byte(`{"ok":true}`))
	})
	s := downloadTestServer(t, mux)
	srv, handlerDone := serveUploadHandler(t, s.handleServerProxy)

	runtime.GC()
	baseline := runtime.NumGoroutine()

	up := startStalledUpload(t, srv.URL+"/files/upload")
	<-started
	code, body := up.awaitResponse(t, "proxy stalled early")
	if code != 500 || !strings.Contains(body, "upstream boom") {
		t.Fatalf("proxy stalled early: %d %q", code, body)
	}
	waitHandlerDone(t, handlerDone, "proxy stalled early")
	assertGateReusable(t, s, "proxy stalled early")
	up.stop()

	mode.Store(1)
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fw, _ := mw.CreateFormFile("file", "after.bin")
	_, _ = fw.Write([]byte("after cleanup"))
	_ = mw.Close()
	resp, err := http.Post(srv.URL+"/files/upload", mw.FormDataContentType(), &buf)
	if err != nil {
		t.Fatal(err)
	}
	data, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != 200 || !strings.Contains(string(data), `"ok":true`) {
		t.Fatalf("subsequent proxy upload: %d %q", resp.StatusCode, data)
	}
	waitHandlerDone(t, handlerDone, "subsequent proxy upload")
	assertGateReusable(t, s, "subsequent proxy upload")

	deadline := time.Now().Add(uploadTestDeadline)
	for runtime.NumGoroutine() > baseline+4 {
		if time.Now().After(deadline) {
			t.Fatalf("goroutines did not settle: baseline=%d now=%d",
				baseline, runtime.NumGoroutine())
		}
		time.Sleep(20 * time.Millisecond)
	}
}
