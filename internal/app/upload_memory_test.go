package app

// Integration tests for upload streaming + gate accounting.
// Bodies are generated as streams (zeros via io.Pipe) so testing
// at the real 100 MiB cap does not allocate several hundred MiB.

import (
	"context"
	"crypto/sha256"
	"cyberman-command-center/internal/config"
	"encoding/hex"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// streamingUploadRequest builds a multipart POST whose file part
// is size zero bytes, generated on the fly.
func streamingUploadRequest(ctx context.Context, url, name string, size int64) *http.Request {
	pr, pw := io.Pipe()
	mw := multipart.NewWriter(pw)
	go func() {
		fw, err := mw.CreateFormFile("file", name)
		if err == nil {
			_, err = io.Copy(fw, io.LimitReader(zeroReader{}, size))
		}
		if err == nil {
			err = mw.Close()
		}
		if err != nil {
			_ = pw.CloseWithError(err)
		} else {
			_ = pw.Close()
		}
	}()
	req := httptest.NewRequest("POST", url, pr).WithContext(ctx)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.ContentLength = -1
	return req
}

type zeroReader struct{}

func (zeroReader) Read(p []byte) (int, error) {
	for i := range p {
		p[i] = 0
	}
	return len(p), nil
}

func TestDirectDownloadExactlyAtFileCap(t *testing.T) {
	s := downloadTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/octet-stream")
		chunkedWrite(w, serverFileCap)
	}))
	rec := httptest.NewRecorder()
	s.handleServerDownload(rec, httptest.NewRequest("GET", "/x?name=big.bin", nil))
	if rec.Code != 200 || rec.Body.Len() != serverFileCap {
		t.Fatalf("at cap: %d len=%d", rec.Code, rec.Body.Len())
	}
	if got := s.downloadGate.inUse(); got != 0 {
		t.Fatalf("gate leaked: %d", got)
	}
}

func TestDirectDownloadOversizedChunkedFileCap(t *testing.T) {
	s := downloadTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/octet-stream")
		chunkedWrite(w, serverFileCap+1)
	}))
	rec := httptest.NewRecorder()
	s.handleServerDownload(rec, httptest.NewRequest("GET", "/x?name=big.bin", nil))
	if rec.Code != 413 || strings.Contains(rec.Body.String(), "xxxx") ||
		rec.Header().Get("Content-Disposition") != "" {
		t.Fatalf("oversized: %d len=%d", rec.Code, rec.Body.Len())
	}
	if got := s.downloadGate.inUse(); got != 0 {
		t.Fatalf("gate leaked: %d", got)
	}
}

