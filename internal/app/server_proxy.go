package app

// Authenticated browser proxy for CybermanServer dashboard/lights,
// served ONLY from a dedicated loopback listener on its own
// ephemeral port (separate browser origin from the privileged
// Command Center dashboard — see proxy_isolation.go). Upstream HTML
// therefore never executes with the dashboard origin and cannot
// reach settings/device APIs, which are not registered here.
//
// Browser navigation cannot attach an Authorization header, so the
// dashboard links to the isolated origin instead of directly to
// CybermanServer. This handler attaches the saved serverToken
// server-side (never sent to the browser) and forwards ONLY an
// allowlist of CybermanServer paths/methods to the configured
// host/port, honoring the saved TLS fingerprint pin. It is not an
// open proxy: no caller-supplied host, scheme, or arbitrary path is
// ever honored, redirects are not followed, and only allowlisted
// relative redirect targets are passed through.

import (
	"bytes"
	"cyberman-command-center/internal/apiclient"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const (
	serverHTMLCap    = 2 << 20
	serverProxySmall = 64 << 10
	// CSP for proxied pages: current CybermanServer pages use only
	// inline CSS + data-URI icons, no scripts. Even if upstream
	// adds inline script, connect/form/img/frame are pinned to
	// this isolated origin, so it cannot call the privileged
	// dashboard origin; frame-ancestors/object/base are denied.
	proxyCSP = "default-src 'none'; script-src 'unsafe-inline'; " +
		"style-src 'unsafe-inline'; img-src 'self' data:; " +
		"connect-src 'self'; form-action 'self'; " +
		"frame-ancestors 'none'; object-src 'none'; base-uri 'none'"
)

// proxyTarget validates method+path+query against the CybermanServer
// v5 surface the browser pages actually use. Returns the upstream
// path (already escaped where needed) or "" when not allowlisted.
func proxyTarget(method, p string, q url.Values) string {
	if p == "" {
		p = "/"
	}
	// Reject traversal / injection shapes before allowlisting.
	if !strings.HasPrefix(p, "/") || strings.Contains(p, "//") ||
		strings.ContainsAny(p, "\\\x00") {
		return ""
	}
	for _, seg := range strings.Split(p, "/")[1:] {
		if seg == "." || seg == ".." {
			return ""
		}
	}
	// Query allowlist: only lights setup flag. Everything else is
	// refused rather than forwarded (no token-in-query, ever).
	queryOK := len(q) == 0 ||
		(p == "/lights/" && len(q) == 1 && q.Get("setup") == "1")
	if !queryOK {
		return ""
	}
	switch method {
	case http.MethodGet, http.MethodHead:
		switch p {
		case "/", "/index.html", "/lights/", "/files/",
			"/api/status", "/api/files", "/api/lights/status":
			return p
		}
		if strings.HasPrefix(p, "/files/") {
			name := sanitizeServerFilename(strings.TrimPrefix(p, "/files/"))
			if name != "" {
				return "/files/" + url.PathEscape(name)
			}
		}
	case http.MethodPost:
		switch p {
		case "/lights/", "/api/lights", "/files/upload":
			return p
		}
	}
	return ""
}

func (s *server) handleServerProxy(w http.ResponseWriter, r *http.Request) {
	// Encoded traversal (%2e, %2f, %5c) is refused outright; the
	// decoded path is then allowlisted segment by segment.
	if rp := strings.ToLower(r.URL.RawPath); strings.Contains(rp, "%2e") ||
		strings.Contains(rp, "%2f") || strings.Contains(rp, "%5c") ||
		strings.Contains(rp, "%00") {
		writeJSON(w, http.StatusNotFound, map[string]any{
			"ok": false, "error": "path not allowed"})
		return
	}
	target := proxyTarget(r.Method, r.URL.Path, r.URL.Query())
	if target == "" {
		writeJSON(w, http.StatusNotFound, map[string]any{
			"ok": false, "error": "path not allowed"})
		return
	}
	base, err := s.serverBase()
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]any{
			"ok": false, "error": err.Error()})
		return
	}
	// Request body caps by route; content types the v5 pages use.
	var body io.Reader
	var uploadBody *cappedReader
	timeout := 15 * time.Second
	if r.Method == http.MethodPost {
		capBytes := int64(serverProxySmall)
		ct := strings.ToLower(r.Header.Get("Content-Type"))
		switch target {
		case "/files/upload":
			capBytes = serverFileCap + (1 << 20)
			timeout = 60 * time.Second
			if !strings.HasPrefix(ct, "multipart/form-data") {
				writeJSON(w, 400, map[string]any{"ok": false,
					"error": "upload must be multipart/form-data"})
				return
			}
		case "/api/lights":
			if !strings.HasPrefix(ct, "application/json") &&
				!strings.HasPrefix(ct, "application/x-www-form-urlencoded") {
				writeJSON(w, 400, map[string]any{"ok": false,
					"error": "unsupported content type"})
				return
			}
		default: // /lights/ form
			if !strings.HasPrefix(ct, "application/x-www-form-urlencoded") &&
				!strings.HasPrefix(ct, "application/json") {
				writeJSON(w, 400, map[string]any{"ok": false,
					"error": "unsupported content type"})
				return
			}
		}
		if target == "/files/upload" {
			release, ok := s.acquireDownloadBudget(w, r, serverFileCap)
			if !ok {
				return
			}
			defer release()
			// Stream the multipart body upstream; never buffer a
			// second full copy. Declared-oversized is rejected
			// before any upstream contact; unknown-length is
			// aborted by cappedReader one byte past the cap.
			if r.ContentLength > capBytes {
				writeJSON(w, http.StatusRequestEntityTooLarge, map[string]any{
					"ok": false, "error": "request body too large"})
				return
			}
			uploadBody = newCappedReader(r.Body, capBytes)
			body = uploadBody
		} else {
			data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, capBytes))
			if err != nil {
				writeJSON(w, http.StatusRequestEntityTooLarge, map[string]any{
					"ok": false, "error": "request body too large"})
				return
			}
			body = bytes.NewReader(data)
		}
	}
	capBytes := int64(serverHTMLCap)
	if target == "/files/upload" {
		// Response is a small HTML/JSON page; the upload body
		// already holds the gate reservation above. Treating the
		// response as another 100 MiB download would double-book
		// the budget and 503 every proxy upload.
		timeout = 60 * time.Second
	} else if strings.HasPrefix(target, "/files/") && target != "/files/" {
		timeout = 60 * time.Second
		capBytes = serverFileCap
	}
	// Large-download budget before any upstream allocation;
	// small HTML/JSON responses are exempt inside the gate.
	if r.Method != http.MethodHead {
		release, ok := s.acquireDownloadBudget(w, r, capBytes)
		if !ok {
			return
		}
		defer release()
	}
	upstream := base + target
	if r.URL.Query().Get("setup") == "1" {
		upstream += "?setup=1"
	}
	req, err := http.NewRequestWithContext(r.Context(), r.Method, upstream, body)
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]any{
			"ok": false, "error": serverOfflineMsg})
		return
	}
	// Forward only safe headers; never Cookie/Origin/Referer/
	// Authorization from the browser. Auth is ours, server-side.
	if ct := r.Header.Get("Content-Type"); ct != "" && r.Method == http.MethodPost {
		req.Header.Set("Content-Type", ct)
	}
	if uploadBody != nil && r.ContentLength >= 0 {
		req.ContentLength = r.ContentLength
	}
	req.Header.Set("Accept", "text/html,application/json,*/*")
	s.addServerAuth(req)

	client := apiclient.PinnedHTTPClient(timeout,
		s.settings.Get().ServerTLSFingerprint)
	resp, err := client.Do(req)
	if err != nil {
		if uploadBody != nil && uploadBody.over {
			writeJSON(w, http.StatusRequestEntityTooLarge, map[string]any{
				"ok": false, "error": "request body too large"})
			return
		}
		msg := serverOfflineMsg
		if strings.Contains(err.Error(), "certificate fingerprint mismatch") ||
			strings.Contains(err.Error(), "server presented no certificate") {
			msg = "CybermanServer TLS fingerprint mismatch — re-pair with the fingerprint from the server update output; no HTTP fallback was attempted"
		}
		writeJSON(w, http.StatusBadGateway, map[string]any{
			"ok": false, "error": msg})
		return
	}
	defer resp.Body.Close()

	// Redirects: never follow; rewrite only allowlisted relative
	// targets back through the proxy, refuse anything else.
	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		loc := resp.Header.Get("Location")
		if u, err := url.Parse(loc); err == nil && u.Host == "" &&
			u.Scheme == "" && proxyTarget(http.MethodGet, u.Path, u.Query()) != "" {
			rewritten := u.Path
			if u.RawQuery != "" {
				rewritten += "?" + u.RawQuery
			}
			w.Header().Set("Location", rewritten)
			w.WriteHeader(resp.StatusCode)
			return
		}
		writeJSON(w, http.StatusBadGateway, map[string]any{"ok": false,
			"error": "CybermanServer sent a redirect that is not allowed through the proxy"})
		return
	}
	if resp.StatusCode == http.StatusUnauthorized ||
		resp.StatusCode == http.StatusForbidden {
		writeJSON(w, resp.StatusCode, map[string]any{"ok": false,
			"error": fmt.Sprintf("CybermanServer returned %d — token rejected; paste the current CybermanServer token in Settings and Save", resp.StatusCode)})
		return
	}

	writeServerProxyResponse(w, r, resp, target, capBytes)
}

