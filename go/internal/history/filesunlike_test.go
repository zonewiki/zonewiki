package history

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// TestFilesUnlike: a file more, one changed and one missing are told, .git
// and an empty folder aren't, and a folder that isn't there is an error, never
// "nothing differs". (What git writes, links, ignored files: the store's
// TestAdoptedHeadAsksTheFiles.)
func TestFilesUnlike(t *testing.T) {
	dir := t.TempDir()
	for _, d := range []string{".git", "empty", "sub"} {
		if err := os.Mkdir(filepath.Join(dir, d), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	for rel, text := range map[string]string{".git/HEAD": "x", "same.md": "hello\n", "sub/changed.md": "x", "sub/more.md": ""} {
		if err := os.WriteFile(filepath.Join(dir, rel), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	const hello = "ce013625030ba8dba906f756967f9e9ca394464a" // git hash-object of "hello\n"
	want := map[string]string{"same.md": hello, "sub/changed.md": hello, "gone.md": hello}
	more, other, err := FilesUnlike(dir, want)
	if err != nil || !slices.Equal(more, []string{"sub/more.md"}) || !slices.Equal(other, []string{"sub/changed.md changed", "gone.md missing"}) {
		t.Errorf("more %q, other %q, %v", more, other, err)
	}
	if len(want) != 3 {
		t.Errorf("the caller's map lost paths: %v", want)
	}
	if _, _, err := FilesUnlike(filepath.Join(dir, "none"), nil); err == nil {
		t.Error("no folder there: no error")
	}
}
