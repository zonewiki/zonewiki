package people

// What the space book couldn't read, named (Unreadable): the format
// refuses on it rather than read such a space as none.

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/place"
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
	book := LoadSpaceBook(dir, nil)
	if got := book.Unreadable(); !slices.Equal(got, want) {
		t.Errorf("Unreadable %q, want %q", got, want)
	}
	// Whose places it may leave out for them (LeavesOut), each reached alone.
	journal := place.Place{Kind: place.OfUser, Name: "alice", Space: "journal"}
	for _, c := range []struct {
		user string
		p    place.Place
		want bool
	}{{"alice", spaceOf("dev"), true}, {"alice", spaceOf("ops"), false}, {"alice", place.Everyone(), true}, {"alice", journal, true},
		{"alice", userOf("alice"), false}, {"bob", journal, false}, {"bob", userOf("bob"), os.Geteuid() != 0}} {
		reaches := func(p place.Place) bool { return p == c.p }
		if got := book.LeavesOut(c.user, reaches); got != c.want {
			t.Errorf("LeavesOut(%s) reaching %+v: %v, want %v", c.user, c.p, got, c.want)
		}
		going := book.WithGoing(map[place.Place]string{c.p: "1"})
		if got := going.LeavesOut(c.user, reaches); got != (c.want && c.p == userOf("bob")) {
			t.Errorf("LeavesOut(%s) reaching %+v, which goes: %v", c.user, c.p, got)
		}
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
	if nowhere := func(place.Place) bool { return false }; !away.LeavesOut("alice", nowhere) || !none.LeavesOut("alice", nowhere) {
		t.Error("a spaces' folder that can't be listed, or no book: LeavesOut says every place is told")
	}
	if why := none.SpaceFileUnseen("dev"); why != "" {
		t.Errorf("no book: SpaceFileUnseen %q", why)
	}
	if got := none.Unreadable(); got != nil {
		t.Errorf("no book: Unreadable %q, want none", got)
	}
}

// The spaces' files' folder, and a user's ~<user> in it, that can't be
// listed are said in the log once while they stay so, not at every look,
// and again once they were read in between. Not in parallel: it swaps
// os.Stderr.
func TestAFolderOfSpaceFilesAwayIsSaidOnce(t *testing.T) {
	const all, alices = "every made space is no one's until it can", "~alice can't be read"
	top := t.TempDir()
	dir := filepath.Join(top, "spaces")
	peopleRolesWrite(t, dir, map[string]string{"main": "members = everyone\n", "~alice/journal": "title = Journal\n"})
	var book *spaceBook
	looks := func(line string, want int) {
		t.Helper()
		said := unreadableStderrOf(t, func() {
			for range 3 {
				book = LoadSpaceBook(dir, book)
			}
		})
		if got := strings.Count(said, line); got != want {
			t.Errorf("three looks say %q %d times, want %d:\n%s", line, got, want, said)
		}
	}
	for _, c := range []struct{ path, line string }{{dir, all}, {filepath.Join(dir, "~alice"), alices}} {
		looks(c.line, 0)
		for range 2 {
			if err := errors.Join(os.Rename(c.path, filepath.Join(top, "away")), os.Symlink(filepath.Join(top, "none"), c.path)); err != nil {
				t.Fatal(err)
			}
			looks(c.line, 1)
			if err := errors.Join(os.Remove(c.path), os.Rename(filepath.Join(top, "away"), c.path)); err != nil {
				t.Fatal(err)
			}
			looks(c.line, 0)
		}
	}
}

// unreadableStderrOf: what f writes on standard error, the log among it.
func unreadableStderrOf(t *testing.T, f func()) string {
	t.Helper()
	file, err := os.Create(filepath.Join(t.TempDir(), "stderr"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	was := os.Stderr
	os.Stderr = file
	defer func() { os.Stderr = was }()
	f()
	b, err := os.ReadFile(file.Name())
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
