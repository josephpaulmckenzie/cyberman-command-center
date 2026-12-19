package app

// Regression tests for the CybermanServer v6 upload 411:
// handleServerUpload streamed through an io.Pipe with unknown
// length, and CybermanServer requires a valid Content-Length
// for multipart uploads. The upstream stub here is phone-style:
// it 411s without a positive Content-Length, reads exactly that
// many bytes, and verifies the transmitted body matches it.

import (
	"bytes"
	"context"
	"cyberman-command-center/internal/config"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type phoneUploadCapture struct {
	hits        atomic.Int64
	contentLen  atomic.Int64
	bodyLen     atomic.Int64
	declaredHdr atomic.Value // string
	name        atomic.Value // string
	content     atomic.Value // string
	auth        atomic.Value // string
}

// phoneStyleUploadUpstream mimics CybermanServer v6
// _handle_upload: missing/invalid Content-Length is 411, then
// exactly Content-Length bytes are read and parsed.
func phoneStyleUploadUpstream(cap *phoneUploadCapture) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/files/upload", func(w http.ResponseWriter, r *http.Request) {
		cap.hits.Add(1)
		cap.contentLen.Store(r.ContentLength)
		cap.declaredHdr.Store(r.Header.Get("Content-Length"))
		cap.auth.Store(r.Header.Get("Authorization"))
		if r.ContentLength <= 0 {
			w.WriteHeader(411)
			_, _ = w.Write([]byte("411 missing Content-Length"))
			return
		}
		body, err := io.ReadAll(io.LimitReader(r.Body, r.ContentLength+1))
		cap.bodyLen.Store(int64(len(body)))
		if err != nil || int64(len(body)) != r.ContentLength {
			w.WriteHeader(400)
			return
		}
		mr, err := r.MultipartReader()
		_ = mr
		// Re-parse from the captured bytes: r.Body is consumed.
		ct := r.Header.Get("Content-Type")
		boundary := strings.TrimPrefix(ct, "multipart/form-data; boundary=")
		part, err := multipart.NewReader(bytes.NewReader(body), boundary).NextPart()
		if err != nil {
			w.WriteHeader(400)
			return
		}
		data, err := io.ReadAll(part)
		if err != nil {
			w.WriteHeader(400)
			return
		}
		cap.name.Store(part.FileName())
		cap.content.Store(string(data))
		_, _ = w.Write([]byte(`{"ok":true}`))
	})
	return mux
}

func assertPhoneAccepted(t *testing.T, cap *phoneUploadCapture, wantName, wantContent string) {
	t.Helper()
	if cap.contentLen.Load() <= 0 {
		t.Fatalf("upstream Content-Length=%d, want positive (phone would 411)", cap.contentLen.Load())
	}
	if cap.bodyLen.Load() != cap.contentLen.Load() {
		t.Fatalf("transmitted body %d bytes != Content-Length %d", cap.bodyLen.Load(), cap.contentLen.Load())
	}
	if cap.declaredHdr.Load() == "" || cap.declaredHdr.Load() == "0" {
		t.Fatalf("upstream Content-Length header=%v", cap.declaredHdr.Load())
	}
	if cap.name.Load() != wantName || cap.content.Load() != wantContent {
		t.Fatalf("upstream got name=%v content=%q, want %q %q",
			cap.name.Load(), cap.content.Load(), wantName, wantContent)
	}
}

