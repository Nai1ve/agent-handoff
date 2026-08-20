package codex

import (
	"os"
	"path/filepath"
	"testing"
)

func TestResolvePathHonorsCODEXPATH(t *testing.T) {
	path := filepath.Join(t.TempDir(), "codex")
	if err := os.WriteFile(path, []byte("stub"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CODEX_PATH", path)

	got, err := ResolvePath()
	if err != nil {
		t.Fatal(err)
	}
	if got != path {
		t.Fatalf("expected %q, got %q", path, got)
	}
}

func TestIsExecutableRejectsDirectory(t *testing.T) {
	if isExecutable(t.TempDir()) {
		t.Fatal("expected directory to be rejected")
	}
}
