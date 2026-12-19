package app

// Shared download integrity + resource bounding for every path
// that buffers an upstream body before delivering it: the isolated
// CybermanServer browser proxy (server_proxy.go), the direct
// dashboard download (cybermanserver.go), and alert proxying
// (alerts.go). One helper, one gate, equivalent guarantees.

import (
	"context"
	"errors"
	"io"
	"net/http"
	"sync"
	"sync/atomic"
	"time"
)

// Integrity error classification; handlers map these to their own
// status codes/messages.
var (
	errBodyTooLarge   = errors.New("upstream response too large")
	errBodyIncomplete = errors.New("upstream response incomplete")
)

// readVerifiedBody reads resp.Body bounded by capBytes+1 and
// verifies integrity before returning any data: declared length
// over cap, actual length over cap (unknown-length), read errors
// (interrupted / unexpected EOF), and length mismatch against a
// declared Content-Length are all failures. Callers must not have
// committed success headers yet. HEAD responses are the caller's
// concern (no body to verify).
func readVerifiedBody(resp *http.Response, capBytes int64) ([]byte, error) {
	if resp.ContentLength > capBytes {
		return nil, errBodyTooLarge
	}
	// Preallocate the full cap for gated (large) downloads so
	// append growth never transiently holds old+new buffers and
	// peak allocation stays within the gate reservation. Small
	// exempt caps preallocate only what was declared.
	hint := capBytes
	if resp.ContentLength >= 0 {
		hint = resp.ContentLength // exact; appends never regrow
	} else if capBytes <= downloadGateThreshold {
		hint = capBytes
	}
	data := make([]byte, 0, hint)
	buf := make([]byte, 32<<10)
	remaining := capBytes + 1
	for remaining > 0 {
		chunk := buf
		if int64(len(chunk)) > remaining {
			chunk = chunk[:remaining]
		}
		n, err := resp.Body.Read(chunk)
		if n > 0 {
			data = append(data, chunk[:n]...)
			remaining -= int64(n)
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, errBodyIncomplete
		}
	}
	if int64(len(data)) > capBytes {
		return nil, errBodyTooLarge
	}
	if resp.ContentLength >= 0 && int64(len(data)) != resp.ContentLength {
		return nil, errBodyIncomplete
	}
	return data, nil
}

// cappedReader streams at most limit bytes; one byte beyond the
// limit fails the read with errBodyTooLarge instead of silently
// truncating, so a streamed upload that exceeds its cap aborts
// the upstream request rather than delivering a partial file as
// complete. It never buffers more than the caller's read buffer.
//
// Read runs on the HTTP transport's write goroutine while the
// handler inspects over/done after client.Do returns — and Do can
// return on an early upstream response while that goroutine is
// still reading — so over/done/total are atomics. left is only
// touched by the reading goroutine.
type cappedReader struct {
	r     io.Reader
	left  int64 // bytes still allowed, including the +1 probe
	total atomic.Int64
	over  atomic.Bool
	done  atomic.Bool // underlying reader reached EOF
}

func newCappedReader(r io.Reader, limit int64) *cappedReader {
	return &cappedReader{r: r, left: limit + 1}
}

func (c *cappedReader) Read(p []byte) (int, error) {
	if c.over.Load() {
		return 0, errBodyTooLarge
	}
	if int64(len(p)) > c.left {
		p = p[:c.left]
	}
	n, err := c.r.Read(p)
	c.total.Add(int64(n))
	c.left -= int64(n)
	if c.left <= 0 {
		// Consumed limit+1 bytes: definitively oversized.
		c.over.Store(true)
		return n, errBodyTooLarge
	}
	if err == io.EOF {
		c.done.Store(true)
	}
	return n, err
}

