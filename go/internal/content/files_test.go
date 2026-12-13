package content

import (
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"testing/fstest"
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
		got, err := fs.ReadFile(BuiltInPublic, filepath.ToSlash(rel))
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
	if got := PublicNear(bin); got != "" {
		t.Errorf("took %s", got)
	}
	os.WriteFile(filepath.Join(home, "public", "zonewiki.js"), nil, 0o666)
	if got := PublicNear(bin); got != filepath.Join(bin, "..", "public") {
		t.Errorf("a checkout's public/: %q", got)
	}
	os.MkdirAll(filepath.Join(bin, "public"), 0o777)
	os.WriteFile(filepath.Join(bin, "public", "zonewiki.js"), nil, 0o666)
	if got := PublicNear(bin); got != filepath.Join(bin, "public") {
		t.Errorf("public/ beside the binary: %q", got)
	}
	// A folder anyone may write to (as one put in /tmp by somebody else
	// would be to them) isn't Zonewiki's code: the next one, or the binary's.
	if runtime.GOOS == "windows" {
		return
	}
	os.Chmod(filepath.Join(bin, "public"), 0o777)
	if got := PublicNear(bin); got != filepath.Join(bin, "..", "public") {
		t.Errorf("a public/ others write to: %q", got)
	}
	os.Chmod(filepath.Join(bin, "public"), 0o755)
	os.Chmod(filepath.Join(bin, "public", "zonewiki.js"), 0o666)
	os.Chmod(filepath.Join(home, "public"), 0o777)
	if got := PublicNear(bin); got != "" {
		t.Errorf("a zonewiki.js others write to: %q", got)
	}
}

// The browser code's stamp is a short hash of its files: another file's
// bytes, a file more, or a file renamed give another stamp (so the browser
// fetches it anew, rolled back too), the same files the same one; served
// from a folder, there is none (its files change as they are edited).
func TestThePublicStampFollowsTheFiles(t *testing.T) {
	files := fstest.MapFS{"style.css": {Data: []byte("body{}")}, "vendor/x/x.js": {Data: []byte("let x;")}}
	stamp := publicStampOf(files)
	if len(stamp) != 12 || strings.Trim(stamp, "0123456789abcdef") != "" {
		t.Fatalf("stamp %q: not 12 hex digits", stamp)
	}
	same := fstest.MapFS{"style.css": {Data: []byte("body{}")}, "vendor/x/x.js": {Data: []byte("let x;")}}
	if publicStampOf(same) != stamp {
		t.Error("the same files: another stamp")
	}
	for name, changed := range map[string]fstest.MapFS{
		"a byte":  {"style.css": {Data: []byte("body{ }")}, "vendor/x/x.js": {Data: []byte("let x;")}},
		"vendor":  {"style.css": {Data: []byte("body{}")}, "vendor/x/x.js": {Data: []byte("let y;")}},
		"renamed": {"style2.css": {Data: []byte("body{}")}, "vendor/x/x.js": {Data: []byte("let x;")}},
		"a file more": {"style.css": {Data: []byte("body{}")}, "vendor/x/x.js": {Data: []byte("let x;")},
			"a.js": {Data: []byte("")}},
	} {
		if publicStampOf(changed) == stamp {
			t.Errorf("%s: the same stamp", name)
		}
	}

	old := PublicDir
	t.Cleanup(func() { PublicDir = old })
	PublicDir = ""
	if PublicStamp() != publicStampOf(BuiltInPublic) {
		t.Errorf("the binary's copy: stamp %q, not its files' hash", PublicStamp())
	}
	PublicDir = t.TempDir()
	if PublicStamp() != "" {
		t.Errorf("from a folder: stamp %q", PublicStamp())
	}
}
