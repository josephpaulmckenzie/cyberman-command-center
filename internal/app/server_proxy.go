package app

// Authenticated browser proxy for CybermanServer dashboard/lights.
//
// Browser navigation cannot attach an Authorization header, so the
// dashboard links here instead of directly to CybermanServer. This
// handler attaches the saved serverToken server-side (never sent to
// the browser) and forwards ONLY an allowlist of CybermanServer
// paths/methods to the configured host/port, honoring the saved TLS
// fingerprint pin. It is not an open proxy: no caller-supplied host,
// scheme, or arbitrary path is ever honored, redirects are not
// followed, and only allowlisted relative redirect targets are
// rewritten back through this prefix.

import (
	"bytes"
	"cyberman-command-center/internal/apiclient"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	serverProxyPrefix = "/api/ui/server/proxy"
	serverHTMLCap     = 2 << 20
	serverProxySmall  = 64 << 10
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
	upPath := strings.TrimPrefix(r.URL.Path, serverProxyPrefix)
	target := proxyTarget(r.Method, upPath, r.URL.Query())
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
		data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, capBytes))
		if err != nil {
			writeJSON(w, http.StatusRequestEntityTooLarge, map[string]any{
				"ok": false, "error": "request body too large"})
			return
		}
		body = bytes.NewReader(data)
	}
	if strings.HasPrefix(target, "/files/") && target != "/files/" {
		timeout = 60 * time.Second
	}
	upstream := base + target
	if r.URL.Query().Get("setup") == "1" {
		upstream += "?setup=1"
	}
	req, err := http.NewRequest(r.Method, upstream, body)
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
	req.Header.Set("Accept", "text/html,application/json,*/*")
	s.addServerAuth(req)

	client := apiclient.PinnedHTTPClient(timeout,
		s.settings.Get().ServerTLSFingerprint)
	resp, err := client.Do(req)
	if err != nil {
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
			rewritten := serverProxyPrefix + u.Path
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

	ctype := resp.Header.Get("Content-Type")
	isHTML := strings.HasPrefix(strings.ToLower(ctype), "text/html")
	capBytes := int64(serverHTMLCap)
	if strings.HasPrefix(target, "/files/") && target != "/files/" {
		capBytes = serverFileCap
	}
	if resp.ContentLength > capBytes {
		writeJSON(w, http.StatusRequestEntityTooLarge, map[string]any{
			"ok": false, "error": "CybermanServer response too large to proxy"})
		return
	}
	if ctype != "" {
		w.Header().Set("Content-Type", ctype)
	}
	if cd := resp.Header.Get("Content-Disposition"); cd != "" &&
		strings.HasPrefix(target, "/files/") {
		w.Header().Set("Content-Disposition", cd)
	}
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "no-store")

	if isHTML && r.Method != http.MethodHead {
		data, err := io.ReadAll(io.LimitReader(resp.Body, capBytes+1))
		if err != nil || int64(len(data)) > capBytes {
			writeJSON(w, http.StatusBadGateway, map[string]any{"ok": false,
				"error": "CybermanServer page too large to proxy"})
			return
		}
		// Rewrite absolute same-server links/forms back through the
		// proxy so navigation stays authenticated. Data URIs and
		// external URLs do not match these prefixes.
		html := string(data)
		for _, attr := range []string{"href", "action"} {
			for _, quote := range []string{`"`, "'"} {
				html = strings.ReplaceAll(html,
					attr+"="+quote+"/",
					attr+"="+quote+serverProxyPrefix+"/")
			}
		}
		// The v5 logout/login flow is not proxied (auth is handled
		// here); neutralize those form targets if present.
		html = strings.ReplaceAll(html,
			`action="`+serverProxyPrefix+`/logout"`, `action="#"`)
		html = strings.ReplaceAll(html,
			`action="`+serverProxyPrefix+`/login"`, `action="#"`)
		w.WriteHeader(resp.StatusCode)
		_, _ = io.WriteString(w, html)
		return
	}
	w.WriteHeader(resp.StatusCode)
	if r.Method != http.MethodHead {
		_, _ = io.Copy(w, io.LimitReader(resp.Body, capBytes))
	}
}
