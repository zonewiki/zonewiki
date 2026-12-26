package store

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/router"
	"zonewiki/internal/storage"
)

// handMadeTop: the folders st's pages list at the wiki's top, and the error.
func handMadeTop(t *testing.T, st *Store) ([]string, error) {
	t.Helper()
	pages := st.OpenPages(storage.NameRules{Page: func(string) bool { return true }})
	return pages.Folders(t.Context(), "")
}

// A folder made by hand, empty or with a hidden file, at the place of a
// space that never had a repository, before a start or while Zonewiki runs:
// the wiki's top is listed without it, and the log names the folder,
// says what to do where the space had pages (the list may be too old),
// and doesn't say that Zonewiki made a repository there. Nothing is made in
// it. Taken away, the space is made at the next change, without a restart.
func TestAFolderMadeByHandLeavesTheTopListed(t *testing.T) {
	for _, hidden := range []bool{false, true} {
		for _, restart := range []bool{false, true} {
			t.Run(map[bool]string{false: "empty", true: "a hidden file"}[hidden]+map[bool]string{false: ", running", true: ", a start"}[restart], func(t *testing.T) {
				st := makerStore(t)
				lostStoreMust(t, os.RemoveAll(keyDir(st.Cfg.Data, "main")))
				made, err := MakeSpaceRepo(keyDir(st.Cfg.Data, "main"), "main", time.Now().Unix(), makeRepoRun(keyDir(st.Cfg.Data, "main")))
				lostStoreMust(t, err, os.Mkdir(filepath.Join(st.Cfg.Data, "main", "p"), 0o777), ListRepos(st.Cfg.Data, false, RepoMade{Key: "main", How: repoByStart, Sha: made}),
					os.WriteFile(filepath.Join(st.Cfg.Data, "main", "p", "p.md"), []byte("# P\n"), 0o666))
				dir, stray := keyDir(st.Cfg.Data, "plans"), keyDir(st.Cfg.Data, "nospace")
				lostStoreMust(t, os.Mkdir(dir, 0o777), os.Mkdir(stray, 0o777))
				if hidden {
					lostStoreMust(t, os.WriteFile(filepath.Join(dir, ".keep"), nil, 0o666), os.WriteFile(filepath.Join(stray, ".keep"), nil, 0o666))
				}
				before := makerTree(t, dir)
				log := finishStderr(t, func() {
					if restart {
						st = storeLostRestart(t, st)
					}
					st.KeepStoresMade()
					makerTake(st)
					makerTake(st)
				})
				if !strings.Contains(log, dir) || !strings.Contains(log, "from a backup") || strings.Contains(log, "Zonewiki made a repository") || strings.Contains(log, "nospace") {
					t.Errorf("the log: %s", log)
				}
				if top, err := handMadeTop(t, st); err != nil || !slices.Equal(top, []string{"main"}) {
					t.Errorf("the top: %q, %v; want main", top, err)
				}
				for what, err := range closedReads(t, st) {
					if what == "Draft" { // its folder below .git, not there: no draft
						continue
					}
					if alone := !strings.Contains(what, "whole"); alone && (err == nil || errors.Is(err, storage.ErrNotExist)) || what == "EachHistory, whole" && err != nil {
						t.Errorf("%s: %v; want the space alone unread", what, err)
					}
				}
				if _, err := st.UsedBytes(true); err != nil {
					t.Errorf("the wiki's size: %v", err)
				}
				if _, err := landText(t, st, "plans/p.md", "# Plan\n"); err == nil {
					t.Error("a write into the folder was taken")
				}
				if none, err := st.NoRepository("plans"); err == nil { // an export stops at it, never leaves it out
					t.Errorf("no repository: %v, want an error", none)
				}
				if after := makerTree(t, dir); after != before {
					t.Errorf("what was there changed: %s\nbefore: %s", after, before)
				}
				if keys := takeFolderKeys(st); slices.Contains(keys, "nospace") || st.closedErr("nospace") != nil {
					t.Errorf("a folder of no space is one: %q, %v", keys, st.closedErr("nospace"))
				}

				lostStoreMust(t, os.RemoveAll(dir))
				makerTake(st)
				if _, err := landText(t, st, "plans/p/p.md", "# Plan\n"); err != nil {
					t.Errorf("the folder taken away, a write: %v", err)
				}
				if top, err := handMadeTop(t, st); err != nil || !slices.Equal(top, []string{"main", "plans"}) {
					t.Errorf("the folder taken away, the top: %q, %v", top, err)
				}
			})
		}
	}
}