// Browser-shaped upload: Safari/Chrome FormData framing, declared
// Content-Length, image content type, filename with spaces. This
// is the exact request that previously got the 411.
func TestUploadBrowserFormDataContentLength(t *testing.T) {
	var cap phoneUploadCapture
	s := downloadTestServer(t, phoneStyleUploadUpstream(&cap))
	_ = s.settings.Update(config.Settings{ServerToken: "upload-test-token"})
	srv, handlerDone := serveUploadHandler(t, s.handleServerUpload)

	boundary := "----WebKitFormBoundary7MA4YWxkTrZu0gW"
	fileData := strings.Repeat("JPEGDATA", 5000)
	body := "--" + boundary + "\r\n" +
		"Content-Disposition: form-data; name=\"file\"; filename=\"my photo (1).jpg\"\r\n" +
		"Content-Type: image/jpeg\r\n\r\n" +
		fileData + "\r\n--" + boundary + "--\r\n"
	resp, err := http.Post(srv.URL+"/api/ui/server/upload",
		"multipart/form-data; boundary="+boundary, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	respBody, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != 200 || !strings.Contains(string(respBody), `"ok":true`) {
		t.Fatalf("browser upload: %d %q", resp.StatusCode, respBody)
	}
	assertPhoneAccepted(t, &cap, "my photo (1).jpg", fileData)
	if cap.auth.Load() != "Bearer upload-test-token" {
		t.Fatalf("auth=%v", cap.auth.Load())
	}
	waitHandlerDone(t, handlerDone, "browser upload")
	assertGateReusable(t, s, "browser upload")
}

// Declared-length uploads of several sizes (including empty)
// stream with an exact upstream Content-Length.
func TestUploadDeclaredLengthExactContentLength(t *testing.T) {
	for _, size := range []int{0, 1, 12345, 1 << 20} {
		var cap phoneUploadCapture
		s := downloadTestServer(t, phoneStyleUploadUpstream(&cap))
		var body bytes.Buffer
		mw := multipart.NewWriter(&body)
		fw, _ := mw.CreateFormFile("file", "data.bin")
		_, _ = fw.Write(bytes.Repeat([]byte("z"), size))
		_ = mw.Close()
		req := httptest.NewRequest("POST", "/api/ui/server/upload", &body)
		req.Header.Set("Content-Type", mw.FormDataContentType())
		rec := httptest.NewRecorder()
		s.handleServerUpload(rec, req)
		if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"ok":true`) {
			t.Fatalf("size %d: %d %q", size, rec.Code, rec.Body.String())
		}
		assertPhoneAccepted(t, &cap, "data.bin", strings.Repeat("z", size))
		if got := s.downloadGate.inUse(); got != 0 {
			t.Fatalf("size %d: gate leaked %d", size, got)
		}
	}
}

// Unknown-length uploads spool to a bounded temp file, then send
// with an exact Content-Length; contents arrive intact.
func TestUploadUnknownLengthSpooledContentLength(t *testing.T) {
	var cap phoneUploadCapture
	s := downloadTestServer(t, phoneStyleUploadUpstream(&cap))
	rec := httptest.NewRecorder()
	s.handleServerUpload(rec, streamingUploadRequest(context.Background(), "/up", "spooled.bin", 54321))
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"ok":true`) {
		t.Fatalf("unknown-length upload: %d %q", rec.Code, rec.Body.String())
	}
	assertPhoneAccepted(t, &cap, "spooled.bin", string(make([]byte, 54321)))
	assertGateReusable(t, s, "unknown-length upload")
}

// Unknown-length oversized is rejected during spooling, before
// any upstream contact; declared-oversized likewise.
func TestUploadOversizedRejectedBeforeUpstream(t *testing.T) {
	var cap phoneUploadCapture
	s := downloadTestServer(t, phoneStyleUploadUpstream(&cap))

	rec := httptest.NewRecorder()
	s.handleServerUpload(rec, streamingUploadRequest(context.Background(), "/up", "over.bin", serverFileCap+1))
	if rec.Code != 413 {
		t.Fatalf("unknown-length oversized: %d %q", rec.Code, rec.Body.String())
	}
	if cap.hits.Load() != 0 {
		t.Fatalf("oversized reached upstream %d time(s)", cap.hits.Load())
	}
	assertGateReusable(t, s, "unknown-length oversized")

	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	fw, _ := mw.CreateFormFile("file", "over.bin")
	_, _ = fw.Write([]byte("small body, huge declared length"))
	_ = mw.Close()
	req := httptest.NewRequest("POST", "/api/ui/server/upload", &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.ContentLength = serverFileCap + (1 << 20)
	rec = httptest.NewRecorder()
	s.handleServerUpload(rec, req)
	if rec.Code != 413 {
		t.Fatalf("declared oversized: %d %q", rec.Code, rec.Body.String())
	}
	if cap.hits.Load() != 0 {
		t.Fatalf("declared oversized reached upstream %d time(s)", cap.hits.Load())
	}
	assertGateReusable(t, s, "declared oversized")
}

// A declared length that does not match the actual file (either
// direction) must fail, never deliver a truncated/padded file
// as success.
func TestUploadDeclaredLengthMismatchFails(t *testing.T) {
	for _, delta := range []int64{100, -10} {
		var cap phoneUploadCapture
		s := downloadTestServer(t, phoneStyleUploadUpstream(&cap))
		var body bytes.Buffer
		mw := multipart.NewWriter(&body)
		fw, _ := mw.CreateFormFile("file", "mismatch.bin")
		_, _ = fw.Write(bytes.Repeat([]byte("m"), 4096))
		_ = mw.Close()
		req := httptest.NewRequest("POST", "/api/ui/server/upload", &body)
		req.Header.Set("Content-Type", mw.FormDataContentType())
		req.ContentLength = int64(body.Len()) + delta
		rec := httptest.NewRecorder()
		s.handleServerUpload(rec, req)
		if strings.Contains(rec.Body.String(), `"ok":true`) {
			t.Fatalf("delta %d: mismatch reported success: %d %q", delta, rec.Code, rec.Body.String())
		}
		if got := s.downloadGate.inUse(); got != 0 {
			t.Fatalf("delta %d: gate leaked %d", delta, got)
		}
	}
}

// Unknown-length stalled upload cancelled by the client while
// spooling: upstream is never contacted, handler returns
// promptly, gate reusable, no producer/temp leak.
func TestUploadUnknownLengthStalledCancel(t *testing.T) {
	var cap phoneUploadCapture
	s := downloadTestServer(t, phoneStyleUploadUpstream(&cap))
	srv, handlerDone := serveUploadHandler(t, s.handleServerUpload)

	pr, pw := io.Pipe()
	mw := multipart.NewWriter(pw)
	release := make(chan struct{})
	go func() {
		fw, err := mw.CreateFormFile("file", "stalled-unknown.bin")
		if err == nil {
			_, err = fw.Write([]byte("partial"))
		}
		if err != nil {
			_ = pw.CloseWithError(err)
			return
		}
		<-release
		_ = pw.Close()
	}()
	defer close(release)
	ctx, cancel := context.WithCancel(context.Background())
	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		srv.URL+"/api/ui/server/upload", pr)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.ContentLength = -1
	go func() {
		resp, err := http.DefaultClient.Do(req)
		if err == nil {
			_ = resp.Body.Close()
		}
	}()
	// Wait until the handler holds the gate (entered spooling),
	// then cancel; handler completion is the strict proof.
	deadline := time.Now().Add(uploadTestDeadline)
	for s.downloadGate.inUse() == 0 {
		if time.Now().After(deadline) {
			t.Fatal("handler never entered upload")
		}
		time.Sleep(5 * time.Millisecond)
	}
	cancel()
	waitHandlerDone(t, handlerDone, "unknown-length stalled cancel")
	if cap.hits.Load() != 0 {
		t.Fatalf("stalled unknown-length upload contacted upstream %d time(s)", cap.hits.Load())
	}
	assertGateReusable(t, s, "unknown-length stalled cancel")
}
