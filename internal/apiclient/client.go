// Package apiclient is the small JSON HTTP client for the
// CybermanWatch phone API and CybermanMac agent.
package apiclient

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// Client talks to one LAN agent (phone API or CybermanMac agent),
// Bearer-token auth, short timeouts, honest errors.
type Client struct {
	base  string
	token string
	hc    *http.Client
}

// noRedirects: a redirect could bounce a bearer-token request to
// a different host; LAN agents never legitimately redirect.
func noRedirects(_ *http.Request, _ []*http.Request) error {
	return http.ErrUseLastResponse
}

func httpClient(timeout time.Duration) *http.Client {
	return &http.Client{Timeout: timeout, CheckRedirect: noRedirects}
}

// pinnedTransport returns a transport that accepts exactly the
// given SHA-256 certificate fingerprint (hex, colons ok).
func pinnedTransport(fingerprint string) *http.Transport {
	want := strings.ToLower(strings.NewReplacer(":", "", " ", "").Replace(fingerprint))
	return &http.Transport{
		TLSClientConfig: &tls.Config{
			MinVersion:         tls.VersionTLS12,
			InsecureSkipVerify: true, // replaced by the pin check below
			VerifyPeerCertificate: func(rawCerts [][]byte, _ [][]*x509.Certificate) error {
				if len(rawCerts) == 0 {
					return fmt.Errorf("server presented no certificate")
				}
				sum := sha256.Sum256(rawCerts[0])
				if got := hex.EncodeToString(sum[:]); got != want {
					return fmt.Errorf("certificate fingerprint mismatch")
				}
				return nil
			},
		},
	}
}

func hostPort(host string, port int) string {
	host = strings.TrimSpace(host)
	// Accept bracketed IPv6 ("[::1]") as settings may store it;
	// JoinHostPort re-adds brackets exactly once. Only strip a
	// matched pair so malformed hosts are not silently repaired.
	if strings.HasPrefix(host, "[") && strings.HasSuffix(host, "]") {
		host = host[1 : len(host)-1]
	}
	return net.JoinHostPort(host, strconv.Itoa(port))
}

// BaseURL is the shared scheme://host:port constructor for every
// LAN peer (phone, Mac agent, CybermanServer). It handles IPv4,
// DNS names, and bracketed or unbracketed IPv6 without
// double-bracketing. Callers validate scheme/host beforehand.
func BaseURL(scheme, host string, port int) string {
	return scheme + "://" + hostPort(host, port)
}

func New(host string, port int, token string) *Client {
	return &Client{
		base:  BaseURL("http", host, port),
		token: token,
		hc:    httpClient(25 * time.Second), // photo/lights can take seconds
	}
}

// NewPinned is New over HTTPS with certificate pinning. When a
// fingerprint is configured there is NO plaintext fallback: a
// wrong/absent cert fails the request.
func NewPinned(host string, port int, token, fingerprint string) *Client {
	return NewPinnedTimeout(host, port, token, fingerprint, 25*time.Second)
}

// NewPinnedTimeout is NewPinned with a caller-chosen HTTP timeout.
// A configured fingerprint always means HTTPS + pin check; a TLS
// failure is returned as an error, never retried over HTTP.
func NewPinnedTimeout(host string, port int, token, fingerprint string, timeout time.Duration) *Client {
	c := &Client{base: BaseURL("http", host, port), token: token, hc: httpClient(timeout)}
	if strings.TrimSpace(fingerprint) != "" {
		c.base = BaseURL("https", host, port)
		c.hc.Transport = pinnedTransport(fingerprint)
	}
	return c
}

// PinnedHTTPClient returns an http.Client with the given timeout,
// no redirect following, and — when fingerprint is non-empty —
// TLS transport pinned to that SHA-256 certificate fingerprint.
// Callers must use an https:// URL when a fingerprint is set;
// there is no plaintext fallback.
func PinnedHTTPClient(timeout time.Duration, fingerprint string) *http.Client {
	c := httpClient(timeout)
	if strings.TrimSpace(fingerprint) != "" {
		c.Transport = pinnedTransport(fingerprint)
	}
	return c
}

// TransportSecurity names the wire security a fingerprint setting
// implies, for diagnostics: configured = pinned HTTPS, empty =
// legacy plain HTTP (peer offers no TLS yet).
func TransportSecurity(fingerprint string) string {
	if strings.TrimSpace(fingerprint) != "" {
		return "https-pinned"
	}
	return "http-legacy"
}

