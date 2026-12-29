// A removed user's own files, which go with their home (DropSpacePlaces).

package spaces

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/atomicfile"
	"zonewiki/internal/people"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/shared"
	"zonewiki/internal/store"
)

// homeLeftFile: the text of a settings file with the users names.
func homeLeftFile(names ...string) string {
	text := ""
	for _, name := range names {
		text += "[user " + name + "]\npassword = " + people.HashPassword("pw") + "\n"
	}
	return text
}

// homeLeftWiki: deleteWiki where alice, who has a home and the closed space
// journal, is removed, in effect and in the settings file; she and bob left
// drafts of a shared page and one of journal, watch a page, have a mail kind
// on and saw a task.
func homeLeftWiki(t *testing.T, sqlite bool) *spacesTestWiki {
	t.Helper()
	wk, _ := deleteWiki(t, sqlite, "~alice/journal")
	page := "# Mine\n"
	spacesSQLiteLand(t, wk, "alice", "~/alice/home/mine.md", &page)
	wk.WithPagesLocked(func(ph shared.PagesHeld) {
		for _, user := range []string{"alice", "bob"} {
			mustDo(t, wk.LeaveDraft(ph, user, "main/links", "unsaved", ""))
			mustDo(t, wk.LeaveDraft(ph, user, "~/"+user+"/journal/day", "unsaved", ""))
			if !wk.ChangeWatches(user, func(w *shared.Watched) bool { w.Watch["main/links"], w.Mail = 1, []string{"digest"}; return true }) {
				t.Fatal("no watch")
			}
			wk.MarkSeen(user, &access.Task{ID: "t1"})
		}
	})
	delete(wk.Settings().Users, "alice")
	mustDo(t, os.WriteFile(wk.ConfigPath(), []byte(homeLeftFile("bob", "dana")), 0o600))
	return wk
}

// homeLeftOf: which of user's own files are there.
func homeLeftOf(t *testing.T, wk *spacesTestWiki, user string) (left []string) {
	t.Helper()
	for name, has := range map[string]func(string) (bool, error){"drafts": wk.HasLeftDrafts, "seen": wk.HasSeenFile, "watch": wk.HasWatchFile} {
		there, err := has(user)
		mustDo(t, err)
		if there {
			left = append(left, name)
		}
	}
	slices.Sort(left)
	return left
}

var homeLeftAll = []string{"drafts", "seen", "watch"}

// homeTitleWrite: alice's home titled Quillwort in its file, in effect.
func homeTitleWrite(t *testing.T, wk *spacesTestWiki) {
	t.Helper()
	mustDo(t, os.WriteFile(wk.StatePath(people.SpaceFilesDir, "~alice", "home"), []byte("title = Quillwort\n"), 0o600))
	wk.TakeSpacesNow()
	if got := wk.Settings().Spaces().HomeTitle("alice"); got != "Quillwort" {
		t.Fatalf("alice's home is called %q", got)
	}
}

// A removed user's home deleted for good takes their drafts, watches and
// looks along, and its title, on the disk and in memory, at once and by the
// start that finishes it, stopped before the title's file goes or after;
// another private space of theirs takes none of them, and their other
// spaces and the other users' files stay.
func TestARemovedUsersHomeTakesTheirOwnFilesOnEveryStore(t *testing.T) {
	onDeleteStores(t, func(t *testing.T, sqlite bool) {
		for _, step := range []store.Step{"", stepEraseIntent, stepEraseFile, stepEraseGone} {
			wk, stopped := homeLeftWiki(t, sqlite), step != ""
			homeTitleWrite(t, wk)
			if stopped {
				wk.Steps = func(at store.Step, _ store.Landing) error {
					if at == step {
						return errDeleteStop
					}
					return nil
				}
			}
			_, err := deleteYes(t, wk, "dana", "~alice", "alice")
			if stopped {
				if left := homeLeftOf(t, wk, "alice"); err == nil || !slices.Equal(left, homeLeftAll) {
					t.Fatalf("stopped before: %v, %v", left, err)
				}
				if there, err := wk.SpaceFileThere("~alice/home"); err != nil || there != (step == stepEraseIntent) {
					t.Errorf("stopped at %s, its title's file is there: %v, %v", step, there, err)
				}
				wk.Steps = nil
				if said := deleteStart(t, wk); !strings.Contains(said, "is finished") {
					t.Fatalf("the start: %q", said)
				}
			} else {
				mustDo(t, err)
			}
			if left := homeLeftOf(t, wk, "alice"); len(left) > 0 {
				t.Errorf("stopped %v: alice's %v are still there", stopped, left)
			}
			if w := wk.WatchesOf("alice"); !w.Empty() {
				t.Errorf("stopped %v: in memory alice has %+v", stopped, w)
			}
			if left := homeLeftOf(t, wk, "bob"); !slices.Equal(left, homeLeftAll) || wk.WatchesOf("bob").Watch["main/links"] != 1 {
				t.Errorf("stopped %v: of bob's only %v stayed", stopped, left)
			}
			if !deletePageThere(t, wk, sqlite, "~/alice/journal") {
				t.Errorf("stopped %v: alice's journal is gone", stopped)
			}
			if there, err := wk.SpaceFileThere("~alice/home"); err != nil || there {
				t.Errorf("stopped at %q: its title's file is there: %v, %v", step, there, err)
			}
			wk.Settings().Users["alice"] = &people.User{Name: "alice"} // a later user of the name
			if got := wk.PrivateSpaceTitle(access.AsUser("alice"), "home"); got != "Private" {
				t.Errorf("stopped at %q: a new alice's home is called %q", step, got)
			}
		}
		wk := homeLeftWiki(t, sqlite)
		if _, err := deleteYes(t, wk, "dana", "~alice/journal", "journal"); err != nil {
			t.Fatal(err)
		}
		if left := homeLeftOf(t, wk, "alice"); !slices.Equal(left, homeLeftAll) {
			t.Errorf("her journal deleted: of alice's only %v stayed", left)
		}
	})
}

