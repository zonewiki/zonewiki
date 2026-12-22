package store

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/people"
	"zonewiki/internal/storage"
)

// storeLostRestart: the wiki of st taken by a store of its own, as the next
// start takes it (its folder, its settings, its scan).
func storeLostRestart(t *testing.T, st *Store) *Store {
	t.Helper()
	next := testStore(t, nil)
	next.Cfg.Data, next.Cfg.Caps = st.Cfg.Data, st.Cfg.Caps
	if err := takeFolderScan(t, next); err != nil {
		t.Fatalf("the start is stopped: %v", err)
	}
	next.OpenPages(storage.NameRules{Page: func(string) bool { return true }})
	return next
}

// storeLostRefused: dev, whose folder went, is a store that can't be
// opened: its listing, the whole's, a read and a write are refused, the
// write leaving nothing at its place, and alice's journal answers.
func storeLostRefused(t *testing.T, st *Store, what string) {
	t.Helper()
	pages := st.OpenPages(storage.NameRules{Page: func(string) bool { return true }})
	for _, in := range []storage.Scope{storage.Under("dev"), storage.Whole()} {
		storeWayRefused(t, what+", a listing", pages.Names(t.Context(), in, func(string) bool { return true }))
	}
	_, _, err := pages.Read(t.Context(), "dev/p")
	storeWayRefused(t, what+", a read", err)
	_, err = firstWriteLand(t, st, "dev/new.md", "# New\n")
	storeWayRefused(t, what+", a write", err)
	if _, err := os.Lstat(filepath.Join(st.Cfg.Data, "dev")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("%s: something was made at dev: %v", what, err)
	}
	if _, _, err := pages.Read(t.Context(), "~/alice/journal/p"); err != nil {
		t.Errorf("%s: alice's journal: %v", what, err)
	}
}

// A space on the list of the repositories Zonewiki made whose folder is
// gone can't be opened, once the stores are read again and after a
// restart, which it doesn't stop: its pages aren't read as gone, and no
// write makes a repository in its place. With git and without.
func TestAStoreLostIsNeverMadeAnew(t *testing.T) {
	for name, history := range map[string]bool{"git": true, "no git": false} {
		t.Run(name, func(t *testing.T) {
			st := firstWriteStore(t, history)
			for _, key := range []string{"dev", "~/alice/journal"} {
				if _, err := firstWriteLand(t, st, key+"/p.md", "# kept\n"); err != nil {
					t.Fatal(err)
				}
			}
			dev, away := filepath.Join(st.Cfg.Data, "dev"), filepath.Join(t.TempDir(), "dev")
			if err := os.Rename(dev, away); err != nil {
				t.Fatal(err)
			}
			log := finishStderr(t, func() { st.rescanStores(); st.rescanStores() })
			if n := strings.Count(log, "is empty or gone"); n != 1 {
				t.Errorf("two scans say it %d times: %s", n, log)
			}
			storeLostRefused(t, st, "after a scan")
			st = storeLostRestart(t, st)
			storeLostRefused(t, st, "after a restart")
			if err := os.Rename(away, dev); err != nil {
				t.Fatal(err)
			}
			st.rescanStores()
			if _, err := firstWriteLand(t, st, "dev/new.md", "# New\n"); err != nil {
				t.Errorf("a write once it is back: %v", err)
			}
		})
	}
}

