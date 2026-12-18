package securefile

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSecureExistingTightensModes(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "cfg")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "config.json")
	if err := os.WriteFile(path, []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := SecureExisting(path); err != nil {
		t.Fatal(err)
	}
	if info, _ := os.Stat(dir); info.Mode().Perm() != 0o700 {
		t.Fatalf("dir mode %04o want 0700", info.Mode().Perm())
	}
	if info, _ := os.Stat(path); info.Mode().Perm() != 0o600 {
		t.Fatalf("file mode %04o want 0600", info.Mode().Perm())
	}
}

func TestSecureExistingRejectsSymlinkAndBadParent(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "target")
	if err := os.WriteFile(target, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "link.json")
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	if err := SecureExisting(link); err == nil {
		t.Fatal("symlinked secret file must be rejected")
	}
	if err := AtomicWrite(link, []byte("y")); err == nil {
		t.Fatal("atomic write through symlink must be rejected")
	}
	if data, _ := os.ReadFile(target); string(data) != "x" {
		t.Fatal("symlink target was modified")
	}
	// Parent is a regular file: cannot secure/create.
	if err := SecureExisting(filepath.Join(target, "config.json")); err == nil {
		t.Fatal("parent regular file must fail")
	}
}

func TestAtomicWriteReplacesAndSecures(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sub", "f.json")
	if err := AtomicWrite(path, []byte("one")); err != nil {
		t.Fatal(err)
	}
	if err := AtomicWrite(path, []byte("two")); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil || string(data) != "two" {
		t.Fatalf("data=%q err=%v", data, err)
	}
	if info, _ := os.Stat(path); info.Mode().Perm() != 0o600 {
		t.Fatalf("mode %04o want 0600", info.Mode().Perm())
	}
}
