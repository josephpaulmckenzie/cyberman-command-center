package clipboard

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSaveLocksDownExistingClipboardPath(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "history")
	if err := os.MkdirAll(dir, 0o755); err != nil { t.Fatal(err) }
	path := filepath.Join(dir, "clips.json")
	if err := os.WriteFile(path, []byte("[]"), 0o644); err != nil { t.Fatal(err) }
	cs := Load(path)
	if err := cs.Add("private clipboard text", "mac"); err != nil { t.Fatal(err) }
	if info, err := os.Stat(path); err != nil { t.Fatal(err) } else if got := info.Mode().Perm(); got != 0o600 {
		t.Fatalf("file permissions = %04o, want 0600", got)
	}
	if info, err := os.Stat(dir); err != nil { t.Fatal(err) } else if got := info.Mode().Perm(); got != 0o700 {
		t.Fatalf("directory permissions = %04o, want 0700", got)
	}
	if err := cs.Clear(); err != nil { t.Fatal(err) }
	if got := cs.List("", MaxClips); len(got) != 0 { t.Fatalf("history after clear = %+v", got) }
}

func TestAddReturnsPersistenceErrors(t *testing.T) {
	cs := Load(filepath.Join(t.TempDir(), "missing", "nested", "clips.json"))
	cs.path = filepath.Join(t.TempDir(), "regular-file", "clips.json")
	if err := os.WriteFile(filepath.Dir(cs.path), []byte("not a directory"), 0o600); err != nil { t.Fatal(err) }
	if err := cs.Add("cannot persist", "mac"); err == nil {
		t.Fatal("Add should report a persistence failure")
	}
}