// A first write in a store the table lacks, but the list of the
// repositories names, its folder gone, is refused before any scan; so is
// one while that list can't be read. Nothing is made.
func TestAFirstWriteAsksTheListOfTheRepositories(t *testing.T) {
	st := firstWriteStore(t, true)
	list := filepath.Join(st.Cfg.Data, people.StateDirName, ReposListName)
	reposListedIn(t, st.Cfg.Data, "dev")
	_, err := firstWriteLand(t, st, "dev/p.md", "# p\n")
	storeWayRefused(t, "listed, its folder gone", err)
	if err := os.WriteFile(list, []byte("not a line of its own\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err = firstWriteLand(t, st, "plans/p.md", "# p\n")
	storeWayRefused(t, "the list unreadable", err)
	for _, key := range []string{"dev", "plans"} {
		if _, err := os.Lstat(filepath.Join(st.Cfg.Data, key)); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("%s was made: %v", key, err)
		}
	}
}

// While the list of the repositories can't be read, a scan leaves the
// table as it was: a store whose folder went isn't dropped from it.
func TestAStoreLostWhileTheListCantBeRead(t *testing.T) {
	st := firstWriteStore(t, true)
	if _, err := firstWriteLand(t, st, "dev/p.md", "# p\n"); err != nil {
		t.Fatal(err)
	}
	err := errors.Join(os.Rename(filepath.Join(st.Cfg.Data, "dev"), filepath.Join(t.TempDir(), "dev")),
		os.WriteFile(filepath.Join(st.Cfg.Data, people.StateDirName, ReposListName), []byte("not a line of its own\n"), 0o600))
	if err != nil {
		t.Fatal(err)
	}
	st.rescanStores()
	if !slices.Contains(takeFolderKeys(st), "dev") {
		t.Errorf("dev left the table: %v", takeFolderKeys(st))
	}
	_, err = firstWriteLand(t, st, "dev/new.md", "# New\n")
	storeWayRefused(t, "a write", err)
}

// Somebody who removed a space's folder on purpose takes its line off the
// list: the space is one never written in again, whose first write makes
// its repository.
func TestAStoreLostStartsAnewOnceItsLineIsOff(t *testing.T) {
	st := firstWriteStore(t, true)
	if _, err := firstWriteLand(t, st, "dev/p.md", "# p\n"); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(st.Cfg.Data, "dev"), filepath.Join(t.TempDir(), "dev")); err != nil {
		t.Fatal(err)
	}
	st.rescanStores()
	if err := editReposList(st.Cfg.Data, func(list map[string]RepoMade) (bool, error) { delete(list, "dev"); return true, nil }); err != nil {
		t.Fatal(err)
	}
	st = storeLostRestart(t, st)
	if _, err := firstWriteLand(t, st, "dev/new.md", "# New\n"); err != nil {
		t.Fatal(err)
	}
	if log := firstWriteGit(t, st, "dev", "log", "--format=%s"); !strings.Contains(log, "Write dev/new.md") || strings.Contains(log, "Write dev/p.md") {
		t.Errorf("its history: %s", log)
	}
}

// storeLostStops: run cut off after step, then finished, with the stores
// read again in between, and by the next start instead.
func storeLostStops(t *testing.T, steps []Step, run func(t *testing.T, stop func(st *Store) *Store)) {
	t.Helper()
	for _, step := range steps {
		for _, restart := range []bool{false, true} {
			name := string(step) + ", a scan"
			if restart {
				name = string(step) + ", a restart"
			}
			t.Run(name, func(t *testing.T) {
				run(t, func(st *Store) *Store {
					if st.Steps == nil {
						st.Steps = func(at Step, _ Landing) error {
							if at == step {
								return errors.New("killed")
							}
							return nil
						}
						return st
					}
					st.Steps = nil
					if restart {
						return storeLostRestart(t, st)
					}
					st.rescanStores()
					return st
				})
			})
		}
	}
}

// A deletion for good cut off between the space's folder and its line, or
// after it, is finished though the stores were read in between, as is one
// the next start finishes; the name is free then.
func TestAStoreLostToADeletionIsFinished(t *testing.T) {
	storeLostStops(t, []Step{stepEraseFolder, stepEraseList}, func(t *testing.T, stop func(st *Store) *Store) {
		st, outside := spaceEraseWiki(t)
		id := spaceEraseWritten(t, st, "dev", "").ID
		if err := stop(st).EraseSpaceStore(id); err == nil {
			t.Fatal("not cut off")
		}
		st = stop(st)
		if err := spaceIntentLand(t, st, "dev/p.md"); err == nil {
			t.Error("a write in it landed meanwhile")
		}
		spaceEraseFinish(t, st, id)
		spaceEraseAllGone(t, st, outside)
		st.rescanStores()
		if _, err := firstWriteLand(t, st, "dev/p.md", "# new\n"); err != nil {
			t.Errorf("a new space of the name: %v", err)
		}
	})
}

