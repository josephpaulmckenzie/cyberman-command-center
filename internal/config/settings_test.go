package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadSecuresExistingConfigAndDir(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "cfg")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "config.json")
	if err := os.WriteFile(path, []byte(`{"macToken":"secret-token-value"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	st, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if st.Get().MacToken != "secret-token-value" {
		t.Fatal("existing valid config not preserved")
	}
	if info, _ := os.Stat(path); info.Mode().Perm() != 0o600 {
		t.Fatalf("file mode %04o want 0600", info.Mode().Perm())
	}
	if info, _ := os.Stat(dir); info.Mode().Perm() != 0o700 {
		t.Fatalf("dir mode %04o want 0700", info.Mode().Perm())
	}
	// PublicView must never carry the token.
	for k, v := range st.Get().PublicView() {
		if s, ok := v.(string); ok && strings.Contains(s, "secret-token-value") {
			t.Fatalf("PublicView leaks token in %s", k)
		}
	}
}

func TestLoadFailsOnInaccessibleParentAndTrailingJSON(t *testing.T) {
	dir := t.TempDir()
	regular := filepath.Join(dir, "regular")
	if err := os.WriteFile(regular, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(filepath.Join(regular, "config.json")); err == nil {
		t.Fatal("parent regular file must fail Load")
	}
	path := filepath.Join(dir, "config.json")
	if err := os.WriteFile(path, []byte(`{} {}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(path); err == nil {
		t.Fatal("trailing JSON must fail Load")
	}
}

func TestUpdateTransactionalOnWriteFailure(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	st, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Update(Settings{PhoneHost: "192.168.1.50", MacToken: "tok1"}); err != nil {
		t.Fatal(err)
	}
	// Break persistence: replace the directory with a regular file
	// by pointing the store under one.
	st.path = filepath.Join(dir, "regular", "config.json")
	if err := os.WriteFile(filepath.Join(dir, "regular"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := st.Update(Settings{PhoneHost: "192.168.1.99", MacToken: "tok2"}); err == nil {
		t.Fatal("update should fail when persistence fails")
	}
	got := st.Get()
	if got.PhoneHost != "192.168.1.50" || got.MacToken != "tok1" {
		t.Fatalf("failed write changed active settings: %+v", got)
	}
	// Retry after fixing the path succeeds.
	st.path = path
	if err := st.Update(Settings{PhoneHost: "192.168.1.99"}); err != nil {
		t.Fatal(err)
	}
	if st.Get().PhoneHost != "192.168.1.99" {
		t.Fatal("retry did not apply")
	}
	// Omitted token is not cleared.
	if st.Get().MacToken != "tok1" {
		t.Fatal("omitted token was cleared")
	}
}

func TestUpdateValidation(t *testing.T) {
	st, err := Load(filepath.Join(t.TempDir(), "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	bad := []Settings{
		{PhonePort: 70000},
		{PhonePort: -1},
		{MacPort: 65536},
		{UIPort: -5},
		{PhoneHost: "http://evil.example"},
		{PhoneHost: "192.168.1.1:8770"},
		{PhoneHost: "host/path"},
		{PhoneHost: "user@host"},
		{MacHost: "bad host"},
		{ServerHost: "a..b"},
		{MacCameraDevice: 1000},
		{MacCameraSensitivity: "extreme"},
		{MacCameraCaptureMode: "everything"},
		{PhoneToken: "has space"},
		{PhoneTLSFingerprint: "not-hex"},
	}
	for i, in := range bad {
		if err := st.Update(in); err == nil {
			t.Fatalf("case %d (%+v) should be rejected", i, in)
		}
	}
	// Nothing changed.
	if st.Get().PhonePort != 8770 || st.Get().MacCameraSensitivity != "medium" {
		t.Fatalf("rejected updates mutated settings: %+v", st.Get())
	}
	// Valid hostname / IPv6 / fingerprint accepted.
	fp := strings.Repeat("ab", 32)
	if err := st.Update(Settings{PhoneHost: "moto-g.local", MacHost: "[fd7a::1]",
		PhoneTLSFingerprint: strings.ToUpper(fp)}); err != nil {
		t.Fatal(err)
	}
	if st.Get().PhoneTLSFingerprint != fp {
		t.Fatalf("fingerprint not normalized: %q", st.Get().PhoneTLSFingerprint)
	}
}

func TestSensitivitySetterTransactional(t *testing.T) {
	dir := t.TempDir()
	st, err := Load(filepath.Join(dir, "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SetMacCameraSensitivity("bogus"); err == nil {
		t.Fatal("bogus sensitivity accepted")
	}
	st.path = filepath.Join(dir, "regular", "config.json")
	if err := os.WriteFile(filepath.Join(dir, "regular"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := st.SetMacCameraSensitivity("low"); err == nil {
		t.Fatal("setter should fail when persistence fails")
	}
	if st.Get().MacCameraSensitivity != "medium" {
		t.Fatal("failed setter changed memory")
	}
}