// Whatever lies at the title's file of a removed user's home, their home is
// deleted and the file with it; but where it can't be removed or told, a
// folder at its name, or a user's folder that is none, nothing is begun and
// all stays. Where there is none, no folder is made for it.
func TestAHomesTitleFileHoldsItsDeletionUpOnlyWhereItCantGo(t *testing.T) {
	spacesOnDiskOnly(t, "a page's file only a disk has")
	write := func(text string) func(string) error {
		return func(user string) error { return os.WriteFile(filepath.Join(user, "home"), []byte(text), 0o600) }
	}
	alone := func(put func(user string) error) func(string) error { // at the user's folder itself
		return func(user string) error { return errors.Join(os.RemoveAll(user), put(user)) }
	}
	for name, c := range map[string]struct {
		put  func(user string) error // user: .zone/spaces/~alice
		said string                  // in the log, refused; "": deleted
	}{
		"no file":        {func(string) error { return nil }, ""},
		"no folder":      {alone(func(string) error { return nil }), ""},
		"empty":          {write(""), ""},
		"unknown key":    {write("titel = Quillwort\n"), ""},
		"ended":          {write("title = Quillwort\nended = erased\n"), ""},
		"a link":         {func(user string) error { return os.Symlink("journal", filepath.Join(user, "home")) }, ""},
		"a dead link":    {func(user string) error { return os.Symlink("nowhere", filepath.Join(user, "home")) }, ""},
		"a folder":       {func(user string) error { return os.Mkdir(filepath.Join(user, "home"), 0o700) }, "~alice/home is a folder"},
		"user a file":    {alone(func(user string) error { return os.WriteFile(user, nil, 0o600) }), "~alice is a link or a file"},
		"user dead link": {alone(func(user string) error { return os.Symlink("nowhere", user) }), "~alice is a link or a file"},
		"files away":     {func(user string) error { return os.Rename(filepath.Dir(user), filepath.Dir(user)+".away") }, "can't be looked at"},
	} {
		t.Run(name, func(t *testing.T) {
			wk := homeLeftWiki(t, false)
			user := wk.StatePath(people.SpaceFilesDir, "~alice")
			mustDo(t, c.put(user))
			before, _ := os.Lstat(filepath.Join(user, "home"))
			var err error
			said := plaintest.StderrOf(t, func() { _, err = deleteYes(t, wk, "dana", "~alice", "alice") })
			if strings.Contains(said, "Quillwort") {
				t.Errorf("the log says the title: %q", said)
			}
			after, aerr := os.Lstat(filepath.Join(user, "home"))
			there := deletePageThere(t, wk, false, "~/alice/home")
			if c.said == "" {
				if err != nil || there || !errors.Is(aerr, os.ErrNotExist) || deleteOpen(t, wk) > 0 {
					t.Errorf("%v: page there %v, its file %v, %d open: %q", err, there, aerr, deleteOpen(t, wk), said)
				}
				if _, err := os.Lstat(user); (name == "no folder") != errors.Is(err, os.ErrNotExist) {
					t.Errorf("the folder of alice's files: %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), "nothing changed") || !strings.Contains(said, c.said) {
				t.Errorf("%v: %q, want refused, the log saying %q", err, said, c.said)
			}
			if !there || deleteOpen(t, wk) > 0 || (before == nil) != (after == nil) {
				t.Errorf("page there %v, %d open, at its file's name %v, before %v", there, deleteOpen(t, wk), after, before)
			}
		})
	}
}

// A start that finds the folder of the spaces' files away can't tell that
// the title is gone, and keeps the deletion; there again, the next one
// takes the title and finishes it.
func TestAHomesDeletionWaitsWhileItsTitleCantBeTold(t *testing.T) {
	wk := homeLeftWiki(t, false)
	homeTitleWrite(t, wk)
	wk.Steps = func(at store.Step, _ store.Landing) error {
		if at == stepEraseIntent {
			return errDeleteStop
		}
		return nil
	}
	if _, err := deleteYes(t, wk, "dana", "~alice", "alice"); err == nil {
		t.Fatal("not stopped")
	}
	wk.Steps = nil
	files := wk.StatePath(people.SpaceFilesDir)
	mustDo(t, os.Rename(files, files+".away"))
	if said := deleteStart(t, wk); strings.Contains(said, "is finished") || !strings.Contains(said, "can't be looked at") || deleteOpen(t, wk) != 1 {
		t.Errorf("away, %d open: %q", deleteOpen(t, wk), said)
	}
	mustDo(t, errors.Join(os.RemoveAll(files), os.Rename(files+".away", files)))
	said := deleteStart(t, wk)
	if there, err := wk.SpaceFileThere("~alice/home"); err != nil || there || !strings.Contains(said, "is finished") {
		t.Errorf("back: its title's file is there: %v, %v: %q", there, err, said)
	}
}

// A user of the name again, in effect or in the settings file alone, keeps
// the files, and the deletion ends; where that can't be told they stay and
// the deletion is kept open.
func TestALivingUsersFilesStayWhenTheHomeGoes(t *testing.T) { // not beside others: it reads what goes to stderr
	config := func(text string) func(t *testing.T, wk *spacesTestWiki) {
		return func(t *testing.T, wk *spacesTestWiki) {
			mustDo(t, os.WriteFile(wk.ConfigPath(), []byte(text), 0o600))
		}
	}
	for name, c := range map[string]struct {
		change func(t *testing.T, wk *spacesTestWiki)
		fails  bool
	}{
		"in effect":    {func(_ *testing.T, wk *spacesTestWiki) { wk.Settings().Users["alice"] = &people.User{Name: "alice"} }, false},
		"in the file":  {config(homeLeftFile("bob", "dana", "alice")), false},
		"damaged file": {config(homeLeftFile("bob", "dana") + "[user"), true},
		"emptied file": {config(""), true},
		"names nobody": {config("# who was here\n"), true},
		"no file":      {func(t *testing.T, wk *spacesTestWiki) { mustDo(t, os.Remove(wk.ConfigPath())) }, true},
		"no lock": {func(t *testing.T, wk *spacesTestWiki) {
			mustDo(t, errors.Join(os.RemoveAll(wk.ConfigPath()+".lock"), os.Mkdir(wk.ConfigPath()+".lock", 0o700)))
		}, true},
		"unreadable file": {func(t *testing.T, wk *spacesTestWiki) {
			mustDo(t, errors.Join(os.Remove(wk.ConfigPath()), os.Mkdir(wk.ConfigPath(), 0o700)))
		}, true},
	} {
		t.Run(name, func(t *testing.T) {
			wk := homeLeftWiki(t, false)
			c.change(t, wk)
			var err error
			said := plaintest.StderrOf(t, func() { _, err = dropPlaces(wk, "~/alice/home", nil) })
			if (err != nil) != c.fails || c.fails && !strings.Contains(err.Error(), "whether alice is a user again can't be told") {
				t.Errorf("%v", err)
			}
			if !c.fails && !strings.Contains(said, "alice is a user again") {
				t.Errorf("the log: %q", said)
			}
			if left := homeLeftOf(t, wk, "alice"); !slices.Equal(left, homeLeftAll) || wk.WatchesOf("alice").Watch["main/links"] != 1 {
				t.Errorf("of alice's only %v stayed", left)
			}
		})
	}
}

// A home isn't deleted, and nothing of it goes, where the settings file
// can't tell whether its user is one again: emptied, naming nobody or gone.
func TestAHomeStaysWhereTheSettingsNameNobody(t *testing.T) {
	for name, change := range map[string]func(path string) error{
		"emptied file": func(path string) error { return os.WriteFile(path, nil, 0o600) },
		"names nobody": func(path string) error { return os.WriteFile(path, []byte("# who was here\n"), 0o600) },
		"no file":      os.Remove,
	} {
		t.Run(name, func(t *testing.T) {
			wk := homeLeftWiki(t, false)
			mustDo(t, change(wk.ConfigPath()))
			var err error
			said := plaintest.StderrOf(t, func() { _, err = deleteYes(t, wk, "dana", "~alice", "alice") })
			if err == nil || !strings.Contains(said, "whether alice is a user again can't be told") {
				t.Errorf("%v: %q", err, said)
			}
			if open, err := wk.OpenSpaceIntents(); err != nil || len(open) > 0 {
				t.Errorf("open: %+v, %v", open, err)
			}
			if left := homeLeftOf(t, wk, "alice"); !slices.Equal(left, homeLeftAll) || !deletePageThere(t, wk, false, "~/alice/home") {
				t.Errorf("of alice's only %v stayed, or her home is gone", left)
			}
		})
	}
}

// Added again while the deletion waits, a user keeps the files at the start
// that finishes it.
func TestAUserAddedWhileTheirHomeGoesKeepsTheirFiles(t *testing.T) {
	wk := homeLeftWiki(t, false)
	wk.Steps = func(at store.Step, _ store.Landing) error {
		if at == stepEraseGone {
			return errDeleteStop
		}
		return nil
	}
	if _, err := deleteYes(t, wk, "dana", "~alice", "alice"); err == nil {
		t.Fatal("not stopped")
	}
	wk.Steps = nil
	mustDo(t, os.WriteFile(wk.ConfigPath(), []byte(homeLeftFile("bob", "dana", "alice")), 0o600))
	said := deleteStart(t, wk)
	if left := homeLeftOf(t, wk, "alice"); !slices.Equal(left, homeLeftAll) || !strings.Contains(said, "is finished") {
		t.Errorf("only %v stayed: %q", left, said)
	}
}

// A file of theirs that can't be removed keeps the deletion open at its
// stage and stops none of the others; mended, the next start finishes it.
// One that can't be read holds nothing up: it goes as it is.
func TestAHomeWhoseUsersFileCantGoWaits(t *testing.T) {
	wk := homeLeftWiki(t, false)
	path := wk.WatchPath("alice")
	mustDo(t, errors.Join(os.Remove(path), os.MkdirAll(filepath.Join(path, "in"), 0o700)))
	mustDo(t, os.WriteFile(wk.SeenPath("alice"), []byte("{"), 0o600))
	var err error
	said := plaintest.StderrOf(t, func() { _, err = deleteYes(t, wk, "dana", "~alice", "alice") })
	if err != nil || !strings.Contains(said, `waits, at the stage "gone"`) || !strings.Contains(said, "the watch file of alice") {
		t.Errorf("%v: %q", err, said)
	}
	if left := homeLeftOf(t, wk, "alice"); !slices.Equal(left, []string{"watch"}) {
		t.Errorf("left: %v", left)
	}
	if open, err := wk.OpenSpaceIntents(); err != nil || len(open) != 1 || open[0].Stage != store.SpaceStageGone {
		t.Errorf("open: %+v, %v", open, err)
	}
	mustDo(t, errors.Join(os.Remove(filepath.Join(path, "in")), os.Remove(path), os.WriteFile(path, []byte("{"), 0o600)))
	if said := deleteStart(t, wk); !strings.Contains(said, "is finished") || len(homeLeftOf(t, wk, "alice")) > 0 {
		t.Errorf("mended: %v, %q", homeLeftOf(t, wk, "alice"), said)
	}
}

// Their files' folders that can't be synced keep the deletion open, as the
// files may be back after a power cut; the next start finishes it.
func TestAHomeWhoseUsersFilesCantBeSyncedWaits(t *testing.T) {
	wk := homeLeftWiki(t, false)
	was := atomicfile.SyncFile
	defer func() { atomicfile.SyncFile = was }()
	atomicfile.SyncFile = func(f *os.File) error {
		if slices.Contains([]string{filepath.Dir(wk.WatchPath("alice")), filepath.Dir(wk.SeenPath("alice")), wk.LeftDraftsDir()}, f.Name()) {
			return errDeleteStop
		}
		return was(f)
	}
	var err error
	said := plaintest.StderrOf(t, func() { _, err = deleteYes(t, wk, "dana", "~alice", "alice") })
	mustDo(t, err)
	for _, want := range []string{"the drafts alice left can't be deleted", "the users' watch files can't be synced", "the users' files of tasks seen can't be synced"} {
		if !strings.Contains(said, want) {
			t.Errorf("not said: %s: %q", want, said)
		}
	}
	if open, err := wk.OpenSpaceIntents(); err != nil || len(open) != 1 || open[0].Stage != store.SpaceStageGone {
		t.Errorf("open: %+v, %v", open, err)
	}
	atomicfile.SyncFile = was
	if said := deleteStart(t, wk); !strings.Contains(said, "is finished") || len(homeLeftOf(t, wk, "alice")) > 0 {
		t.Errorf("synced again: %v, %q", homeLeftOf(t, wk, "alice"), said)
	}
}
