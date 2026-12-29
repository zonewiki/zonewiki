package people

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"zonewiki/internal/modetest"
	"zonewiki/internal/plaintest"
)

// unlookedEntry: a folder's entry that can't be looked at, as an error of
// the disk that names the server's path says.
type unlookedEntry struct {
	fs.DirEntry
	name string
}

func (e unlookedEntry) Name() string { return e.name }
func (e unlookedEntry) Info() (fs.FileInfo, error) {
	return nil, &fs.PathError{Op: "lstat", Path: "/srv/wiki/.zone/spaces/" + e.name, Err: syscall.EIO}
}

// A space's file that can't be read is Broken for a reason a user can be
// told, without the server's path; the log names the file and has the
// whole error, once.
func TestAnUnreadableSpaceFileIsBrokenWithoutThePath(t *testing.T) {
	dir := t.TempDir()
	write := func(name string) string {
		path := filepath.Join(dir, name)
		if err := errors.Join(os.MkdirAll(filepath.Dir(path), 0o700), os.WriteFile(path, []byte("title = Attic\n"), 0o600)); err != nil {
			t.Fatal(err)
		}
		modetest.Unreadable(t, path)
		return path
	}
	made, private := write("attic"), write("~alice/journal")
	for what, c := range map[string]struct {
		read       func() Space
		path, file string
	}{
		"a made space's":    {func() Space { return ReadSpace(made, "attic") }, made, ".zone/spaces/attic"},
		"a private space's": {func() Space { return ReadPrivateSpace(private, "alice", "journal") }, private, ".zone/spaces/~alice/journal"},
		"a made one's in the book": {func() Space { return LoadSpaceBook(dir, nil).Space("attic").Space },
			made, ".zone/spaces/attic"},
		"a private one's in the book": {func() Space { return LoadSpaceBook(dir, nil).PrivateKept("alice", "journal").Space },
			private, ".zone/spaces/~alice/journal"},
	} {
		var sp Space
		log := plaintest.StderrOf(t, func() { sp = c.read() })
		if sp.Broken != "permission denied" {
			t.Errorf("%s: broken %q", what, sp.Broken)
		}
		if !strings.Contains(log, c.file+" can't be read") || strings.Count(log, "open "+c.path+": permission denied") != 1 {
			t.Errorf("%s: the log says %q", what, log)
		}
	}
	home := filepath.Join(dir, "~alice", "home") // its words may be its title
	if err := os.WriteFile(home, []byte("title = Attic\nQuillwort Quillwort\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if log := plaintest.StderrOf(t, func() { ReadPrivateSpace(home, "alice", "home") }); strings.Contains(log, "Quillwort") ||
		!strings.Contains(log, ".zone/spaces/~alice/home can't be read (.zone/spaces/~alice/home line 2): ") {
		t.Errorf("a personal space's: the log says %q", log)
	}
}

// A file that can't be looked at keeps its space no one's, for a reason
// without the server's path, which the log has.
func TestASpaceFileNotLookedAtIsUnreadWithoutThePath(t *testing.T) {
	b := &spaceBook{unread: unlisted{spaces: map[string]string{}}}
	e := unlookedEntry{name: "attic"}
	ok := true
	log := plaintest.StderrOf(t, func() { _, ok = b.spaceFileInfo(e, nil) })
	if why := b.unread.spaces["attic"]; ok || why != syscall.EIO.Error() {
		t.Errorf("taken as read: %v, unread for %q", ok, why)
	}
	if !strings.Contains(log, "/srv/wiki/.zone/spaces/attic") {
		t.Errorf("the log says %q", log)
	}
	_, err := e.Info()
	if k := keepPrivate(Space{Name: "journal"}, nil, err); k.Broken != syscall.EIO.Error() {
		t.Errorf("a private one is broken for %q", k.Broken)
	}
}