// NewBase builds a client for an already-formed base URL. When a
// fingerprint is given the base MUST be https:// and the cert is
// pinned; production phone/agent paths should prefer
// NewPinnedTimeout so scheme and pin cannot drift apart.
func NewBase(base, token string, timeout time.Duration, fingerprint string) *Client {
	return &Client{base: strings.TrimSuffix(base, "/"), token: token, hc: PinnedHTTPClient(timeout, fingerprint)}
}

func (c *Client) Do(method, path string, body any) (map[string]any, error) {
	return c.DoContext(context.Background(), method, path, body)
}

// DoContext is Do with caller cancellation/deadline propagation
// (dashboard status collection bounds every peer by one deadline).
func (c *Client) DoContext(ctx context.Context, method, path string, body any) (map[string]any, error) {
	if !strings.HasPrefix(path, "/") || strings.Contains(path, "://") {
		return nil, fmt.Errorf("invalid API path")
	}
	var rdr io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, fmt.Errorf("encode request JSON: %w", err)
		}
		rdr = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, rdr)
	if err != nil {
		return nil, err
	}
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.hc.Do(req)
	if err != nil {
		return nil, fmt.Errorf("unreachable: %w", err)
	}
	defer resp.Body.Close()
	const maxResponseBytes = 8 << 20
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes+1))
	if err != nil {
		return nil, fmt.Errorf("read API response: %w", err)
	}
	if len(data) > maxResponseBytes {
		return nil, fmt.Errorf("API response exceeds %d-byte limit", maxResponseBytes)
	}

	var out map[string]any
	decodeErr := json.Unmarshal(data, &out)
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return out, fmt.Errorf("unauthorized (check token)")
	}
	if resp.StatusCode >= 300 {
		msg := ""
		if decodeErr == nil && out != nil {
			msg, _ = out["error"].(string)
		}
		if msg == "" {
			msg = resp.Status
		}
		return out, fmt.Errorf("%s", msg)
	}
	if decodeErr != nil {
		return nil, fmt.Errorf("invalid JSON API response: %w", decodeErr)
	}
	if out == nil {
		return nil, fmt.Errorf("invalid JSON API response: expected an object")
	}
	return out, nil
}

func (c *Client) Get(path string) (map[string]any, error) { return c.Do("GET", path, nil) }
func (c *Client) GetContext(ctx context.Context, path string) (map[string]any, error) {
	return c.DoContext(ctx, "GET", path, nil)
}
func (c *Client) Post(path string, body any) (map[string]any, error) {
	return c.Do("POST", path, body)
}

// statusSnapshot is the UI-facing aggregate; every Section degrades
// gracefully to connected=false with a plain-language reason.
type Section struct {
	Connected bool           `json:"connected"`
	Reason    string         `json:"reason,omitempty"`
	Data      map[string]any `json:"data,omitempty"`
}

func FetchSection(c *Client, path string) Section {
	return FetchSectionContext(context.Background(), c, path)
}

func FetchSectionContext(ctx context.Context, c *Client, path string) Section {
	data, err := c.GetContext(ctx, path)
	if err != nil {
		return Section{Connected: false, Reason: FriendlyErr(err)}
	}
	return Section{Connected: true, Data: data}
}

// ClassifyTransport distinguishes the four TLS states for
// diagnostics: legacy HTTP (no fingerprint configured), pinned
// HTTPS (configured and working), configured-but-unavailable, and
// fingerprint mismatch. A configured fingerprint never downgrades.
func ClassifyTransport(fingerprint string, err error) string {
	if strings.TrimSpace(fingerprint) == "" {
		return "http-legacy"
	}
	if err == nil {
		return "https-pinned"
	}
	if strings.Contains(err.Error(), "certificate fingerprint mismatch") ||
		strings.Contains(err.Error(), "server presented no certificate") {
		return "https-pin-mismatch"
	}
	return "https-configured-unavailable"
}

func FriendlyErr(err error) string {
	s := err.Error()
	switch {
	case strings.Contains(s, "certificate fingerprint mismatch"),
		strings.Contains(s, "server presented no certificate"):
		return "TLS fingerprint mismatch — certificate does not match the saved fingerprint; re-pair it in Settings (no HTTP fallback was attempted)"
	case strings.Contains(s, "connection refused"):
		return "not running / wrong port"
	case strings.Contains(s, "no such host"), strings.Contains(s, "i/o timeout"), strings.Contains(s, "deadline"):
		return "unreachable (check IP / same Wi-Fi)"
	case strings.Contains(s, "unauthorized"):
		return "unauthorized — check token in Settings"
	default:
		return s
	}
}
