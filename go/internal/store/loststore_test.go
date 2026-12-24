package store

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"zonewiki/internal/storage"
)

// lostStoreWiki: a wiki with dev/p and alice's journal/p written, its pages
// opened, dev's folder and a place outside the wiki to move it to.
func lostStoreWiki(t *testing.T) (st *Store, pages Pages, dev, away string) {
	t.Helper()
	st = firstWriteStore(t, true)
	for _, rel := range []string{"dev/p.md", "~/alice/journal/p.md"} {
		if _, err := firstWriteLand(t, st, rel, "# kept\n"); err != nil {
			t.Fatal(err)
		}
	}
	pages = st.OpenPages(storage.NameRules{Page: func(string) bool { return true }})
	return st, pages, filepath.Join(st.Cfg.Data, "dev"), filepath.Join(t.TempDir(), "dev")
}

// lostStoreMust: nil errors, or the test ends.
func lostStoreMust(t *testing.T, errs ...error) {
	t.Helper()
	if err := errors.Join(errs...); err != nil {
		t.Fatal(err)
	}
}

// lostStoreClosed: dev answers no read, listing or write, and alice's
// journal does; the read's error.
func lostStoreClosed(t *testing.T, st *Store, pages Pages, what string) error {
	t.Helper()
	_, _, read := pages.Read(t.Context(), "dev/p")
	storeWayRefused(t, what+", a read", read)
	storeWayRefused(t, what+", the whole's listing", pages.Names(t.Context(), storage.Whole(), func(string) bool { return true }))
	_, err := firstWriteLand(t, st, "dev/new.md", "# New\n")
	storeWayRefused(t, what+", a write", err)
	if _, _, err := pages.Read(t.Context(), "~/alice/journal/p"); err != nil {
		t.Errorf("%s: alice's journal: %v", what, err)
	}
	return read
}

// A lost store is opened again, while Zonewiki runs, by its own repository
// alone, whether a call or a scan met it gone and whichever looks again:
// not by an empty .git, one without a commit, another repository, or a file
// or a link naming one. The why says which, in the log once; its own folder
// put back opens it.
func TestALostStoreIsOpenedByItsOwnRepositoryAlone(t *testing.T) {
	git := func(t *testing.T, dir string, args ...string) {
		makeRepoGit(t, dir, append([]string{"-c", "user.name=x", "-c", "user.email=x@x"}, args...)...)
	}
	cases := map[string]struct {
		why string
		put func(t *testing.T, dev, away string)
	}{
		"an empty .git": {"is none Zonewiki can use", func(t *testing.T, dev, _ string) {
			lostStoreMust(t, os.MkdirAll(filepath.Join(dev, ".git"), 0o755))
		}},
		"no commit": {"no commit at HEAD", func(t *testing.T, dev, _ string) {
			lostStoreMust(t, os.MkdirAll(dev, 0o755))
			git(t, dev, "init", "-q")
		}},
		"another repository": {"lacks the space's first commit", func(t *testing.T, dev, _ string) {
			lostStoreMust(t, os.MkdirAll(dev, 0o755))
			git(t, dev, "init", "-q")
			git(t, dev, "commit", "-q", "--allow-empty", "-m", "other")
		}},
		"a .git file": {"lies elsewhere", func(t *testing.T, dev, away string) {
			lostStoreMust(t, os.MkdirAll(dev, 0o755), os.WriteFile(filepath.Join(dev, ".git"), []byte("gitdir: "+away+"/.git\n"), 0o644))
		}},
		"a .git link": {"lies elsewhere", func(t *testing.T, dev, away string) {
			lostStoreMust(t, os.MkdirAll(dev, 0o755), os.Symlink(filepath.Join(away, ".git"), filepath.Join(dev, ".git")))
		}},
	}
	for name, c := range cases {
		for _, scan := range []bool{false, true} {
			t.Run(name+map[bool]string{false: ", met by a call", true: ", met by a scan"}[scan], func(t *testing.T) {
				st, pages, dev, away := lostStoreWiki(t)
				lostStoreMust(t, os.Rename(dev, away))
				if scan {
					st.rescanStores()
				} else {
					lostStoreClosed(t, st, pages, "gone")
				}
				c.put(t, dev, away)
				log := finishStderr(t, func() {
					if scan {
						st.rescanStores()
					}
					if err := lostStoreClosed(t, st, pages, "back"); err == nil || !strings.Contains(err.Error(), c.why) {
						t.Errorf("why: %v; want %q", err, c.why)
					}
					st.rescanStores()
					lostStoreClosed(t, st, pages, "back, after a scan")
				})
				if n := strings.Count(log, `Zonewiki: the store "dev" stays closed`); n != 1 { // the pages' router names it by its own kinds of question
					t.Errorf("the log says it %d times: %s", n, log)
				}
				lostStoreMust(t, os.RemoveAll(dev), os.Rename(away, dev))
				st.repoOf("dev").refused.Store(nil) // the pause's end isn't waited for
				if _, _, err := pages.Read(t.Context(), "dev/p"); err != nil {
					t.Errorf("its own folder back: %v", err)
				}
			})
		}
	}
}