// A folder at a space's place that can't be listed is never taken as an
// empty one: the top's listing fails, and nothing is made there.
func TestAFolderMadeByHandThatCantBeReadIsAnError(t *testing.T) {
	st := makerStore(t)
	dir := keyDir(st.Cfg.Data, "plans")
	for _, mode := range []os.FileMode{0, 0o311} { // whether it has a .git not told, and told alone
		lostStoreMust(t, os.MkdirAll(dir, 0o777), os.Chmod(dir, mode))
		t.Cleanup(func() { _ = os.Chmod(dir, 0o777) })
		closedNoRights(t, dir)
		log := finishStderr(t, func() { makerTake(st); st.KeepStoresMade() })
		if !strings.Contains(log, dir) || strings.Contains(log, "Zonewiki made a repository") {
			t.Errorf("mode %o, the log: %s", mode, log)
		}
		_, _, err := st.OpenPages(storage.NameRules{Page: func(string) bool { return true }}).Read(t.Context(), "plans/p")
		storeWayRefused(t, "a read", err)
		if mode != 0 {
			_, err = handMadeTop(t, st)
			storeWayRefused(t, "the top", err)
		}
		if _, listed := reposListOf(t, st)["plans"]; listed {
			t.Errorf("mode %o: a repository was made", mode)
		}
		lostStoreMust(t, os.Chmod(dir, 0o777))
	}
}

// Where the list of the repositories lacks even main's, whether the space
// had one can't be told: its empty folder isn't passed over.
func TestAnEmptyFolderBesideALostListIsAnError(t *testing.T) {
	st := makerStore(t)
	lostStoreMust(t, os.Mkdir(keyDir(st.Cfg.Data, "plans"), 0o777), os.Remove(reposListPath(st.Cfg.Data)))
	finishStderr(t, func() { makerTake(st) })
	_, err := handMadeTop(t, st)
	storeWayRefused(t, "the top", err)
}

// A git init in the folder made by hand, while Zonewiki runs: a read of the
// space meets the .git before a scan does, and the wiki's top is still
// listed without the space, which stays closed, its why naming the .git.
func TestAFolderMadeByHandGivenAGitLeavesTheTopListed(t *testing.T) {
	st := makerStore(t)
	dir := keyDir(st.Cfg.Data, "plans")
	lostStoreMust(t, os.Mkdir(dir, 0o777), ListRepos(st.Cfg.Data, false, RepoMade{Key: "main", How: repoByStart}))
	finishStderr(t, func() {
		makerTake(st)
		if _, err := handMadeTop(t, st); err != nil {
			t.Fatalf("the top before: %v", err)
		}
		makeRepoGit(t, dir, "init", "-q")
		for range 2 { // the second within backAgain of the first
			_, _, err := st.OpenPages(storage.NameRules{Page: func(string) bool { return true }}).Read(t.Context(), "plans/p")
			storeWayRefused(t, "a read", err)
			if _, err := handMadeTop(t, st); err != nil {
				t.Errorf("the top: %v", err)
			}
		}
	})
	if why := st.unopenableErr("plans"); why == nil || !strings.Contains(why.Error(), foreignRepoErr("plans", dir).Error()) {
		t.Errorf("the why: %v", why)
	}
}

