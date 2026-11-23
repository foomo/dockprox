package yamledit_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/foomo/dockprox/pkg/config/yamledit"
)

func TestWriteFile_Symlink(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "real.yaml")
	link := filepath.Join(dir, "link.yaml")

	if err := os.WriteFile(target, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := os.Chmod(target, 0o644); err != nil {
		t.Fatal(err)
	}

	if err := os.Symlink("real.yaml", link); err != nil {
		t.Fatal(err)
	}

	if err := yamledit.WriteFile(link, []byte("new")); err != nil {
		t.Fatal(err)
	}

	if info, err := os.Lstat(link); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("link replaced: %v", err)
	}

	info, err := os.Stat(target)
	if err != nil {
		t.Fatal(err)
	}

	if info.Mode().Perm() != 0o644 {
		t.Errorf("mode = %v, want 0644", info.Mode().Perm())
	}

	if b, _ := os.ReadFile(target); string(b) != "new" {
		t.Errorf("content = %q", b)
	}

	if entries, _ := os.ReadDir(dir); len(entries) != 2 {
		t.Errorf("temp file left behind: %v", entries)
	}
}

func TestWriteFile_New(t *testing.T) {
	path := filepath.Join(t.TempDir(), "new.yaml")
	if err := yamledit.WriteFile(path, []byte("x")); err != nil {
		t.Fatal(err)
	}

	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}

	if info.Mode().Perm() != 0o600 {
		t.Errorf("mode = %v, want 0600", info.Mode().Perm())
	}
}
