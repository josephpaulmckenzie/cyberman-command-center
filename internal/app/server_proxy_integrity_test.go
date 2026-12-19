package app

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type errReader struct {
	data []byte
	done bool
}

func (e *errReader) Read(p []byte) (int, error) {
	if !e.done {
		e.done = true
		return copy(p, e.data), nil
	}
	return 0, errors.New("connection reset mid-download")
}

func proxyResp(status int, ctype string, cl int64, body io.Reader) *http.Response {
	return &http.Response{
		StatusCode:    status,
		Header:        http.Header{"Content-Type": []string{ctype}},
		ContentLength: cl,
		Body:          io.NopCloser(body),
	}
}

func TestServerProxyResponseIntegrity(t *testing.T) {
	const capB = int64(16)
	cases := []struct {
		name       string
		method     string
		target     string
		resp       *http.Response
		wantCode   int
		wantBody   string
		wantDispo  bool
		wantLength string
		capB       int64
	}{
		{"normal below limit", "GET", "/api/status",
			proxyResp(200, "application/json", 7, strings.NewReader(`{"a":1}`)),
			200, `{"a":1}`, false, "7", 0},
		{"exactly at limit", "GET", "/files/a.bin",
			proxyResp(200, "application/octet-stream", capB, strings.NewReader(strings.Repeat("x", 16))),
			200, strings.Repeat("x", 16), true, "16", 0},
		{"one byte above limit known length", "GET", "/files/a.bin",
			proxyResp(200, "application/octet-stream", capB+1, strings.NewReader(strings.Repeat("x", 17))),
			413, "", false, "", 0},
		{"unknown length exceeding limit", "GET", "/files/a.bin",
			proxyResp(200, "application/octet-stream", -1, strings.NewReader(strings.Repeat("x", 100))),
			413, "", false, "", 0},
		{"missing content length ok", "GET", "/api/status",
			proxyResp(200, "application/json", -1, strings.NewReader("hello")),
			200, "hello", false, "5", 0},
		{"content length longer than body", "GET", "/files/a.bin",
			proxyResp(200, "application/octet-stream", 10, strings.NewReader("short")),
			502, "", false, "", 0},
		{"content length shorter than body", "GET", "/files/a.bin",
			proxyResp(200, "application/octet-stream", 3, strings.NewReader("longer-body")),
			502, "", false, "", 0},
		{"interrupted mid-download", "GET", "/files/a.bin",
			proxyResp(200, "application/octet-stream", -1, &errReader{data: []byte("partial")}),
			502, "", false, "", 0},
		{"empty response", "GET", "/api/status",
			proxyResp(200, "application/json", 0, strings.NewReader("")),
			200, "", false, "0", 0},
		{"valid download headers", "GET", "/files/snap-1.jpg",
			proxyResp(200, "image/jpeg", 4, strings.NewReader("jpeg")),
			200, "jpeg", true, "4", 0},
		{"html logout neutralized", "GET", "/",
			proxyResp(200, "text/html; charset=utf-8", -1,
				strings.NewReader(`<form action="/logout"></form>`)),
			200, `<form action="#"></form>`, false, "24", 64},
		{"html oversized unknown length", "GET", "/",
			proxyResp(200, "text/html", -1, strings.NewReader(strings.Repeat("h", 17))),
			413, "", false, "", 0},
		{"html interrupted", "GET", "/",
			proxyResp(200, "text/html", -1, &errReader{data: []byte("<html>part")}),
			502, "", false, "", 0},
		{"upstream error status preserved", "GET", "/api/status",
			proxyResp(500, "application/json", 14, strings.NewReader(`{"ok":false}  `)),
			500, `{"ok":false}  `, false, "14", 0},
		{"head no body length preserved", "HEAD", "/",
			proxyResp(200, "text/html", 1234, strings.NewReader("")),
			200, "", false, "1234", 4096},
		{"head oversized declared", "HEAD", "/files/a.bin",
			proxyResp(200, "application/octet-stream", capB+1, strings.NewReader("")),
			413, "", false, "", 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			req := httptest.NewRequest(tc.method, tc.target, nil)
			capUse := capB
			if tc.capB > 0 {
				capUse = tc.capB
			}
			writeServerProxyResponse(rec, req, tc.resp, tc.target, capUse, nil)
			if rec.Code != tc.wantCode {
				t.Fatalf("code=%d want %d body=%q", rec.Code, tc.wantCode, rec.Body.String())
			}
			if tc.wantCode < 400 {
				if rec.Body.String() != tc.wantBody {
					t.Fatalf("body=%q want %q", rec.Body.String(), tc.wantBody)
				}
				if got := rec.Header().Get("Content-Length"); got != tc.wantLength {
					t.Fatalf("Content-Length=%q want %q", got, tc.wantLength)
				}
				if rec.Header().Get("Content-Security-Policy") != proxyCSP ||
					rec.Header().Get("X-Content-Type-Options") != "nosniff" {
					t.Fatalf("security headers missing: %v", rec.Header())
				}
			} else {
				// Failure must never look like the successful
				// download: JSON error, no disposition, and no
				// partial upstream bytes.
				if strings.Contains(rec.Body.String(), "partial") ||
					strings.Contains(rec.Body.String(), strings.Repeat("x", 16)) {
					t.Fatalf("partial/oversized bytes leaked: %q", rec.Body.String())
				}
				if !strings.Contains(rec.Body.String(), `"ok":false`) {
					t.Fatalf("error body not JSON failure: %q", rec.Body.String())
				}
				if rec.Header().Get("Content-Disposition") != "" {
					t.Fatal("disposition set on failed response")
				}
			}
			if tc.wantDispo && !strings.Contains(
				rec.Header().Get("Content-Disposition"), "attachment") {
				t.Fatalf("missing disposition: %v", rec.Header())
			}
		})
	}
}
