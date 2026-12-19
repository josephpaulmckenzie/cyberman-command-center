package apiclient

import (
	"net/url"
	"testing"
)

func TestBaseURLHostForms(t *testing.T) {
	cases := []struct {
		scheme, host string
		port         int
		want         string
	}{
		{"http", "192.168.254.82", 8000, "http://192.168.254.82:8000"},
		{"https", "192.168.254.82", 8000, "https://192.168.254.82:8000"},
		{"http", "cyberman.local", 8770, "http://cyberman.local:8770"},
		{"https", "fe80::1", 8000, "https://[fe80::1]:8000"},
		{"https", "[fe80::1]", 8000, "https://[fe80::1]:8000"},
		{"http", "::1", 8771, "http://[::1]:8771"},
		{"http", "[::1]", 8771, "http://[::1]:8771"},
		{"https", " 2001:db8::5 ", 443, "https://[2001:db8::5]:443"},
	}
	for _, tc := range cases {
		got := BaseURL(tc.scheme, tc.host, tc.port)
		if got != tc.want {
			t.Errorf("BaseURL(%q,%q,%d) = %q, want %q", tc.scheme, tc.host, tc.port, got, tc.want)
		}
		u, err := url.Parse(got)
		if err != nil {
			t.Errorf("url.Parse(%q): %v", got, err)
			continue
		}
		if u.Scheme != tc.scheme || u.Port() == "" || u.Hostname() == "" {
			t.Errorf("parsed %q = %+v, want scheme/host/port set", got, u)
		}
	}
	// Client construction uses the same helper (no double brackets).
	if c := NewPinned("[::1]", 8770, "tok", ""); c.base != "http://[::1]:8770" {
		t.Errorf("client base = %q", c.base)
	}
}