// writeServerProxyResponse buffers the upstream body (bounded by
// capBytes+1) and verifies integrity BEFORE committing success
// headers, so an oversized, truncated, or interrupted upstream
// response is never presented as a successful complete download.
// Buffering is bounded by the existing caps (HTML 2 MiB, files
// 100 MiB matching CybermanServer's upload cap).
func writeServerProxyResponse(w http.ResponseWriter, r *http.Request,
	resp *http.Response, target string, capBytes int64) {
	if resp.ContentLength > capBytes {
		writeJSON(w, http.StatusRequestEntityTooLarge, map[string]any{
			"ok": false, "error": "CybermanServer response too large to proxy"})
		return
	}
	ctype := resp.Header.Get("Content-Type")
	isHTML := strings.HasPrefix(strings.ToLower(ctype), "text/html")
	if ctype == "" {
		ctype = "application/octet-stream"
	}

	var data []byte
	if r.Method != http.MethodHead {
		var err error
		data, err = readVerifiedBody(resp, capBytes)
		if err != nil {
			if errors.Is(err, errBodyTooLarge) {
				writeJSON(w, http.StatusRequestEntityTooLarge, map[string]any{
					"ok": false, "error": "CybermanServer response too large to proxy"})
			} else {
				writeJSON(w, http.StatusBadGateway, map[string]any{
					"ok": false, "error": "CybermanServer response was incomplete; download not delivered"})
			}
			return
		}
	}

	w.Header().Set("Content-Type", ctype)
	if strings.HasPrefix(target, "/files/") && target != "/files/" {
		// Rebuild disposition from the sanitized name; never
		// forward an upstream header verbatim (injection).
		name := sanitizeServerFilename(strings.TrimPrefix(target, "/files/"))
		w.Header().Set("Content-Disposition",
			fmt.Sprintf("attachment; filename*=UTF-8''%s", url.PathEscape(name)))
	}
	// Upstream Set-Cookie is deliberately never forwarded: no
	// cookie crosses into (or out of) the isolated origin.
	w.Header().Set("Content-Security-Policy", proxyCSP)
	w.Header().Set("X-Frame-Options", "DENY")
	w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
	w.Header().Set("Cross-Origin-Opener-Policy", "same-origin")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "no-store")

	if isHTML && r.Method != http.MethodHead {
		// Absolute same-server links/forms already resolve on
		// this isolated origin, so they stay authenticated with
		// no rewriting. The v5 login/logout flow is not proxied
		// (auth is handled server-side); neutralize those form
		// targets if present. CSP form-action 'self' additionally
		// blocks any form aimed at the privileged origin.
		html := string(data)
		for _, q := range []string{`"`, "'"} {
			html = strings.ReplaceAll(html, "action="+q+"/logout"+q, "action="+q+"#"+q)
			html = strings.ReplaceAll(html, "action="+q+"/login"+q, "action="+q+"#"+q)
		}
		w.Header().Set("Content-Length", strconv.Itoa(len(html)))
		w.WriteHeader(resp.StatusCode)
		_, _ = io.WriteString(w, html)
		return
	}
	if r.Method == http.MethodHead {
		if resp.ContentLength >= 0 {
			w.Header().Set("Content-Length",
				strconv.FormatInt(resp.ContentLength, 10))
		}
		w.WriteHeader(resp.StatusCode)
		return
	}
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	w.WriteHeader(resp.StatusCode)
	_, _ = w.Write(data)
}
