package app

// Full integration tests for proxy origin isolation: real HTTP
// servers for BOTH muxes (privileged dashboard + isolated proxy
// listener) in front of the fake CybermanServer v5 TLS upstream.

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func isolationServers(t *testing.T) (ui, proxy string, s *server) {
	t.Helper()
	up, _, _ := fakeV5(t)
	s = v5Server(t, up, "v5-secret-token", "")
	origin, err := s.startProxyListener()
	if err != nil {
		t.Fatalf("startProxyListener: %v", err)
	}
	uiSrv := httptest.NewServer(s.uiMux())
	t.Cleanup(uiSrv.Close)
	if origin == uiSrv.URL {
		t.Fatal("proxy origin must differ from dashboard origin")
	}
	return uiSrv.URL, origin, s
}

func doReq(t *testing.T, method, url, body string, hdr map[string]string) (int, http.Header, string) {
	t.Helper()
	var rd io.Reader
	if body != "" {
		rd = strings.NewReader(body)
	}
	req, err := http.NewRequest(method, url, rd)
	if err != nil {
		t.Fatal(err)
	}
	for k, v := range hdr {
		if k == "Host" {
			req.Host = v
		} else {
			req.Header.Set(k, v)
		}
	}
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, url, err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, resp.Header, string(data)
}

var navCross = map[string]string{
	"Sec-Fetch-Site": "cross-site", "Sec-Fetch-Mode": "navigate",
	"Sec-Fetch-Dest": "document",
}

