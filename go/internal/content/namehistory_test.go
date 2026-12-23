package content

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/modetest"
)

// Whether a user has a watch file, seen marks or drafts left is told
// apart from where it can't be told: none there is false, one there is
// true (a link that leads nowhere too), and a folder that can't be searched (where modes hold) is an
// error, never "none".
func TestAUsersStateFileIsThereOrAnError(t *testing.T) {
	cn := testContent(t, nil)
	has := map[string]struct {
		dir  string
		file string
		has  func(string) (bool, error)
	}{
		"watch":  {cn.WatchDir(), "carol.json", cn.HasWatchFile},
		"seen":   {cn.SeenDir(), "carol.json", cn.HasSeenFile},
		"drafts": {cn.LeftDraftsDir(), "carol", cn.HasLeftDrafts},
	}
	for what, h := range has {
		if there, err := h.has("carol"); there || err != nil {
			t.Errorf("%s, nothing there: %v, %v", what, there, err)
		}
		nameHistoryWrite(t, filepath.Join(h.dir, h.file))
		if there, err := h.has("carol"); !there || err != nil {
			t.Errorf("%s, carol's there: %v, %v", what, there, err)
		}
		if err := os.Symlink(filepath.Join(h.dir, "gone"), filepath.Join(h.dir, strings.Replace(h.file, "carol", "erin", 1))); err != nil {
			t.Fatal(err)
		}
		if there, err := h.has("erin"); !there || err != nil {
			t.Errorf("%s, erin's a link that leads nowhere: %v, %v", what, there, err)
		}
		if there, err := h.has("dave"); there || err != nil {
			t.Errorf("%s, dave's not there: %v, %v", what, there, err)
		}
		if there, err := h.has("../carol"); there || err != nil {
			t.Errorf("%s, a name that is no file's: %v, %v", what, there, err)
		}
		if !modetest.FolderModeHolds(t) {
			continue
		}
		nameHistoryLock(t, h.dir)
		if _, err := h.has("dave"); err == nil {
			t.Errorf("%s, its folder can't be searched: no error", what)
		}
	}
}

// A watch file names a folder when it watches, has seen or is mentioned
// on a page in it (in any case), or follows a list whose name starts with
// the list's prefix; a file that can't be read, or a watch folder that
// can't be listed, names every folder; no folder at all names none.
func TestWatchesUnderNamesAFolderOrCantTell(t *testing.T) {
	cn := testContent(t, nil)
	if cn.WatchesUnder(layouttest.Space("garden"), "garden#") {
		t.Fatal("no watch folder names the garden")
	}
	for text, under := range map[string]bool{
		`{"watch":{"Garden/plan":1}}`:        true,
		`{"watch":{"/garden":1}}`:            true,
		`{"seen":{"garden/a":{"at":1}}}`:     true,
		`{"mentions":{"garden/a":{"at":1}}}`: true,
		`{"lists":{"garden#chores":"x"}}`:    true,
		`{"watch":{"gardener/plan":1}}`:      false,
		`{"watch":{"loft/plan":1}}`:          false,
		``:                                   false,
		`{not json`:                          true,
	} {
		nameHistoryWriteText(t, filepath.Join(cn.WatchDir(), "bob.json"), text)
		if got := cn.WatchesUnder(layouttest.Space("garden"), "garden#"); got != under {
			t.Errorf("%q: %v", text, got)
		}
	}
	nameHistoryWriteText(t, filepath.Join(cn.WatchDir(), "bob.json"), "{}")
	if !modetest.FolderModeHolds(t) {
		return
	}
	nameHistoryLock(t, cn.WatchDir())
	if !cn.WatchesUnder(layouttest.Space("garden"), "garden#") {
		t.Error("a watch folder that can't be listed names no folder")
	}
}

// nameHistoryWrite makes the file p, its folder made.
func nameHistoryWrite(t *testing.T, p string) {
	t.Helper()
	nameHistoryWriteText(t, p, "{}")
}

// nameHistoryWriteText writes text into the file p, its folder made.
func nameHistoryWriteText(t *testing.T, p, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

// nameHistoryLock makes the folder dir unsearchable until the test ends.
func nameHistoryLock(t *testing.T, dir string) {
	t.Helper()
	if err := os.Chmod(dir, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
}