// --- Concurrent large-download memory budget ---
//
// Buffering is what makes integrity-before-headers possible, but
// a 100 MiB file cap times unbounded concurrency is a memory
// exhaustion vector. Strategy: a shared byte-weighted gate.
// Every buffered download whose cap exceeds downloadGateThreshold
// must acquire capBytes worth of budget before the upstream
// request is made; the total budget is downloadGateBudget, so
// worst-case buffered download memory is bounded regardless of
// request count. Small responses (HTML/JSON, cap <= threshold)
// never consume budget. Acquisition is context-aware and
// time-bounded: a request that cannot get budget promptly gets a
// retryable 503 instead of queueing unboundedly, and a canceled
// request rolls back any partial acquisition (no leaked slots).
//
// Budget math: 128 MiB total. One 100 MiB file download leaves
// 28 MiB — room for one 25 MiB alert clip OR up to two 10 MiB
// thumbnails, not all three (100+25+10=135 > 128). A second
// concurrent 100 MiB download waits briefly, then 503s with
// Retry-After. Uploads stream (io.Pipe / direct body forwarding)
// with only small fixed buffers, yet still reserve their full
// 100 MiB cap, so their actual peak is far below the reservation
// and the budget remains a conservative bound on gated buffering.
// Disk spooling was rejected: temp-file lifecycle, cleanup, and
// disk-fill risks on the user's Mac outweigh the benefit at this
// scale; the memory bound is explicit instead. (Ungated small
// HTML/JSON buffers are capped at <=2 MiB each by their handlers.)
const (
	downloadGateBudget    = 128 << 20
	downloadGateThreshold = 2 << 20 // HTML/JSON caps stay exempt
	downloadGateUnit      = 1 << 20
	downloadGateWait      = 5 * time.Second
)

type downloadGate struct {
	tokens chan struct{} // one token per MiB of budget
	wait   time.Duration
}

func newDownloadGate(budget int64, wait time.Duration) *downloadGate {
	n := int(budget / downloadGateUnit)
	if n < 1 {
		n = 1
	}
	g := &downloadGate{tokens: make(chan struct{}, n), wait: wait}
	for i := 0; i < n; i++ {
		g.tokens <- struct{}{}
	}
	return g
}

// acquire reserves ceil(capBytes/MiB) budget. Caps at or below the
// threshold are exempt (no-op release, always ok). Returns
// ok=false when budget could not be obtained within the wait
// bound or the context was canceled; partial acquisitions are
// always rolled back.
func (g *downloadGate) acquire(ctx context.Context, capBytes int64) (release func(), ok bool) {
	if capBytes <= downloadGateThreshold {
		return func() {}, true
	}
	need := int((capBytes + downloadGateUnit - 1) / downloadGateUnit)
	if need > cap(g.tokens) {
		need = cap(g.tokens)
	}
	deadline := time.NewTimer(g.wait)
	defer deadline.Stop()
	got := 0
	rollback := func() {
		for ; got > 0; got-- {
			g.tokens <- struct{}{}
		}
	}
	for got < need {
		select {
		case <-g.tokens:
			got++
		case <-ctx.Done():
			rollback()
			return nil, false
		case <-deadline.C:
			rollback()
			return nil, false
		}
	}
	var once sync.Once
	return func() {
		once.Do(func() {
			for i := 0; i < need; i++ {
				g.tokens <- struct{}{}
			}
		})
	}, true
}

// inUse reports currently reserved MiB (tests/diagnostics).
func (g *downloadGate) inUse() int { return cap(g.tokens) - len(g.tokens) }

// downloadGateFor lazily creates the server's shared gate so
// zero-value server structs (tests) work unchanged.
func (s *server) downloadGateFor() *downloadGate {
	s.downloadGateOnce.Do(func() {
		if s.downloadGate == nil {
			s.downloadGate = newDownloadGate(downloadGateBudget, downloadGateWait)
		}
	})
	return s.downloadGate
}

// acquireDownloadBudget is the handler entry point: on failure it
// writes the retryable 503 and returns ok=false.
func (s *server) acquireDownloadBudget(w http.ResponseWriter, r *http.Request, capBytes int64) (func(), bool) {
	release, ok := s.downloadGateFor().acquire(r.Context(), capBytes)
	if !ok {
		w.Header().Set("Retry-After", "5")
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{
			"ok": false, "error": "too many large downloads in progress; retry shortly"})
		return nil, false
	}
	return release, true
}