func TestProxyOriginIsolationIntegration(t *testing.T) {
	ui, proxy, _ := isolationServers(t)

	// Cross-site top-level navigation to dashboard + lights works
	// on the isolated origin, with CSP/frame denial, no token,
	// no cookies set.
	for _, path := range []string{"/", "/lights/", "/files/"} {
		code, hdr, body := doReq(t, "GET", proxy+path, "", navCross)
		if code != 200 {
			t.Fatalf("navigate %s = %d %q", path, code, body)
		}
		csp := hdr.Get("Content-Security-Policy")
		for _, want := range []string{"frame-ancestors 'none'",
			"object-src 'none'", "base-uri 'none'",
			"form-action 'self'", "connect-src 'self'"} {
			if !strings.Contains(csp, want) {
				t.Fatalf("CSP missing %q: %q", want, csp)
			}
		}
		if hdr.Get("X-Frame-Options") != "DENY" ||
			hdr.Get("Set-Cookie") != "" ||
			strings.Contains(body, "v5-secret-token") {
			t.Fatalf("isolation headers/token leak on %s: %v", path, hdr)
		}
	}
	// HEAD navigation.
	if code, _, _ := doReq(t, "HEAD", proxy+"/", "", navCross); code != 200 {
		t.Fatalf("HEAD navigate = %d", code)
	}
	// Same-site (privileged dashboard origin) navigation also works:
	// that is how the Open dashboard link arrives.
	sameSite := map[string]string{"Sec-Fetch-Site": "same-site",
		"Sec-Fetch-Mode": "navigate", "Sec-Fetch-Dest": "document"}
	if code, _, _ := doReq(t, "GET", proxy+"/lights/", "", sameSite); code != 200 {
		t.Fatalf("same-site navigate = %d", code)
	}

	// Blocked on isolated origin: cross-site fetch/iframe/POST,
	// foreign Origin, wrong Host, privileged API paths (not
	// registered here at all), settings read/write attempts.
	blocked := []struct {
		method, url, body string
		hdr               map[string]string
		want              int
	}{
		{"GET", proxy + "/", "", map[string]string{
			"Sec-Fetch-Site": "cross-site", "Sec-Fetch-Mode": "cors",
			"Sec-Fetch-Dest": "empty"}, 403},
		{"GET", proxy + "/", "", map[string]string{
			"Sec-Fetch-Site": "cross-site", "Sec-Fetch-Mode": "navigate",
			"Sec-Fetch-Dest": "iframe"}, 403},
		{"POST", proxy + "/lights/", "action=on", map[string]string{
			"Sec-Fetch-Site": "cross-site", "Sec-Fetch-Mode": "navigate",
			"Sec-Fetch-Dest": "document",
			"Content-Type":   "application/x-www-form-urlencoded"}, 403},
		{"POST", proxy + "/lights/", "action=on", map[string]string{
			"Origin":       ui,
			"Content-Type": "application/x-www-form-urlencoded"}, 403},
		{"GET", proxy + "/", "", map[string]string{
			"Host": "attacker.example"}, 403},
		{"GET", proxy + "/api/ui/status", "", nil, 404},
		{"POST", proxy + "/api/ui/settings", "{}", map[string]string{
			"Content-Type": "application/json"}, 404},
		{"POST", proxy + "/api/ui/phone/action", "{}", map[string]string{
			"Content-Type": "application/json"}, 404},
		{"GET", proxy + "/api/ui/mac/clipboard", "", nil, 404},
		{"GET", proxy + "/api/ui/maccamera/frame", "", nil, 404},
	}
	for _, tc := range blocked {
		code, _, body := doReq(t, tc.method, tc.url, tc.body, tc.hdr)
		if code != tc.want {
			t.Fatalf("%s %s = %d want %d (%q)", tc.method, tc.url, code, tc.want, body)
		}
		if strings.Contains(body, "v5-secret-token") {
			t.Fatal("token leaked in error body")
		}
	}

	// Same-origin form POST + API reads + download still work.
	sameOrigin := map[string]string{"Sec-Fetch-Site": "same-origin",
		"Origin": proxy, "Content-Type": "application/x-www-form-urlencoded"}
	if code, _, body := doReq(t, "POST", proxy+"/lights/", "action=on", sameOrigin); code != 200 ||
		!strings.Contains(body, "lights updated") {
		t.Fatalf("same-origin lights POST = %d %q", code, body)
	}
	if code, _, body := doReq(t, "GET", proxy+"/api/status", "", nil); code != 200 ||
		!strings.Contains(body, `"version"`) {
		t.Fatalf("proxy api status = %d %q", code, body)
	}
	code, hdr, body := doReq(t, "GET", proxy+"/files/snap-1.jpg", "", navCross)
	if code != 200 || body != "jpeg" ||
		!strings.Contains(hdr.Get("Content-Disposition"), "snap-1.jpg") {
		t.Fatalf("download = %d %q %v", code, body, hdr)
	}

	// Allowlist through the real mux: unknown/traversal/encoded/
	// lookalike/query-token/arbitrary-URL shapes refused.
	for _, path := range []string{
		"/admin", "/login", "/api/ui/server/proxy/", "/proxyevil/",
		"/files/%2e%2e/api/status", "/files/%2e%2e%2fapi/status",
		"/%2e%2e/api/ui/settings", "/api/status?token=x",
		"/lights/?setup=1&x=2", "//evil.example/x",
	} {
		code, _, body := doReq(t, "GET", proxy+path, "", navCross)
		if code != 404 && code != 403 {
			t.Fatalf("allowlist GET %s = %d %q", path, code, body)
		}
	}
	if code, _, _ := doReq(t, "GET", proxy+"/lights/?setup=1", "", navCross); code != 200 {
		t.Fatalf("lights setup = %d", code)
	}

	// Privileged origin: proxy path no longer exists there, and
	// cross-site navigation to it is blocked outright.
	if code, _, _ := doReq(t, "GET", ui+"/api/ui/server/proxy/", "", navCross); code != 403 {
		t.Fatalf("privileged proxy navigate = %d, want 403", code)
	}
	if code, _, body := doReq(t, "GET", ui+"/api/ui/server/proxy/", "", nil); code == 200 &&
		strings.Contains(body, `<a href="/lights/">Lights</a>`) {
		t.Fatal("proxied HTML still served from privileged origin")
	}
	// Status advertises the isolated origin for the dashboard links.
	code, _, body = doReq(t, "GET", ui+"/api/ui/status", "", nil)
	if code != 200 || !strings.Contains(body, `"serverProxyOrigin":"`+proxy+`"`) {
		t.Fatalf("status proxy origin = %d %q", code, body)
	}
	if strings.Contains(body, "v5-secret-token") {
		t.Fatal("status leaked token")
	}
}

