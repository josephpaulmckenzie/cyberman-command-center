package app

// CybermanServer integration (v1.7.0): Command Center proxies the
// iPhone 7 server's status/files API. Allowlisted paths only, size
// caps, sanitized filenames — never an arbitrary URL fetch. The
// server itself stays independent on the iPhone (always-on box);
// this is controls in one pane, not a merge of the server onto the Mac.

import (
	"bytes"
	"context"
	"cyberman-command-center/internal/apiclient"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

const (
	serverOfflineMsg = "CybermanServer unreachable — check the iPhone is plugged in and on Wi-Fi; after a reboot it needs re-jailbreak (open Dopamine, tap Jailbreak) before the dashboard returns."
	serverJSONCap    = 1 << 20
	serverThumbCap   = 10 << 20
	serverFileCap    = 100 << 20 // matches CybermanServer upload cap
)

func (s *server) serverBase() (string, error) {
	st := s.settings.Get()
	host := strings.TrimSpace(st.ServerHost)
	if host == "" || strings.ContainsAny(host, "/\\ \t") || strings.Contains(host, "://") {
		return "", fmt.Errorf("CybermanServer IP not set — add it in Settings")
	}
	port := st.ServerPort
	if port <= 0 || port > 65535 {
		port = 8000
	}
	scheme := "http"
	if strings.TrimSpace(st.ServerTLSFingerprint) != "" {
		scheme = "https"
	}
	return apiclient.BaseURL(scheme, host, port), nil
}

// addServerAuth attaches the CybermanServer bearer token
// (settings serverToken, CybermanServer v5 auth) when one is
// configured. Empty token = legacy pre-v5 server, no header —
// behavior unchanged. The token is never logged. Every
// CybermanServer request must go through this (status/files
// JSON, file download, uploads, alert-file proxy).
func (s *server) addServerAuth(req *http.Request) {
	if tok := s.settings.Get().ServerToken; tok != "" {
		req.Header.Set("Authorization", "Bearer "+tok)
	}
}

// serverGetJSON fetches one of the two allowlisted JSON endpoints.
func (s *server) serverGetJSON(p string) (map[string]any, error) {
	return s.serverGetJSONContext(context.Background(), p)
}

func (s *server) serverGetJSONContext(ctx context.Context, p string) (map[string]any, error) {
	if p != "/api/status" && p != "/api/files" {
		return nil, fmt.Errorf("path not allowed")
	}
	base, err := s.serverBase()
	if err != nil {
		return nil, err
	}
	client := apiclient.PinnedHTTPClient(4*time.Second, s.settings.Get().ServerTLSFingerprint)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+p, nil)
	if err != nil {
		return nil, fmt.Errorf("%s", serverOfflineMsg)
	}
	s.addServerAuth(req)
	resp, err := client.Do(req)
	if err != nil {
		if strings.Contains(err.Error(), "certificate fingerprint mismatch") ||
			strings.Contains(err.Error(), "server presented no certificate") {
			return nil, fmt.Errorf("CybermanServer TLS fingerprint mismatch — the certificate does not match the saved serverTlsFingerprint; re-pair with the fingerprint from the server update output")
		}
		return nil, fmt.Errorf("%s", serverOfflineMsg)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
			return nil, fmt.Errorf("CybermanServer returned %d for %s — token rejected; paste the current serverToken (CybermanServer token) in Settings and Save", resp.StatusCode, p)
		}
		if resp.StatusCode == http.StatusTooManyRequests {
			return nil, fmt.Errorf("CybermanServer returned 429 for %s — too many wrong-token attempts; wait a minute, then test again", p)
		}
		return nil, fmt.Errorf("CybermanServer returned %d for %s", resp.StatusCode, p)
	}
	var data map[string]any
	if err := json.NewDecoder(io.LimitReader(resp.Body, serverJSONCap)).Decode(&data); err != nil {
		return nil, fmt.Errorf("CybermanServer sent unreadable JSON")
	}
	return data, nil
}

func (s *server) serverSection() apiclient.Section {
	return s.serverSectionContext(context.Background())
}

func (s *server) serverSectionContext(ctx context.Context) apiclient.Section {
	data, err := s.serverGetJSONContext(ctx, "/api/status")
	if err != nil {
		return apiclient.Section{Connected: false, Reason: err.Error()}
	}
	return apiclient.Section{Connected: true, Data: data}
}

