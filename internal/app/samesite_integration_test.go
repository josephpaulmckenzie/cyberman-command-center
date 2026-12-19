package app

// Integration: a page on a second loopback port (same-site,
// cross-origin — e.g. the isolated proxy origin or any hostile
// local page) cannot read status or invoke settings/device APIs
// through the actual privileged dashboard mux, while same-origin
// dashboard requests and non-browser local diagnostics still work.

import (
	"net/http"
	"strings"
	"testing"
)

func TestPrivilegedDashboardSameSiteIntegration(t *testing.T) {
	ui, proxy, _ := isolationServers(t)
	evil := map[string]string{
		"Sec-Fetch-Site": "same-site", "Sec-Fetch-Mode": "cors",
		"Sec-Fetch-Dest": "empty", "Origin": proxy,
	}
	for _, tc := range []struct{ method, path, body string }{
		{"GET", "/api/ui/status", ""},
		{"POST", "/api/ui/settings", `{}`},
		{"POST", "/api/ui/phone/action", `{}`},
		{"POST", "/api/ui/maccamera/arm", `{"arm":true}`},
		{"GET", "/api/ui/clips", ""},
	} {
		code, _, body := doReq(t, tc.method, ui+tc.path, tc.body, evil)
		if code != http.StatusForbidden {
			t.Fatalf("same-site %s %s = %d %q, want 403", tc.method, tc.path, code, body)
		}
	}
	// Same-site without Origin (simple GET) also blocked.
	code, _, _ := doReq(t, "GET", ui+"/api/ui/status", "",
		map[string]string{"Sec-Fetch-Site": "same-site"})
	if code != http.StatusForbidden {
		t.Fatalf("same-site no-origin status = %d, want 403", code)
	}
	// Same-origin dashboard fetch works.
	code, _, body := doReq(t, "GET", ui+"/api/ui/status", "", map[string]string{
		"Sec-Fetch-Site": "same-origin", "Origin": ui,
	})
	if code != 200 || !strings.Contains(body, "serverProxyOrigin") {
		t.Fatalf("same-origin status = %d %q", code, body)
	}
	// Non-browser local diagnostic (curl: no metadata, no Origin).
	code, _, _ = doReq(t, "GET", ui+"/api/ui/status", "", nil)
	if code != 200 {
		t.Fatalf("curl-style status = %d, want 200", code)
	}
	// Direct navigation to the dashboard itself works.
	code, _, body = doReq(t, "GET", ui+"/", "", map[string]string{
		"Sec-Fetch-Site": "none", "Sec-Fetch-Mode": "navigate",
		"Sec-Fetch-Dest": "document",
	})
	if code != 200 || !strings.Contains(body, "CYBERMAN") {
		t.Fatalf("direct navigation = %d", code)
	}
	// Foreign Host through the real mux still blocked.
	code, _, _ = doReq(t, "GET", ui+"/api/ui/status", "",
		map[string]string{"Host": "attacker.example"})
	if code != http.StatusForbidden {
		t.Fatalf("foreign host = %d, want 403", code)
	}
}