func TestProxyIsolationAuthNegatives(t *testing.T) {
	up, seen, mu := fakeV5(t)

	// Wrong token through isolated origin: 401, token-free error.
	s := v5Server(t, up, "wrong-token-value", "")
	origin, err := s.startProxyListener()
	if err != nil {
		t.Fatal(err)
	}
	code, _, body := doReq(t, "GET", origin+"/", "", navCross)
	if code != 401 || strings.Contains(body, "wrong-token-value") {
		t.Fatalf("wrong token = %d %q", code, body)
	}
	// Wrong fingerprint: fails closed, upstream never contacted.
	mu.Lock()
	before := len(*seen)
	mu.Unlock()
	s = v5Server(t, up, "v5-secret-token", strings.Repeat("00", 32))
	origin, err = s.startProxyListener()
	if err != nil {
		t.Fatal(err)
	}
	code, _, body = doReq(t, "GET", origin+"/", "", navCross)
	if code != 502 || !strings.Contains(body, "fingerprint mismatch") ||
		strings.Contains(body, "v5-secret-token") {
		t.Fatalf("wrong pin = %d %q", code, body)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(*seen) != before {
		t.Fatal("upstream contacted despite pin mismatch (HTTP fallback?)")
	}
}

// Regression: the proxy pages' own form POSTs (CybermanFiles
// upload, lights) arrived as "cross-origin request blocked".
// Referrer-Policy: no-referrer makes browsers send Origin: null
// on navigational form POSTs (Fetch standard), so the guard
// refused its own page. Pages now carry same-origin policy, and
// Origin: null is accepted only when Fetch Metadata confirms
// same-origin.
func TestProxyFormPostOriginNull(t *testing.T) {
	ui, proxy, _ := isolationServers(t)

	// Served pages must not reintroduce no-referrer.
	for _, path := range []string{"/", "/files/", "/lights/"} {
		code, hdr, body := doReq(t, "GET", proxy+path, "", navCross)
		if code != 200 || hdr.Get("Referrer-Policy") != "same-origin" {
			t.Fatalf("GET %s = %d Referrer-Policy %q (%q)",
				path, code, hdr.Get("Referrer-Policy"), body)
		}
	}

	upload := "--b\r\nContent-Disposition: form-data; name=\"file\"; " +
		"filename=\"x.txt\"\r\nContent-Type: text/plain\r\n\r\nhi\r\n--b--\r\n"
	formNav := func(site string) map[string]string {
		return map[string]string{
			"Origin": "null", "Sec-Fetch-Site": site,
			"Sec-Fetch-Mode": "navigate", "Sec-Fetch-Dest": "document",
			"Content-Type": "multipart/form-data; boundary=b",
		}
	}
	// Exact Safari shape from the bug report: same-origin form
	// POST to /files/upload with Origin: null must pass.
	if code, _, body := doReq(t, "POST", proxy+"/files/upload",
		upload, formNav("same-origin")); code != 200 ||
		!strings.Contains(body, `"ok":true`) {
		t.Fatalf("same-origin Origin:null upload = %d %q", code, body)
	}
	// Lights form, same shape.
	lights := formNav("same-origin")
	lights["Content-Type"] = "application/x-www-form-urlencoded"
	if code, _, body := doReq(t, "POST", proxy+"/lights/",
		"action=on", lights); code != 200 ||
		!strings.Contains(body, "lights updated") {
		t.Fatalf("same-origin Origin:null lights = %d %q", code, body)
	}
	// Real same-origin Origin (post-policy-fix browser) passes.
	real := formNav("same-origin")
	real["Origin"] = proxy
	if code, _, body := doReq(t, "POST", proxy+"/files/upload",
		upload, real); code != 200 {
		t.Fatalf("same-origin real-Origin upload = %d %q", code, body)
	}

	// Origin: null is not blanket trust: cross-site, same-site
	// (privileged dashboard origin), and missing Fetch Metadata
	// all stay blocked, as does a foreign Origin even when Fetch
	// Metadata claims same-origin.
	for name, hdr := range map[string]map[string]string{
		"null cross-site":  formNav("cross-site"),
		"null same-site":   formNav("same-site"),
		"null no metadata": {"Origin": "null", "Content-Type": "multipart/form-data; boundary=b"},
		"foreign same-origin": func() map[string]string {
			h := formNav("same-origin")
			h["Origin"] = "http://attacker.example"
			return h
		}(),
		"dashboard origin": func() map[string]string {
			h := formNav("same-site")
			h["Origin"] = ui
			return h
		}(),
	} {
		if code, _, body := doReq(t, "POST", proxy+"/files/upload",
			upload, hdr); code != 403 {
			t.Fatalf("%s upload = %d, want 403 (%q)", name, code, body)
		}
	}

	// Privileged dashboard guard unchanged: Origin: null there is
	// still refused even with same-origin Fetch Metadata.
	code, _, body := doReq(t, "POST", ui+"/api/ui/settings", "{}", map[string]string{
		"Origin": "null", "Sec-Fetch-Site": "same-origin",
		"Content-Type": "application/json"})
	if code != 403 || !strings.Contains(body, "cross-origin") {
		t.Fatalf("privileged Origin:null = %d %q, want 403 cross-origin", code, body)
	}
}