func (s *server) handleServerStatus(w http.ResponseWriter, r *http.Request) {
	sec := s.serverSection()
	writeJSON(w, 200, map[string]any{"ok": sec.Connected, "server": sec})
}

// handleServerTest backs the Settings "Test CybermanServer"
// button: saved settings only, reports connected + version or the
// exact failure (401 token, fingerprint mismatch, unreachable).
func (s *server) handleServerTest(w http.ResponseWriter, r *http.Request) {
	data, err := s.serverGetJSON("/api/status")
	if err != nil {
		writeJSON(w, 200, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true, "version": data["version"]})
}

func (s *server) handleServerFiles(w http.ResponseWriter, r *http.Request) {
	data, err := s.serverGetJSON("/api/files")
	if err != nil {
		writeJSON(w, 200, map[string]any{"ok": false, "error": err.Error(), "files": []any{}})
		return
	}
	files, _ := data["files"].([]any)
	if files == nil {
		files = []any{}
	}
	writeJSON(w, 200, map[string]any{"ok": true, "files": files})
}

// sanitizeServerFilename: plain visible basename only, mirroring the
// server's own rules. Returns "" when unacceptable.
func sanitizeServerFilename(name string) string {
	name = strings.TrimSpace(name)
	if name == "" || len(name) > 200 || strings.ContainsAny(name, "/\\\x00") ||
		strings.HasPrefix(name, ".") || name == "." || name == ".." {
		return ""
	}
	if path.Base(name) != name || filepath.Base(name) != name {
		return ""
	}
	return name
}

func isImageName(name string) bool {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".jpg", ".jpeg", ".png", ".gif", ".webp":
		return true
	}
	return false
}

