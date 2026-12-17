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
		b, err := json.Marshal(body)
		if err != nil {
			return nil, fmt.Errorf("encode request JSON: %w", err)
		}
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