// Another's repository in a lost store's place, looked at by a call or a
// scan, stays closed and runs none of its programs, a partial clone's
// upload-pack neither.
func TestALostStoreRunsNothingOfAnothersRepository(t *testing.T) {
	for _, scan := range []bool{false, true} {
		st, pages, dev, away := lostStoreWiki(t)
		lostStoreMust(t, os.Rename(dev, away))
		lostStoreClosed(t, st, pages, "gone")
		mark := reposForeignRepo(t, st, "dev")
		if scan {
			st.rescanStores()
		}
		if err := lostStoreClosed(t, st, pages, "another's"); err == nil || !strings.Contains(err.Error(), "lacks the space's first commit") {
			t.Errorf("scan %v: why: %v", scan, err)
		}
		if _, err := os.Stat(mark); err == nil {
			t.Errorf("scan %v: the other repository's own programs ran", scan)
		}
	}
}

// A store whose first commit the list doesn't name (an import's) opens
// again on its repository.
func TestALostImportedStoreIsOpenedAgain(t *testing.T) {
	st, pages, dev, away := lostStoreWiki(t)
	lostStoreMust(t, ListRepos(st.Cfg.Data, false, RepoMade{Key: "dev", How: RepoByImport}), os.Rename(dev, away))
	lostStoreClosed(t, st, pages, "gone")
	lostStoreMust(t, os.Rename(away, dev))
	if _, _, err := pages.Read(t.Context(), "dev/p"); err != nil {
		t.Error(err)
	}
}

// What a call was refused by isn't asked of git again at each call, but
// once a second: another repository's place taken by the store's own.
func TestALostStoreIsLookedAtOnceASecond(t *testing.T) {
	st, pages, dev, away := lostStoreWiki(t)
	lostStoreMust(t, os.Rename(dev, away), os.MkdirAll(filepath.Join(dev, ".git"), 0o755))
	st.rescanStores()
	lostStoreMust(t, os.RemoveAll(dev))
	lostStoreClosed(t, st, pages, "gone")
	lostStoreMust(t, os.MkdirAll(filepath.Join(dev, ".git"), 0o755))
	lostStoreClosed(t, st, pages, "an empty .git")
	r := st.repoOf("dev")
	if r.refused.Load() == nil {
		t.Fatal("no pause after a refusal")
	}
	lostStoreMust(t, os.RemoveAll(dev), os.Rename(away, dev))
	later, before := time.Now().Add(time.Hour), time.Now().Add(-backAgain)
	r.refused.Store(&later)
	lostStoreClosed(t, st, pages, "in the pause")
	r.refused.Store(&before)
	if _, _, err := pages.Read(t.Context(), "dev/p"); err != nil {
		t.Errorf("after the pause: %v", err)
	}
}

// Many calls at once on a store come back open it once, without a scan, also
// where another user's folder can't be listed, which fails every scan.
func TestALostStoreIsOpenedOnceForManyCalls(t *testing.T) {
	st, pages, dev, away := lostStoreWiki(t)
	lostStoreMust(t, os.Rename(dev, away))
	st.rescanStores()
	carol := filepath.Join(st.Cfg.Data, "~", "carol")
	lostStoreMust(t, os.MkdirAll(carol, 0o755), os.Chmod(carol, 0), os.Rename(away, dev))
	t.Cleanup(func() { _ = os.Chmod(carol, 0o755) })
	var scans atomic.Int64
	st.Steps = func(at Step, _ Landing) error {
		if at == stepScanRead {
			scans.Add(1)
		}
		return nil
	}
	log := finishStderr(t, func() {
		var wg sync.WaitGroup
		for range 40 {
			wg.Go(func() {
				if _, _, err := pages.Read(t.Context(), "dev/p"); err != nil {
					t.Errorf("a read: %v", err)
				}
			})
		}
		wg.Wait()
	})
	if n := strings.Count(log, "found a git repository"); n != 1 || scans.Load() != 0 {
		t.Errorf("opened %d times, %d scans: %s", n, scans.Load(), log)
	}
}