// handleServerDownload proxies GET /files/<name>; ?thumb=1 serves
// images inline with a smaller cap for snapshot thumbnails.
func (s *server) handleServerDownload(w http.ResponseWriter, r *http.Request) {
	name := sanitizeServerFilename(r.URL.Query().Get("name"))
	if name == "" {
		writeJSON(w, 400, map[string]any{"ok": false, "error": "bad file name"})
		return
	}
	thumb := r.URL.Query().Get("thumb") == "1"
	if thumb && !isImageName(name) {
		writeJSON(w, 400, map[string]any{"ok": false, "error": "thumbnails are images only"})
		return
	}
	base, err := s.serverBase()
	if err != nil {
		writeJSON(w, 200, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	capBytes := int64(serverFileCap)
	if thumb {
		capBytes = serverThumbCap
	}
	release, ok := s.acquireDownloadBudget(w, r, capBytes)
	if !ok {
		return
	}
	defer release()
	client := apiclient.PinnedHTTPClient(30*time.Second, s.settings.Get().ServerTLSFingerprint)
	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, base+"/files/"+url.PathEscape(name), nil)
	if err != nil {
		writeJSON(w, 502, map[string]any{"ok": false, "error": serverOfflineMsg})
		return
	}
	s.addServerAuth(req)
	resp, err := client.Do(req)
	if err != nil {
		writeJSON(w, 502, map[string]any{"ok": false, "error": serverOfflineMsg})
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		writeJSON(w, resp.StatusCode, map[string]any{"ok": false, "error": fmt.Sprintf("CybermanServer returned %d", resp.StatusCode)})
		return
	}
	// Verify the complete body before committing success
	// headers: oversized, truncated, or interrupted upstream
	// responses are errors, never partial "successful" files.
	data, err := readVerifiedBody(resp, capBytes)
	if err != nil {
		if errors.Is(err, errBodyTooLarge) {
			writeJSON(w, 413, map[string]any{"ok": false, "error": "file too large to proxy"})
		} else {
			writeJSON(w, 502, map[string]any{"ok": false, "error": "CybermanServer response was incomplete; download not delivered"})
		}
		return
	}
	ctype := mime.TypeByExtension(strings.ToLower(filepath.Ext(name)))
	if ctype == "" {
		ctype = "application/octet-stream"
	}
	w.Header().Set("Content-Type", ctype)
	disposition := "attachment"
	if thumb {
		disposition = "inline"
	}
	w.Header().Set("Content-Disposition", fmt.Sprintf("%s; filename*=UTF-8''%s", disposition, url.PathEscape(name)))
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	w.WriteHeader(200)
	_, _ = w.Write(data)
}

// uploadPrefixReader counts bytes consumed from the incoming
// body. While throttled it returns at most one byte per Read:
// mime/multipart buffers through a bufio.Reader, and with
// single-byte underlying reads that buffer can never read ahead
// into the file content, so the count at the moment NextPart
// returns the file part is exactly the incoming multipart
// prefix length (boundary line + part headers). Throttling is
// lifted before the file content itself is read, so the upload
// proper streams at full speed.
type uploadPrefixReader struct {
	r        io.Reader
	n        atomic.Int64
	throttle atomic.Bool
}

func (u *uploadPrefixReader) Read(p []byte) (int, error) {
	if u.throttle.Load() && len(p) > 1 {
		p = p[:1]
	}
	n, err := u.r.Read(p)
	u.n.Add(int64(n))
	return n, err
}

// uploadDeadlineReader refreshes the incoming read deadline
// before every Read while spooling an unknown-length upload, so
// a stalled client cannot hold the gate forever. Client
// cancellation still interrupts immediately via the handler's
// watcher expiring the deadline.
type uploadDeadlineReader struct {
	rc *http.ResponseController
	r  io.Reader
}

func (d uploadDeadlineReader) Read(p []byte) (int, error) {
	_ = d.rc.SetReadDeadline(time.Now().Add(uploadSpoolStallTimeout))
	return d.r.Read(p)
}

const uploadSpoolStallTimeout = 60 * time.Second

var errUploadSizeMismatch = errors.New("upload size does not match declared length")

// handleServerUpload accepts one multipart file (field "file", capped)
// and forwards it to CybermanServer /files/upload. CybermanServer
// requires an upstream Content-Length (411 without one), so the
// file size must be known before the upstream request starts:
//
//   - Declared incoming length, file part first (the browser
//     FormData shape): file size = Content-Length minus the
//     measured incoming multipart prefix and the closing-boundary
//     suffix, and the file streams through an io.Pipe exactly as
//     before — no full-file copy in memory. The producer verifies
//     the streamed byte count against the derived size, so a
//     framing mismatch aborts instead of silently truncating.
//   - Unknown incoming length (or parts before the file): the
//     file part is spooled to a bounded (100 MiB cap), 0600
//     temporary file first, then streamed from disk with its
//     exact size. Memory stays bounded either way; the gate
//     reservation is held throughout.
//
// Lifecycle: the producer goroutine can block in two places —
// writing to the pipe (upstream stopped reading) or reading the
// incoming file part (client stalled). Closing the pipe reader
// unblocks the first; only a read deadline unblocks the second,
// because net/http's request body holds its mutex across Read, so
// closing r.Body from another goroutine would itself block and
// never interrupt the read. So when the upstream exchange ends
// (early response, upstream failure, timeout, client
// cancellation) before the producer finished, we close the pipe
// reader AND expire the incoming read deadline via
// ResponseController, then join the producer. EnableFullDuplex
// lets the response be written while the incoming body is still
// unread instead of the server first discarding up to 256 KiB of
// a possibly stalled upload. Both are no-ops (ErrNotSupported)
// under httptest.Recorder; the real server supports them.
func (s *server) handleServerUpload(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, 405, map[string]any{"ok": false, "error": "POST only"})
		return
	}
	rc := http.NewResponseController(w)
	_ = rc.EnableFullDuplex()
	// Never reuse this connection: several paths return with the
	// incoming body unread or its read deadline expired, and
	// net/http connection reuse after that (full-duplex +
	// expired deadline) can panic with "invalid concurrent
	// Body.Read call" while peeking for the next request —
	// reproduced by TestUploadMalformedMultipartRejected.
	// Uploads are infrequent; closing is the safe tradeoff.
	w.Header().Set("Connection", "close")
	interruptIncoming := func() { _ = rc.SetReadDeadline(time.Now()) }
	// Client cancellation must interrupt an incoming read even
	// before the upstream exchange starts (e.g. while searching
	// for the file part). The watcher is joined before return so
	// it can never fire after ServeHTTP returns — the request
	// context is canceled then too, and expiring the deadline
	// would poison a reused connection.
	stopWatch := make(chan struct{})
	watchDone := make(chan struct{})
	go func() {
		defer close(watchDone)
		select {
		case <-r.Context().Done():
			interruptIncoming()
		case <-stopWatch:
		}
	}()
	defer func() {
		close(stopWatch)
		<-watchDone
	}()

	release, ok := s.acquireDownloadBudget(w, r, serverFileCap)
	if !ok {
		interruptIncoming() // unread body: don't let cleanup discard-block
		return
	}
	defer release()
	base, err := s.serverBase()
	if err != nil {
		interruptIncoming()
		writeJSON(w, 200, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, serverFileCap+(1<<20))
	counter := &uploadPrefixReader{r: r.Body}
	counter.throttle.Store(true)
	r.Body = io.NopCloser(counter)
	mr, err := r.MultipartReader()
	if err != nil {
		interruptIncoming()
		writeJSON(w, 400, map[string]any{"ok": false, "error": "no file uploaded (100 MB max)"})
		return
	}
	var part *multipart.Part
	var name string
	precedingParts := false
	for {
		p, err := mr.NextPart()
		if err != nil {
			break
		}
		if p.FormName() == "file" && p.FileName() != "" {
			part = p
			name = sanitizeServerFilename(filepath.Base(p.FileName()))
			break
		}
		precedingParts = true
		counter.throttle.Store(false)
		_, _ = io.Copy(io.Discard, io.LimitReader(p, 64<<10))
		_ = p.Close()
		counter.throttle.Store(true)
	}
	if part == nil {
		interruptIncoming()
		writeJSON(w, 400, map[string]any{"ok": false, "error": "no file uploaded (100 MB max)"})
		return
	}
	defer part.Close()
	if name == "" {
		interruptIncoming()
		writeJSON(w, 400, map[string]any{"ok": false, "error": "bad file name"})
		return
	}
	prefixLen := counter.n.Load()
	counter.throttle.Store(false)

	// Determine the exact file size before contacting upstream:
	// CybermanServer rejects uploads without Content-Length.
	var source io.Reader = part
	var fileSize int64
	_, mediaParams, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	boundary := mediaParams["boundary"]
	derived := false
	if r.ContentLength >= 0 && !precedingParts && boundary != "" {
		suffixLen := int64(len("\r\n--" + boundary + "--\r\n"))
		if size := r.ContentLength - prefixLen - suffixLen; size >= 0 {
			fileSize, derived = size, true
		}
	}
	if derived && fileSize > serverFileCap {
		interruptIncoming()
		writeJSON(w, 413, map[string]any{"ok": false, "error": "file too large (100 MB max)"})
		return
	}
	if !derived {
		// Unknown length: spool the file part to a bounded
		// temporary file (0600, removed on every return path)
		// so its exact size is known without holding it in
		// memory. Oversized and truncated uploads are rejected
		// here, before any upstream contact.
		tmp, err := os.CreateTemp("", "cc-upload-*")
		if err != nil {
			interruptIncoming()
			writeJSON(w, 500, map[string]any{"ok": false, "error": "upload spool failed"})
			return
		}
		defer func() {
			_ = tmp.Close()
			_ = os.Remove(tmp.Name())
		}()
		n, copyErr := io.Copy(tmp, io.LimitReader(
			uploadDeadlineReader{rc: rc, r: part}, serverFileCap+1))
		_ = rc.SetReadDeadline(time.Time{}) // clear spool deadline
		var maxErr *http.MaxBytesError
		if n > serverFileCap || errors.As(copyErr, &maxErr) {
			interruptIncoming()
			writeJSON(w, 413, map[string]any{"ok": false, "error": "file too large (100 MB max)"})
			return
		}
		if copyErr != nil {
			interruptIncoming()
			if r.Context().Err() != nil {
				writeJSON(w, 200, map[string]any{"ok": false, "error": "upload canceled"})
			} else {
				writeJSON(w, 502, map[string]any{"ok": false, "error": "upload stream failed"})
			}
			return
		}
		if _, err := tmp.Seek(0, io.SeekStart); err != nil {
			interruptIncoming()
			writeJSON(w, 500, map[string]any{"ok": false, "error": "upload spool failed"})
			return
		}
		source, fileSize = tmp, n
	}

	pr, pw := io.Pipe()
	mw := multipart.NewWriter(pw)
	type writeResult struct {
		size int64
		err  error
	}
	done := make(chan writeResult, 1)
	// finished/tooLarge are set before the pipe is closed, so the
	// handler can tell "producer completed on its own" apart from
	// "producer still blocked" without racing the done send.
	var finished, tooLarge atomic.Bool
	go func() {
		fw, err := mw.CreateFormFile("file", name)
		var n int64
		if err == nil {
			// One byte past the known size detects a declared
			// length that understated the real file; the cap
			// check below still wins for oversized files.
			limit := fileSize + 1
			if limit > serverFileCap+1 {
				limit = serverFileCap + 1
			}
			n, err = io.Copy(fw, io.LimitReader(source, limit))
		}
		if err == nil && n > serverFileCap {
			err = errBodyTooLarge
		}
		if err == nil && n != fileSize {
			// Declared length/framing did not match the actual
			// file: abort rather than deliver a truncated or
			// padded upload under a wrong Content-Length.
			err = errUploadSizeMismatch
		}
		var maxErr *http.MaxBytesError
		if errors.Is(err, errBodyTooLarge) || errors.As(err, &maxErr) {
			tooLarge.Store(true)
		}
		if err == nil {
			err = mw.Close() // final boundary
		}
		finished.Store(true)
		if err != nil {
			_ = pw.CloseWithError(err)
		} else {
			_ = pw.Close()
		}
		done <- writeResult{n, err}
	}()

	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	client := apiclient.PinnedHTTPClient(60*time.Second, s.settings.Get().ServerTLSFingerprint)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/files/upload", pr)
	if err != nil {
		_ = pr.Close()
		interruptIncoming()
		<-done
		writeJSON(w, 500, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	// Exact upstream Content-Length (CybermanServer 411s
	// without one): file size plus the outgoing multipart
	// framing, measured with a dummy writer using the same
	// boundary and filename so header escaping is accounted
	// for exactly. The incoming length is never copied — its
	// framing (boundary, headers, filename) may differ.
	var framing bytes.Buffer
	dummy := multipart.NewWriter(&framing)
	_ = dummy.SetBoundary(mw.Boundary())
	_, _ = dummy.CreateFormFile("file", name)
	_ = dummy.Close()
	req.ContentLength = fileSize + int64(framing.Len())
	s.addServerAuth(req)
	resp, err := client.Do(req)
	// Snapshot client cancellation now, before interrupting the
	// incoming read: expiring the deadline / answering early can
	// itself close the client connection and cancel the context,
	// which must not reclassify an upstream response as a cancel.
	clientCanceled := r.Context().Err() != nil
	// Snapshot whether the producer had already finished when the
	// upstream exchange ended. If not, it may be blocked writing
	// the pipe or reading a stalled client: unblock both, then
	// join it. No goroutine or pipe is left behind on any path.
	producerFinished := finished.Load()
	if !producerFinished {
		_ = pr.Close()
		interruptIncoming()
	}
	wr := <-done
	_ = pr.Close()
	if wr.err != nil && producerFinished {
		// Upload aborted with incoming data possibly unread;
		// expire the read deadline so response/cleanup cannot
		// block discarding a stalled body.
		interruptIncoming()
	}

	// Error classification, root cause first. A producer that
	// itself hit the size cap is 413 even though the aborted
	// stream also failed the upstream exchange; an upstream
	// failure is never reported as oversized.
	if tooLarge.Load() {
		if resp != nil {
			_ = resp.Body.Close()
		}
		writeJSON(w, 413, map[string]any{"ok": false, "error": "file too large (100 MB max)"})
		return
	}
	if clientCanceled && err != nil {
		if resp != nil {
			_ = resp.Body.Close()
		}
		writeJSON(w, 200, map[string]any{"ok": false, "error": "upload canceled"})
		return
	}
	if err != nil {
		if producerFinished && wr.err != nil && !errors.Is(wr.err, io.ErrClosedPipe) {
			// Incoming multipart read failure aborted the stream;
			// that, not the upstream, is the root cause.
			writeJSON(w, 502, map[string]any{"ok": false, "error": "upload stream failed"})
			return
		}
		writeJSON(w, 200, map[string]any{"ok": false, "error": serverOfflineMsg})
		return
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, serverJSONCap))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		writeJSON(w, 200, map[string]any{"ok": false, "error": fmt.Sprintf("CybermanServer upload returned %d", resp.StatusCode)})
		return
	}
	if wr.err != nil || !producerFinished {
		// Upstream answered 2xx before the whole upload was
		// transmitted (early response) or the stream failed:
		// never report that as a successful upload.
		writeJSON(w, 502, map[string]any{"ok": false, "error": "upload stream failed"})
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true, "name": name, "size": wr.size})
}