// A space's move cut off between its folder and its line, or after it, is
// finished though the stores were read in between: its new key takes
// writes, its old one is free.
func TestAStoreLostToAMoveIsFinished(t *testing.T) {
	storeLostStops(t, []Step{stepSpaceFolder, stepSpaceList}, func(t *testing.T, stop func(st *Store) *Store) {
		st, si := spaceRenameWiki(t)
		was := reposListOf(t, st)["dev"]
		if err := stop(st).RenameSpaceStore(si.ID); err == nil {
			t.Fatal("not cut off")
		}
		st = stop(st)
		if err := st.RenameSpaceStore(si.ID); err != nil {
			t.Fatal(err)
		}
		spaceRenameAtNew(t, st, was)
		if err := st.HandOverRepo("dev", spaceRenameJournal); err != nil {
			t.Fatal(err)
		}
		if _, err := st.scanStores(); err != nil {
			t.Fatal(err)
		}
		spaceIntentStagedTo(t, st, si.ID, SpaceStageRenamed)
		for _, key := range []storage.StoreKey{"dev", spaceRenameJournal} {
			if err := st.unopenableErr(key); err != nil {
				t.Errorf("%s: %v", key, err)
			}
		}
		if _, err := firstWriteLand(t, st, "~/alice/journal/q.md", "# q\n"); err != nil {
			t.Error(err)
		}
	})
}

// Where it can't be told whether the settings list a store whose folder is
// gone (alice's spaces' files can't be listed), it stays in the table, and
// a start is stopped as it is by any store it can't judge.
func TestAStoreLostThatCantBeJudgedIsKept(t *testing.T) {
	st := firstWriteStore(t, true)
	if _, err := firstWriteLand(t, st, "~/alice/journal/p.md", "# kept\n"); err != nil {
		t.Fatal(err)
	}
	files := filepath.Join(st.Cfg.Data, people.StateDirName, people.SpaceFilesDir, "~alice")
	if err := errors.Join(os.Rename(filepath.Join(st.Cfg.Data, "~", "alice", "journal"), filepath.Join(t.TempDir(), "journal")),
		os.RemoveAll(files), os.WriteFile(files, nil, 0o600)); err != nil {
		t.Fatal(err)
	}
	log := rescanSpacesChanged(t, st)
	if keys := takeFolderKeys(st); !slices.Contains(keys, spaceRenameJournal) || !strings.Contains(log, "can't be told") {
		t.Errorf("keys %v, log %q; want the journal kept, and why", keys, log)
	}
	_, err := firstWriteLand(t, st, "~/alice/journal/new.md", "# New\n")
	storeWayRefused(t, "a write", err)
	next := testStore(t, nil)
	next.Cfg.Data, next.Cfg.Caps = st.Cfg.Data, st.Cfg.Caps
	if err := takeFolderScan(t, next); err == nil {
		t.Error("a start goes on")
	}
}

// A space ended, its folder gone and its line still on the list, is no
// store: only what the settings list can be one.
func TestAStoreLostOfNoSpaceIsNone(t *testing.T) {
	st := firstWriteStore(t, true)
	if _, err := firstWriteLand(t, st, "dev/p.md", "# p\n"); err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(os.Rename(filepath.Join(st.Cfg.Data, "dev"), filepath.Join(t.TempDir(), "dev")),
		os.Remove(filepath.Join(st.Cfg.Data, filepath.FromSlash(people.SpaceFileName("dev"))))); err != nil {
		t.Fatal(err)
	}
	rescanSpacesChanged(t, st)
	if keys := takeFolderKeys(st); slices.Contains(keys, "dev") {
		t.Errorf("keys %v", keys)
	}
}

// A space deleted for good, or moved to a private space, is no lost store,
// though its line is still on the list of the repositories: its folder is
// rightly gone. One closed is, and its why begins with the space and names
// the way out for who removed the folder on purpose; main's has none.
func TestASpaceEndedForGoodIsNoLostStore(t *testing.T) {
	for text, lost := range map[string]bool{"ended = erased\n": false, "ended = private\n": false, "ended = yes\n": true} {
		st := takeFolderStore(t, "4\n", true, "main")
		p := st.StatePath(filepath.FromSlash("spaces/dev"))
		if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		reposListedIn(t, st.Cfg.Data, "main", "dev")
		if err := takeFolderScan(t, st); err != nil {
			t.Fatal(err)
		}
		why := st.unopenableErr("dev")
		if slices.Contains(takeFolderKeys(st), "dev") != lost || (why != nil) != lost {
			t.Errorf("%q: keys %v, why %v; want lost: %v", text, takeFolderKeys(st), why, lost)
		}
		if lost && (why == nil || !strings.HasPrefix(why.Error(), "dev: ") || !strings.Contains(why.Error(), "take the space's line out of that file")) {
			t.Errorf("%q: %v", text, why)
		}
	}
	if why := goneRepoErr(mainStore, "/w/main").Error(); !strings.HasPrefix(why, "main: ") || strings.Contains(why, "line out") {
		t.Errorf("main's: %s", why)
	}
}
