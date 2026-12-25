package spaces

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/modetest"
	"zonewiki/internal/people"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared/sharedtest"
)

// newFileForms: what may lie at a new space's file's name as the file is
// about to be written, each laid at the path; away is a path that isn't
// there.
var newFileForms = map[string]func(t *testing.T, path, away string) error{
	"nothing": func(*testing.T, string, string) error { return nil }, // the one that is made
	"whole": func(_ *testing.T, path, _ string) error {
		return os.WriteFile(path, []byte("title = Theirs\n"), 0o600)
	},
	"empty":  func(_ *testing.T, path, _ string) error { return os.WriteFile(path, nil, 0o600) },
	"broken": func(_ *testing.T, path, _ string) error { return os.WriteFile(path, []byte("[nonsense\n"), 0o600) },
	"a link to nowhere": func(_ *testing.T, path, away string) error {
		return os.Symlink(away, path)
	},
	"a folder": func(_ *testing.T, path, _ string) error { return os.Mkdir(path, 0o700) },
	"not readable": func(t *testing.T, path, _ string) error {
		if !modetest.FolderModeHolds(t) {
			t.Skip("this process reads past a file's mode")
		}
		return os.WriteFile(path, []byte("title = Theirs\n"), 0)
	},
}

// newFileSeen: what lies at path, told apart by its kind, mode, link and
// text ("" where nothing does).
func newFileSeen(t *testing.T, path string) string {
	t.Helper()
	st, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return ""
	}
	mustDo(t, err)
	to, _ := os.Readlink(path)
	b, _ := os.ReadFile(path)
	return st.Mode().String() + " " + to + " " + string(b)
}

// Every way to a new space's file writes none where something is there
// under the lock, whatever it is and whether it can be read: who makes the
// space is refused, as taken or as a file that can't be read, what lies
// there stays, and nothing of the space is left: no folder, no line on
// .zone/repos nor in .zone/spaces.log. The file is laid down once the maker
// has passed its checks and waits for the lock; adopt holds that itself.
func TestANewSpacesFileIsNeverWrittenOverAnything(t *testing.T) {
	t.Parallel()
	waits := func(t *testing.T, wk *spacesTestWiki, lay func(), maker func() error) error {
		h, err := wk.LockSettings()
		mustDo(t, err)
		done := make(chan error, 1)
		go func() { done <- maker() }()
		waiting := adoptRaceWaiting(done, "TestANewSpacesFileIsNeverWrittenOverAnything")
		if waiting {
			lay()
		}
		h.Unlock()
		if err := <-done; waiting {
			return err
		}
		t.Fatal("the maker never waited on the settings lock")
		return nil
	}
	adopts := func(t *testing.T, wk *spacesTestWiki, lay func(), key string, given []people.SpaceEntry) error {
		h, err := wk.LockSettings()
		mustDo(t, err)
		defer h.Unlock()
		lay()
		return wk.AdoptSpaceFileOnHost(h, key, "Attic", given)
	}
	made := func(who string) func(*testing.T, *spacesTestWiki, func()) error {
		return func(t *testing.T, wk *spacesTestWiki, lay func()) error {
			return waits(t, wk, lay, func() error { _, err := wk.MakeSpaceOp(access.AsUser(who), "attic", "", nil); return err })
		}
	}
	for what, way := range map[string]struct {
		file, key string
		do        func(t *testing.T, wk *spacesTestWiki, lay func()) error
	}{
		"by a user":   {"attic", "attic", made("alice")},
		"by an admin": {"attic", "attic", made("dana")},
		"by the host": {"attic", "attic", func(t *testing.T, wk *spacesTestWiki, lay func()) error {
			given := entries(t, wk, "alice:owns")
			return waits(t, wk, lay, func() error { _, err := wk.MakeSpaceOnHost("attic", given, false); return err })
		}},
		"a private one": {"~alice/attic", "~/alice/attic", func(t *testing.T, wk *spacesTestWiki, lay func()) error {
			ph := sharedtest.HoldPages(t, wk)
			return waits(t, wk, lay, func() error { _, err := wk.MakePrivateSpaceOp(ph, access.AsUser("alice"), "attic", ""); return err })
		}},
		"adopted": {"attic", "attic", func(t *testing.T, wk *spacesTestWiki, lay func()) error {
			return adopts(t, wk, lay, "attic", entries(t, wk, "alice:owns"))
		}},
		"adopted, a private one": {"~alice/attic", "~/alice/attic", func(t *testing.T, wk *spacesTestWiki, lay func()) error {
			return adopts(t, wk, lay, "~/alice/attic", nil)
		}},
	} {
		for form, put := range newFileForms {
			t.Run(what+", "+form, func(t *testing.T) { // one at a time: adoptRaceWaiting knows a maker by the test's name
				wk, _ := spacesConfigOn(t, adoptSpacedWiki(t), userSection("alice", "")+userSection("dana", "role = admin\n"))
				path, away := wk.StatePath(people.SpaceFilesDir, filepath.FromSlash(way.file)), filepath.Join(t.TempDir(), "away")
				mustDo(t, os.MkdirAll(filepath.Dir(path), 0o700))
				log := newFileSeen(t, wk.StatePath(people.SpacesLogName))
				var laid string
				err := way.do(t, wk, func() {
					mustDo(t, put(t, path, away))
					laid = newFileSeen(t, path)
				})
				if form == "nothing" {
					if err != nil || newFileSeen(t, path) == "" {
						t.Errorf("with nothing there it isn't made: %v", err)
					}
					return
				}
				if unread := err != nil && strings.HasPrefix(err.Error(), people.SpaceFileName(way.file)+" can't be read ("); !spacesRefusedWith(err, refusal.RefusedExists) && !unread {
					t.Errorf("not refused as taken or unread: %v", err)
				}
				if err != nil && strings.Contains(err.Error(), wk.Cfg.Data) {
					t.Errorf("the answer says where the wiki lies on the host: %v", err)
				}
				if now := newFileSeen(t, path); now != laid || newFileSeen(t, away) != "" {
					t.Errorf("the file is %q, was %q; the link's end %q", now, laid, newFileSeen(t, away))
				}
				if now := newFileSeen(t, wk.StatePath(people.SpacesLogName)); now != log {
					t.Errorf("spaces.log is %q, was %q", now, log)
				}
				if left := newFileSeen(t, filepath.Join(wk.Cfg.Data, filepath.FromSlash(way.key))); left != "" {
					t.Errorf("a folder is left: %s", left)
				}
				if _, listed, err := wk.RepoListed(way.key); err != nil || listed {
					t.Errorf("listed %v, %v", listed, err)
				}
			})
		}
	}
}
