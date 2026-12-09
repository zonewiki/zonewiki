package wiki_test

import (
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"zonewiki/internal/content"
)

// The binary holds every file of public/ as it is in the repository: a
// file go:embed would leave out (a name starting with . or _) fails here.
func TestTheBinaryHoldsAllOfPublic(t *testing.T) {
	t.Parallel()
	n := 0
	err := filepath.WalkDir(filepath.Join("..", "..", "..", "public"), func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(filepath.Join("..", "..", "..", "public"), p)
		want, _ := os.ReadFile(p)
		got, err := fs.ReadFile(content.BuiltInPublic, filepath.ToSlash(rel))
		if err != nil || !bytes.Equal(got, want) {
			t.Errorf("public/%s: not in the binary as it is on disk (%v)", rel, err)
		}
		n++
		return nil
	})
	if err != nil || n < 50 {
		t.Fatalf("%d files, %v", n, err)
	}
}

// PublicNear takes a folder for Zonewiki's browser code only when it holds
// zonewiki.js: a binary in ~/Downloads on a Mac, where ../public is
// ~/Public, serves its own copy.
func TestFindsOnlyZonesPublic(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	bin := filepath.Join(home, "Downloads")
	os.MkdirAll(bin, 0o777)
	os.MkdirAll(filepath.Join(home, "public"), 0o777)
	os.WriteFile(filepath.Join(home, "public", "notes.txt"), []byte("mine"), 0o666)
	if got := content.PublicNear(bin); got != "" {
		t.Errorf("took %s", got)
	}
	os.WriteFile(filepath.Join(home, "public", "zonewiki.js"), nil, 0o666)
	if got := content.PublicNear(bin); got != filepath.Join(bin, "..", "public") {
		t.Errorf("a checkout's public/: %q", got)
	}
	os.MkdirAll(filepath.Join(bin, "public"), 0o777)
	os.WriteFile(filepath.Join(bin, "public", "zonewiki.js"), nil, 0o666)
	if got := content.PublicNear(bin); got != filepath.Join(bin, "public") {
		t.Errorf("public/ beside the binary: %q", got)
	}
	// A folder anyone may write to (as one put in /tmp by somebody else
	// would be to them) isn't Zonewiki's code: the next one, or the binary's.
	if runtime.GOOS == "windows" {
		return
	}
	os.Chmod(filepath.Join(bin, "public"), 0o777)
	if got := content.PublicNear(bin); got != filepath.Join(bin, "..", "public") {
		t.Errorf("a public/ others write to: %q", got)
	}
	os.Chmod(filepath.Join(bin, "public"), 0o755)
	os.Chmod(filepath.Join(bin, "public", "zonewiki.js"), 0o666)
	os.Chmod(filepath.Join(home, "public"), 0o777)
	if got := content.PublicNear(bin); got != "" {
		t.Errorf("a zonewiki.js others write to: %q", got)
	}
}
