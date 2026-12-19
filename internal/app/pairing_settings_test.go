package app

import (
	"cyberman-command-center/internal/config"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
)

// Dashboard pairing settings (Joseph waived mockup 2026-12-18):
// server token + server/phone/mac TLS fingerprint fields matching
// the phone app, Test CybermanServer button, https server links
// when a fingerprint is saved. Stored token never rendered.
func TestDashboardPairingSettingsFields(t *testing.T) {
	for _, want := range []string{
		`id="serverToken" type="password"`,
		`id="serverTlsFingerprint"`, `id="phoneTlsFingerprint"`,
		`id="macTlsFingerprint"`,
		`Test CybermanServer`, `/api/ui/server/test`,
		`serverToken:$('serverToken').value`,
		`serverTlsFingerprint:$('serverTlsFingerprint').value`,
		`phoneTlsFingerprint:$('phoneTlsFingerprint').value`,
		`macTlsFingerprint:$('macTlsFingerprint').value`,
		`$('serverToken').value=''`,
		`serverTokenSet`, `64 hex characters`,
		`s.settings.serverTlsFingerprint?'https':'http'`,
	} {
		if !strings.Contains(uiHTML, want) {
			t.Fatalf("uiHTML missing %q", want)
		}
	}
}

func postSettings(t *testing.T, s *server, body string) map[string]any {
	t.Helper()
	rec := httptest.NewRecorder()
	s.handleSettings(rec, httptest.NewRequest(http.MethodPost,
		"/api/ui/settings", strings.NewReader(body)))
	var out map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("settings response not JSON: %v (%s)", err, rec.Body)
	}
	return out
}

func TestSettingsSavePairingFieldsBlankPreserves(t *testing.T) {
	s := &server{settings: storeWith(t, config.Settings{})}
	fp := strings.Repeat("ab", 32)
	out := postSettings(t, s, `{"serverToken":"pair-secret",`+
		`"serverTlsFingerprint":"`+strings.ToUpper(fp)+`",`+
		`"phoneTlsFingerprint":"`+fp+`","macTlsFingerprint":"`+fp+`"}`)
	if out["ok"] != true {
		t.Fatalf("save failed: %v", out)
	}
	st := s.settings.Get()
	if st.ServerToken != "pair-secret" || st.ServerTLSFingerprint != fp ||
		st.PhoneTLSFingerprint != fp || st.MacTLSFingerprint != fp {
		t.Fatalf("pairing fields not saved/normalized: %+v", st.PublicView())
	}
	if strings.Contains(string(mustJSON(t, out)), "pair-secret") {
		t.Fatal("settings response leaks serverToken")
	}
	// Blank token/fingerprints keep the saved ones.
	out = postSettings(t, s, `{"serverToken":"","serverTlsFingerprint":""}`)
	if out["ok"] != true || s.settings.Get().ServerToken != "pair-secret" ||
		s.settings.Get().ServerTLSFingerprint != fp {
		t.Fatalf("blank fields cleared saved pairing: %v", out)
	}
	// 65-hex fingerprint (extra typed character) is a clear error,
	// nothing mutated.
	out = postSettings(t, s, `{"serverTlsFingerprint":"`+fp+`4"}`)
	if out["ok"] != false ||
		!strings.Contains(out["error"].(string), "64 hex") {
		t.Fatalf("bad fingerprint not rejected clearly: %v", out)
	}
	if s.settings.Get().ServerTLSFingerprint != fp {
		t.Fatal("rejected fingerprint mutated settings")
	}
}

func mustJSON(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func serverTest(t *testing.T, s *server) map[string]any {
	t.Helper()
	rec := httptest.NewRecorder()
	s.handleServerTest(rec, httptest.NewRequest(http.MethodPost,
		"/api/ui/server/test", nil))
	var out map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("test response not JSON: %v", err)
	}
	return out
}

func TestServerTestEndpointOutcomes(t *testing.T) {
	// Connected + version.
	okSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "version": "5"})
	}))
	defer okSrv.Close()
	u, _ := url.Parse(okSrv.URL)
	port, _ := strconv.Atoi(u.Port())
	s := &server{settings: storeWith(t, config.Settings{
		ServerHost: u.Hostname(), ServerPort: port, ServerToken: "tok"})}
	if out := serverTest(t, s); out["ok"] != true || out["version"] != "5" {
		t.Fatalf("connected test = %v", out)
	}
	// 401 token rejected, no token value in error.
	deny := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer deny.Close()
	u, _ = url.Parse(deny.URL)
	port, _ = strconv.Atoi(u.Port())
	s = &server{settings: storeWith(t, config.Settings{
		ServerHost: u.Hostname(), ServerPort: port, ServerToken: "wrong-secret"})}
	out := serverTest(t, s)
	if out["ok"] != false || !strings.Contains(out["error"].(string), "401") ||
		strings.Contains(out["error"].(string), "wrong-secret") {
		t.Fatalf("401 test = %v", out)
	}
	// Pin mismatch against a real TLS server.
	tlsSrv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "version": "5"})
	}))
	defer tlsSrv.Close()
	u, _ = url.Parse(tlsSrv.URL)
	port, _ = strconv.Atoi(u.Port())
	s = &server{settings: storeWith(t, config.Settings{
		ServerHost: u.Hostname(), ServerPort: port, ServerToken: "tok",
		ServerTLSFingerprint: strings.Repeat("00", 32)})}
	out = serverTest(t, s)
	if out["ok"] != false ||
		!strings.Contains(out["error"].(string), "fingerprint mismatch") {
		t.Fatalf("pin mismatch test = %v", out)
	}
	// Unreachable.
	s = &server{settings: storeWith(t, config.Settings{
		ServerHost: "127.0.0.1", ServerPort: 1, ServerToken: "tok"})}
	out = serverTest(t, s)
	if out["ok"] != false ||
		!strings.Contains(out["error"].(string), "unreachable") {
		t.Fatalf("unreachable test = %v", out)
	}
}
