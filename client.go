package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// apiClient talks to one LAN agent (phone API or CybermanMac agent),
// Bearer-token auth, short timeouts, honest errors.
type apiClient struct {
	base  string
	token string
	hc    *http.Client
}

func newClient(host string, port int, token string) *apiClient {
	return &apiClient{
		base:  fmt.Sprintf("http://%s:%d", strings.TrimSpace(host), port),
		token: token,
		hc:    &http.Client{Timeout: 25 * time.Second}, // photo/lights can take seconds
	}
}

func (c *apiClient) do(method, path string, body any) (map[string]any, error) {
	var rdr io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rdr = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, c.base+path, rdr)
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
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<20)) // base64 photo fits
	var out map[string]any
	_ = json.Unmarshal(data, &out)
	if resp.StatusCode == 401 || resp.StatusCode == 403 {
		return out, fmt.Errorf("unauthorized (check token)")
	}
	if resp.StatusCode >= 300 {
		msg := ""
		if out != nil {
			msg, _ = out["error"].(string)
		}
		if msg == "" {
			msg = resp.Status
		}
		return out, fmt.Errorf("%s", msg)
	}
	if out == nil {
		out = map[string]any{"ok": true}
	}
	return out, nil
}

func (c *apiClient) get(path string) (map[string]any, error) { return c.do("GET", path, nil) }
func (c *apiClient) post(path string, body any) (map[string]any, error) {
	return c.do("POST", path, body)
}

// statusSnapshot is the UI-facing aggregate; every section degrades
// gracefully to connected=false with a plain-language reason.
type section struct {
	Connected bool           `json:"connected"`
	Reason    string         `json:"reason,omitempty"`
	Data      map[string]any `json:"data,omitempty"`
}

func fetchSection(c *apiClient, path string) section {
	data, err := c.get(path)
	if err != nil {
		return section{Connected: false, Reason: friendlyErr(err)}
	}
	return section{Connected: true, Data: data}
}

func friendlyErr(err error) string {
	s := err.Error()
	switch {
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
