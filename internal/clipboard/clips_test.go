package clipboard

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func mustLoad(t *testing.T, path string) *Store {
	t.Helper()
	cs, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	return cs
}

func TestSaveLocksDownExistingClipboardPath(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "history")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "clips.json")
	if err := os.WriteFile(path, []byte("[]"), 0o644); err != nil {
		t.Fatal(err)
	}
	cs := mustLoad(t, path)
	// Load itself tightens permissions, before any save.
	if info, _ := os.Stat(path); info.Mode().Perm() != 0o600 {
		t.Fatalf("after Load file mode %04o want 0600", info.Mode().Perm())
	}
	if info, _ := os.Stat(dir); info.Mode().Perm() != 0o700 {
		t.Fatalf("after Load dir mode %04o want 0700", info.Mode().Perm())
	}
	if err := cs.Add("private clipboard text", "mac"); err != nil {
		t.Fatal(err)
	}
	if err := cs.Clear(); err != nil {
		t.Fatal(err)
	}
	if got := cs.List("", MaxClips); len(got) != 0 {
		t.Fatalf("history after clear = %+v", got)
	}
	// Cleared state persisted.
	if got := mustLoad(t, path).List("", MaxClips); len(got) != 0 {
		t.Fatalf("reloaded history after clear = %+v", got)
	}
}

func breakStore(t *testing.T, cs *Store) (restore func()) {
	t.Helper()
	orig := cs.path
	dir := t.TempDir()
	regular := filepath.Join(dir, "regular")
	if err := os.WriteFile(regular, []byte("not a directory"), 0o600); err != nil {
		t.Fatal(err)
	}
	cs.path = filepath.Join(regular, "clips.json")
	return func() { cs.path = orig }
}

func TestAddTransactionalOnFailedWrite(t *testing.T) {
	path := filepath.Join(t.TempDir(), "clips.json")
	cs := mustLoad(t, path)
	if err := cs.Add("kept", "mac"); err != nil {
		t.Fatal(err)
	}
	restore := breakStore(t, cs)
	if err := cs.Add("cannot persist", "mac"); err == nil {
		t.Fatal("Add should report a persistence failure")
	}
	// Memory must match disk: the failed clip is nowhere.
	if got := cs.List("", MaxClips); len(got) != 1 || got[0].Text != "kept" {
		t.Fatalf("failed Add mutated memory: %+v", got)
	}
	restore()
	// Retry succeeds and persists.
	if err := cs.Add("cannot persist", "mac"); err != nil {
		t.Fatal(err)
	}
	if got := mustLoad(t, path).List("", MaxClips); len(got) != 2 || got[0].Text != "cannot persist" {
		t.Fatalf("retry not persisted: %+v", got)
	}
}

func TestClearTransactionalOnFailedWrite(t *testing.T) {
	path := filepath.Join(t.TempDir(), "clips.json")
	cs := mustLoad(t, path)
	if err := cs.Add("still here", "mac"); err != nil {
		t.Fatal(err)
	}
	restore := breakStore(t, cs)
	if err := cs.Clear(); err == nil {
		t.Fatal("Clear should report a persistence failure")
	}
	if got := cs.List("", MaxClips); len(got) != 1 {
		t.Fatalf("failed Clear mutated memory: %+v", got)
	}
	restore()
	if err := cs.Clear(); err != nil {
		t.Fatal(err)
	}
	if got := mustLoad(t, path).List("", MaxClips); len(got) != 0 {
		t.Fatalf("clear retry not persisted: %+v", got)
	}
}

func TestDedupeAndLimit(t *testing.T) {
	cs := mustLoad(t, filepath.Join(t.TempDir(), "clips.json"))
	for i := 0; i < MaxClips+5; i++ {
		if err := cs.Add(fmt.Sprintf("clip-%d", i), "mac"); err != nil {
			t.Fatal(err)
		}
		// Consecutive duplicate is a no-op.
		if err := cs.Add(fmt.Sprintf("clip-%d", i), "mac"); err != nil {
			t.Fatal(err)
		}
	}
	got := cs.List("", MaxClips+10)
	if len(got) != MaxClips {
		t.Fatalf("len=%d want %d", len(got), MaxClips)
	}
	if got[0].Text != fmt.Sprintf("clip-%d", MaxClips+4) {
		t.Fatalf("newest = %q", got[0].Text)
	}
}

func TestLoadRejectsTrailingJSONAndBadParent(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "clips.json")
	if err := os.WriteFile(path, []byte(`[] []`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(path); err == nil {
		t.Fatal("trailing JSON must fail Load")
	}
	regular := filepath.Join(dir, "regular")
	if err := os.WriteFile(regular, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(filepath.Join(regular, "clips.json")); err == nil {
		t.Fatal("parent regular file must fail Load")
	}
}