func TestStreamingUploadPreservesAndCaps(t *testing.T) {
	var gotName, gotAuth, gotHash atomic.Value
	var gotSize atomic.Int64
	mux := http.NewServeMux()
	mux.HandleFunc("/files/upload", func(w http.ResponseWriter, r *http.Request) {
		gotAuth.Store(r.Header.Get("Authorization"))
		f, h, err := r.FormFile("file")
		if err != nil {
			// Oversized stream aborts mid-body; FormFile may fail.
			w.WriteHeader(400)
			return
		}
		defer f.Close()
		sum := sha256.New()
		n, _ := io.Copy(sum, f)
		gotHash.Store(hex.EncodeToString(sum.Sum(nil)))
		gotName.Store(h.Filename)
		gotSize.Store(n)
		_, _ = w.Write([]byte(`{"ok":true}`))
	})
	s := downloadTestServer(t, mux)
	_ = s.settings.Update(config.Settings{ServerToken: "upload-test-token"})

	// Small upload: filename + contents preserved byte-for-byte
	// (SHA-256 of the streamed zero fixture) and the exact
	// server-side Authorization value is attached.
	rec := httptest.NewRecorder()
	s.handleServerUpload(rec, streamingUploadRequest(context.Background(), "/up", "hello.txt", 12345))
	wantSum := sha256.Sum256(make([]byte, 12345))
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"ok":true`) ||
		gotName.Load() != "hello.txt" || gotSize.Load() != 12345 ||
		gotAuth.Load() != "Bearer upload-test-token" ||
		gotHash.Load() != hex.EncodeToString(wantSum[:]) {
		t.Fatalf("small upload: %d %q name=%v size=%d auth=%v hash=%v",
			rec.Code, rec.Body.String(), gotName.Load(), gotSize.Load(), gotAuth.Load(), gotHash.Load())
	}
	// Exactly at cap: accepted, streamed.
	rec = httptest.NewRecorder()
	s.handleServerUpload(rec, streamingUploadRequest(context.Background(), "/up", "max.bin", serverFileCap))
	if rec.Code != 200 || gotSize.Load() != serverFileCap {
		t.Fatalf("max upload: %d %q size=%d", rec.Code, rec.Body.String(), gotSize.Load())
	}
	// One byte over: 413, gate released.
	rec = httptest.NewRecorder()
	s.handleServerUpload(rec, streamingUploadRequest(context.Background(), "/up", "over.bin", serverFileCap+1))
	if rec.Code != 413 {
		t.Fatalf("oversized upload: %d %q", rec.Code, rec.Body.String())
	}
	if got := s.downloadGate.inUse(); got != 0 {
		t.Fatalf("gate leaked: %d", got)
	}
}

func TestUploadUpstreamFailureAndCancellation(t *testing.T) {
	block := make(chan struct{})
	started := make(chan struct{}, 4)
	s := downloadTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		started <- struct{}{}
		select {
		case <-block:
		case <-r.Context().Done():
		}
		w.WriteHeader(500)
	}))

	// Concurrent uploads: first holds the 100 MiB reservation,
	// second is retryable-503 (budget strategy), gate intact.
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan int, 1)
	go func() {
		rec := httptest.NewRecorder()
		s.handleServerUpload(rec, streamingUploadRequest(ctx, "/up", "a.bin", 1<<20))
		done <- rec.Code
	}()
	<-started
	rec := httptest.NewRecorder()
	s.handleServerUpload(rec, streamingUploadRequest(context.Background(), "/up", "b.bin", 10))
	if rec.Code != 503 || rec.Header().Get("Retry-After") == "" {
		t.Fatalf("concurrent upload: %d", rec.Code)
	}
	// Client cancellation: handler must return (no blocked pipe
	// goroutine) and release the gate.
	cancel()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("upload handler blocked after cancellation")
	}
	if got := s.downloadGate.inUse(); got != 0 {
		t.Fatalf("gate leaked after cancel: %d", got)
	}
	close(block)
	// Capacity reusable after failure/cancel.
	rec = httptest.NewRecorder()
	s.handleServerUpload(rec, streamingUploadRequest(context.Background(), "/up", "c.bin", 10))
	if got := s.downloadGate.inUse(); got != 0 {
		t.Fatalf("gate leaked after reuse: %d (code %d)", got, rec.Code)
	}
}

func TestProxyUploadStreaming(t *testing.T) {
	var gotSize atomic.Int64
	var gotAuth atomic.Value
	mux := http.NewServeMux()
	mux.HandleFunc("/files/upload", func(w http.ResponseWriter, r *http.Request) {
		gotAuth.Store(r.Header.Get("Authorization"))
		n, err := io.Copy(io.Discard, r.Body)
		gotSize.Store(n)
		if err != nil {
			w.WriteHeader(400)
			return
		}
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte("<html>uploaded</html>"))
	})
	s := downloadTestServer(t, mux)
	_ = s.settings.Update(config.Settings{ServerToken: "upload-test-token"})

	// Valid multipart upload streams through, exact auth attached.
	rec := httptest.NewRecorder()
	s.handleServerProxy(rec, streamingUploadRequest(context.Background(), "/files/upload", "p.bin", 54321))
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "uploaded") || gotSize.Load() <= 54321 ||
		gotAuth.Load() != "Bearer upload-test-token" {
		t.Fatalf("proxy upload: %d %q size=%d auth=%v", rec.Code, rec.Body.String(), gotSize.Load(), gotAuth.Load())
	}
	// Declared-oversized: rejected before upstream.
	req := streamingUploadRequest(context.Background(), "/files/upload", "p.bin", 10)
	req.ContentLength = serverFileCap + (2 << 20)
	rec = httptest.NewRecorder()
	s.handleServerProxy(rec, req)
	if rec.Code != 413 {
		t.Fatalf("declared oversized proxy upload: %d", rec.Code)
	}
	// Unknown-length oversized: aborted, 413, gate released.
	rec = httptest.NewRecorder()
	s.handleServerProxy(rec, streamingUploadRequest(context.Background(), "/files/upload", "p.bin", serverFileCap+(2<<20)))
	if rec.Code != 413 {
		t.Fatalf("streamed oversized proxy upload: %d %q", rec.Code, rec.Body.String())
	}
	if got := s.downloadGate.inUse(); got != 0 {
		t.Fatalf("gate leaked: %d", got)
	}
}
