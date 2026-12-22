package people

// What the space book couldn't read, named (Unreadable): the format
// refuses on it rather than read such a space as none.

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestSpaceBookUnreadableNamesEachFile(t *testing.T) {
	dir := t.TempDir()
	for name, text := range map[string]string{"main": "", "dev": "nonsense = 1\n", "ops": "members = alice:owns\n",
		"~alice/journal": "", "~alice/scrap": "title = Scrap\n", "~bob/x": "title = X\n"} {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, name)), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	want := []string{".zone/spaces/dev", ".zone/spaces/main", ".zone/spaces/~alice/journal"}
	if os.Geteuid() != 0 { // root reads a folder whatever its mode
		if err := os.Chmod(filepath.Join(dir, "~bob"), 0); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { os.Chmod(filepath.Join(dir, "~bob"), 0o700) })
		want = append(want, ".zone/spaces/~bob")
	}
	if got := LoadSpaceBook(dir, nil).Unreadable(); !slices.Equal(got, want) {
		t.Errorf("Unreadable %q, want %q", got, want)
	}
	if got := LoadSpaceBook(filepath.Join(dir, "ops"), nil).Unreadable(); !slices.Equal(got, []string{".zone/spaces"}) {
		t.Errorf("a spaces' folder that is a file: Unreadable %q, want .zone/spaces", got)
	}
	if got := LoadSpaceBook(filepath.Join(dir, "none"), nil).Unreadable(); got != nil {
		t.Errorf("no spaces' folder: Unreadable %q, want none", got)
	}
	if err := os.Symlink(filepath.Join(dir, "none"), filepath.Join(dir, "away")); err != nil {
		t.Fatal(err)
	}
	away := LoadSpaceBook(filepath.Join(dir, "away"), nil)
	if _, all := away.MadeUnread(); !all || !slices.Equal(away.Unreadable(), []string{".zone/spaces"}) {
		t.Errorf("a spaces' folder that is a link leading nowhere: Unreadable %q, all %v, want .zone/spaces", away.Unreadable(), all)
	}
	var none *spaceBook
	if got := none.Unreadable(); got != nil {
		t.Errorf("no book: Unreadable %q, want none", got)
	}
}