// The folder's files are read for the names no reader may be told
// (UnlistedSpaces, UnlistedFiles), as a closed store's are: it is in no
// answer of the router's stores together. One whose repository was lost
// stays the router's.
func TestAFolderMadeByHandIsAmongTheUnlistedSpaces(t *testing.T) {
	st := makerStore(t)
	dir := keyDir(st.Cfg.Data, "plans")
	lostStoreMust(t, os.MkdirAll(filepath.Join(dir, "_tasks"), 0o777), os.WriteFile(filepath.Join(dir, "_tasks", "lists.json"), []byte("{}"), 0o666),
		ListRepos(st.Cfg.Data, false, RepoMade{Key: "main", How: repoByStart}))
	finishStderr(t, func() { makerTake(st) })
	if got, err := st.UnlistedSpaces(); err != nil || !slices.Contains(got, "plans") {
		t.Errorf("made by hand: %q, %v", got, err)
	}
	files, err := st.UnlistedFiles("plans", unlistedRules)
	if err == nil {
		_, err = files.Stat(t.Context(), "_tasks/lists.json")
	}
	if err != nil {
		t.Errorf("made by hand, its lists: %v", err)
	}
	lostStoreMust(t, ListRepos(st.Cfg.Data, false, RepoMade{Key: "plans", How: repoByWrite}))
	finishStderr(t, func() { makerTake(st) })
	if got, err := st.UnlistedSpaces(); err != nil || slices.Contains(got, "plans") {
		t.Errorf("lost: %q, %v", got, err)
	}
	_, err = st.UnlistedFiles("plans", unlistedRules)
	storeWayRefused(t, "lost, its files", err)
}

// A read that began before a scan told the folder to be somebody else's
// ends after it: what it finds missing there doesn't take the scan's word
// back, so the wiki's top is still listed.
func TestAReadBegunBeforeTheScanLeavesTheTopListed(t *testing.T) {
	st := makerStore(t)
	dir := keyDir(st.Cfg.Data, "plans")
	lostStoreMust(t, os.Mkdir(dir, 0o777), ListRepos(st.Cfg.Data, true, RepoMade{Key: "main", How: repoByStart}, RepoMade{Key: "plans", How: repoByStart}))
	finishStderr(t, func() {
		makerTake(st)
		before := st.unopenableErr("plans")
		if before == nil || errors.Is(before, router.ErrNotOurs) {
			t.Fatalf("on the list: %v", before)
		}
		lostStoreMust(t, ListRepos(st.Cfg.Data, true, RepoMade{Key: "main", How: repoByStart}))
		r := st.repoOf("plans")
		r.setUp.Lock()
		r.setUp.dir = dir // opened once, its .git gone since
		r.setUp.Unlock()
		for what, ends := range map[string]func() error{
			"found gone":     r.goneErr,
			"not back yet":   func() error { return st.repoBack("plans", before) },
			"another's .git": func() error { makeRepoGit(t, dir, "init", "-q"); return st.repoBack("plans", before) },
		} {
			lostStoreMust(t, os.RemoveAll(filepath.Join(dir, ".git")))
			makerTake(st)
			r.refused.Store(nil)
			storeWayRefused(t, what, ends())
			if _, err := handMadeTop(t, st); err != nil {
				t.Errorf("%s, the top: %v", what, err)
			}
		}
	})
}

// A read that began before a store's repository was back, and ends after the
// store was opened again, doesn't close it.
func TestAReadBegunBeforeTheStoreIsBackLeavesItOpen(t *testing.T) {
	t.Parallel()
	st := makerStore(t)
	was := errors.New("gone when the read began")
	if why := st.lost("main", was, errors.New("no .git seen")); why != nil {
		t.Errorf("the read's answer: %v, want it to go on", why)
	}
	if why := st.unopenableErr("main"); why != nil {
		t.Errorf("the store, open since: %v", why)
	}
}