// A store whose .git went is unread before any scan whatever else lies in
// its folder: no page of it is there, and no write goes into a mount point.
func TestAStoreWithoutItsRepositoryIsUnreadPastOtherFiles(t *testing.T) {
	st, pages, dev, away := lostStoreWiki(t)
	lostStoreMust(t, os.Rename(dev, away), os.MkdirAll(filepath.Join(dev, "lost+found"), 0o755))
	if err := lostStoreClosed(t, st, pages, "other files there"); err == nil || !strings.Contains(err.Error(), "has no repository") {
		t.Errorf("why: %v", err)
	}
	if es, err := os.ReadDir(dev); err != nil || len(es) != 1 {
		t.Errorf("dev holds %v, %v; want lost+found alone", es, err)
	}
}

// A start past a lost store says why once, the scan's words: the
// repositories' setup and the pack that follow add none of their own.
func TestAStartSaysALostStoreOnce(t *testing.T) {
	st, _, dev, away := lostStoreWiki(t)
	lostStoreMust(t, os.Rename(dev, away))
	log := finishStderr(t, func() {
		st = storeLostRestart(t, st)
		lostStoreMust(t, st.GitSetup())
		r := st.repoOf("dev")
		if !r.claimPack() {
			t.Error("a pack runs")
		}
		r.packNow(0)
		if r.packRunning() {
			t.Error("the pack isn't marked done")
		}
	})
	if n := strings.Count(log, "is empty or gone"); n != 1 || strings.Contains(log, "has no repository") || strings.Contains(log, "git:") {
		t.Errorf("the log says it %d times: %s", n, log)
	}
	if err := st.unopenableErr("dev"); err == nil || !strings.Contains(err.Error(), "is empty or gone") {
		t.Errorf("its why: %v", err)
	}
}

// The stores of a user whose folder is now a file are keys once each,
// though the list names them and none has a folder.
func TestLostStoresOfAUserWithoutAFolderAreKeysOnce(t *testing.T) {
	st, _, _, _ := lostStoreWiki(t)
	alice := filepath.Join(st.Cfg.Data, "~", "alice")
	lostStoreMust(t, os.Rename(alice, filepath.Join(t.TempDir(), "alice")), os.WriteFile(alice, nil, 0o644))
	st.rescanStores()
	keys := takeFolderKeys(st)
	if once := slices.Compact(slices.Clone(keys)); len(once) != len(keys) || !slices.Contains(keys, "~/alice/journal") {
		t.Errorf("keys %v; want each once, alice's journal among them", keys)
	}
}

// A deletion for good stopped once the bytes are gone, its intent left, is
// finished past a scan or by the next start; the name is free then.
func TestAStoreLostToADeletionIsFinishedAfterItsBytes(t *testing.T) {
	storeLostStops(t, []Step{stepEraseBytes}, func(t *testing.T, stop func(st *Store) *Store) {
		st, outside := spaceEraseWiki(t)
		id := spaceEraseWritten(t, st, "dev").ID
		names, calls := spaceEraseCalls(stop(st), id)
		var err error
		for _, name := range names {
			if err = calls[name](); err != nil {
				break
			}
		}
		if err == nil {
			t.Fatal("not cut off")
		}
		st = stop(st)
		if err := spaceIntentLand(t, st, "dev/p.md"); err == nil {
			t.Error("a write in it landed meanwhile")
		}
		spaceEraseFinish(t, st, id)
		spaceEraseAllGone(t, st, outside)
		st.SwapGoingNow() // its intent is gone
		st.rescanStores()
		if _, err := firstWriteLand(t, st, "dev/p.md", "# new\n"); err != nil {
			t.Errorf("a new space of the name: %v", err)
		}
	})
}
