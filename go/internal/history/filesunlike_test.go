package history

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"zonewiki/internal/modetest"
)

// TestFilesUnlike: a file more (in a .git below the top too), one changed and
// one missing are told, the top .git and an empty folder aren't, and a folder that isn't there is an error, never
// "nothing differs". (What git writes, links, ignored files: the store's
// TestAdoptedHeadAsksTheFiles.)
func TestFilesUnlike(t *testing.T) {
	dir := t.TempDir()
	for _, d := range []string{".git", "empty", "sub", "sub/.git"} {
		if err := os.Mkdir(filepath.Join(dir, d), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	for rel, text := range map[string]string{".git/HEAD": "x", "same.md": "hello\n", "sub/changed.md": "x", "sub/more.md": "", "sub/.git/x": ""} {
		if err := os.WriteFile(filepath.Join(dir, rel), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	const hello = "ce013625030ba8dba906f756967f9e9ca394464a" // git hash-object of "hello\n"
	want := map[string]string{"same.md": hello, "sub/changed.md": hello, "gone.md": hello}
	more, other, err := FilesUnlike(dir, want)
	if err != nil || !slices.Equal(more, []string{"sub/.git/x", "sub/more.md"}) || !slices.Equal(other, []string{"sub/changed.md changed", "gone.md missing"}) {
		t.Errorf("more %q, other %q, %v", more, other, err)
	}
	if len(want) != 3 {
		t.Errorf("the caller's map lost paths: %v", want)
	}
	if _, _, err := FilesUnlike(filepath.Join(dir, "none"), nil); err == nil {
		t.Error("no folder there: no error")
	}
}

// TestFilesUnlikeUnreadableFolder: a folder below the top that can't be read
// is an error that names it, never "nothing more in it".
func TestFilesUnlikeUnreadableFolder(t *testing.T) {
	dir := t.TempDir()
	locked := filepath.Join(dir, "locked")
	if err := os.Mkdir(locked, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(locked, "x.md"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	modetest.Unreadable(t, locked)
	if more, other, err := FilesUnlike(dir, nil); err == nil || !strings.Contains(err.Error(), locked) {
		t.Errorf("more %q, other %q, %v; want an error naming %s", more, other, err, locked)
	}
}
