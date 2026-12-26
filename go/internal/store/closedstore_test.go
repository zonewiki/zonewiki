package store

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/people"
	"zonewiki/internal/router"
	"zonewiki/internal/storage"
)

// closedReads: each way the pages and files of the store plans are asked,
// alone and with the whole wiki, and its drafts: its error.
func closedReads(t *testing.T, st *Store) map[string]error {
	t.Helper()
	ctx, pages, whole := t.Context(), st.OpenPages(storage.NameRules{Page: func(string) bool { return true }}), storage.Whole()
	errs := map[string]error{}
	_, _, errs["Read"] = pages.Read(ctx, "plans/p")
	_, errs["Stat"] = pages.Stat(ctx, "plans/p")
	_, errs["PagePath"] = pages.PagePath(ctx, "plans/p")
	_, errs["Taken"] = pages.Taken(ctx, "plans/p.md")
	_, errs["Files.Open"] = pages.Files().Open(ctx, "plans/_assets/a.txt")
	_, errs["Files.Stat"] = pages.Files().Stat(ctx, "plans/_assets/a.txt")
	_, errs["Files.List"] = pages.Files().List(ctx, "plans/_assets")
	_, _, errs["HistoryAt"] = pages.HistoryAt("plans/p.md")
	_, errs["HistoryOf"] = pages.HistoryOf("plans")
	_, errs["Draft"] = st.Draft("plans/p.md")
	_, errs["Folders in it"] = pages.Folders(ctx, "plans")
	errs["List in it"] = pages.List(ctx, storage.Under("plans"), func(storage.PageInfo) bool { return true })
	errs["Names, whole"] = pages.Names(ctx, whole, func(string) bool { return true })
	errs["List, whole"] = pages.List(ctx, whole, func(storage.PageInfo) bool { return true })
	errs["Texts, whole"] = pages.Texts(ctx, whole, func(storage.PageInfo, string) bool { return true })
	errs["EachHistory in it"] = pages.EachHistory(storage.LogAsk{In: storage.Under("plans")}, func(router.Key, storage.History) error { return nil })
	errs["EachHistory, whole"] = pages.EachHistory(storage.LogAsk{In: whole}, func(router.Key, storage.History) error { return nil })
	if g, ok := pages.(storage.Grepper); ok {
		_, errs["Grep, whole"] = g.Grep(ctx, storage.GrepAsk{Pattern: "a", In: whole})
	}
	return errs
}

// closedGitLog: every git run from now on noted, its folder and arguments,
// in the file named.
func closedGitLog(t *testing.T) string {
	t.Helper()
	real, err := exec.LookPath("git")
	if err != nil {
		t.Skip("no git")
	}
	dir := t.TempDir()
	log := filepath.Join(dir, "log")
	script := fmt.Sprintf("#!/bin/sh\necho \"$PWD $GIT_DIR $*\" >>'%s'\nexec '%s' \"$@\"\n", log, real)
	lostStoreMust(t, os.WriteFile(log, nil, 0o666), os.WriteFile(filepath.Join(dir, "git"), []byte(script), 0o777))
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return log
}

// A space the settings list, no key of the table, with something Zonewiki
// didn't make at its place, or of which can't be told whether it ever had a
// repository, is closed: every read of it and every listing of the whole
// wiki fails with why, never as not there (but the whole wiki's history is
// told without one known never to have had a repository); every write is
// refused; what is
// there stays as it was, and no git runs in it. It is a part of the wiki and
// none of the repositories. The other stores answer. Mended, it isn't made
// yet, and the maker makes it.
func TestAStoreThatCantBeToldIsClosed(t *testing.T) {
	list := func(st *Store) string { return reposListPath(st.Cfg.Data) }
	var was []byte
	for name, c := range map[string]struct {
		spoil, mend func(st *Store, dir string) error
		notOurs     bool
	}{
		"another's repository": {
			func(_ *Store, dir string) error {
				_, err := MakeSpaceRepo(dir, "other", time.Now().Unix(), makeRepoRun(dir))
				return errors.Join(err, os.WriteFile(filepath.Join(dir, "p.md"), []byte("# Theirs\n"), 0o666))
			}, nil, true,
		},
		"a file": {func(_ *Store, dir string) error { return os.WriteFile(dir, []byte("mine\n"), 0o666) }, nil, true},
		"a link": {func(_ *Store, dir string) error { return os.Symlink(t.TempDir(), dir) }, nil, true},
		"a file, the list lost": {
			func(st *Store, dir string) error {
				return errors.Join(os.Remove(list(st)), os.WriteFile(dir, nil, 0o666))
			},
			func(st *Store, dir string) error {
				return errors.Join(os.Remove(dir), os.WriteFile(list(st), was, 0o600))
			}, false,
		},
		"~ without rights": {
			func(st *Store, _ string) error {
				home := filepath.Join(st.Cfg.Data, "~")
				t.Cleanup(func() { _ = os.Chmod(home, 0o777) })
				return errors.Join(os.Mkdir(home, 0o777), os.Chmod(home, 0))
			},
			func(st *Store, _ string) error { return os.Chmod(filepath.Join(st.Cfg.Data, "~"), 0o777) }, false,
		},
		"the list can't be read": {
			func(st *Store, _ string) error {
				return errors.Join(os.Remove(list(st)), os.WriteFile(list(st), []byte("no line of it\n"), 0o666))
			},
			func(st *Store, _ string) error { return os.WriteFile(list(st), was, 0o600) }, false,
		},
		"the list is lost": {
			func(st *Store, _ string) error { return os.Remove(list(st)) },
			func(st *Store, _ string) error { return os.WriteFile(list(st), was, 0o600) }, false,
		},
		"the stores' folders can't be listed": {
			func(st *Store, _ string) error { return os.WriteFile(filepath.Join(st.Cfg.Data, "~"), nil, 0o666) },
			func(st *Store, _ string) error { return os.Remove(filepath.Join(st.Cfg.Data, "~")) }, false,
		},
	} {
		t.Run(name, func(t *testing.T) {
			st := makerStore(t)
			main := keyDir(st.Cfg.Data, "main")
			lostStoreMust(t, os.RemoveAll(main))
			if _, err := MakeSpaceRepo(main, "main", time.Now().Unix(), makeRepoRun(main)); err != nil {
				t.Fatal(err)
			}
			var err error
			if was, err = os.ReadFile(list(st)); err != nil {
				t.Fatal(err)
			}
			dir := keyDir(st.Cfg.Data, "plans")
			lostStoreMust(t, c.spoil(st, dir))
			if name == "~ without rights" {
				closedNoRights(t, filepath.Join(st.Cfg.Data, "~"))
			}
			git := closedGitLog(t)
			log := finishStderr(t, func() { makerTake(st) })
			if log == "" {
				t.Error("nothing in the log")
			}
			before := ""
			if _, err := os.Lstat(dir); err == nil {
				before = makerTree(t, dir)
			}

			why := st.closedErr("plans")
			if why == nil || st.absentErr("plans") != why { //nolint:errorlint // the very why
				t.Fatalf("plans closed: %v, absent: %v", why, st.absentErr("plans"))
			}
			if errors.Is(why, router.ErrNotOurs) != c.notOurs {
				t.Errorf("%v: known to be none of ours %v, want %v", why, !c.notOurs, c.notOurs)
			}
			if !strings.Contains(log, "closed, so that") || !strings.Contains(log, "plans") {
				t.Errorf("the log doesn't say what opens it again: %s", log)
			}
			for what, err := range closedReads(t, st) {
				if c.notOurs && what == "EachHistory, whole" {
					if err != nil {
						t.Errorf("%s: %v, want it told without plans", what, err)
					}
					continue
				}
				if err == nil || errors.Is(err, storage.ErrNotExist) || errors.Is(err, router.ErrNotMade) {
					t.Errorf("%s: %v, want why it is closed", what, err)
				}
			}
			for _, rel := range []string{"plans/p.md", "plans/new.md"} {
				if _, err := landText(t, st, rel, "# Ours\n"); !errors.Is(err, storage.ErrStoreAway) || strings.Contains(err.Error(), "plans") {
					t.Errorf("a write to %s: %v, want it refused in plain words", rel, err)
				}
			}
			if _, err := st.storeFor(storage.Landing{Also: []string{"plans/p.md"}}); err == nil || !strings.Contains(err.Error(), why.Error()) {
				t.Errorf("a landing's store: %v, want %v", err, why)
			}
			if err := st.SequenceHistoryRefused("plans"); !errors.Is(err, storage.ErrStoreAway) || strings.Contains(err.Error(), "plans") {
				t.Errorf("a sequence there: %v, want it refused in plain words", err)
			}
			if _, err := st.CloneRefs(t.Context(), "plans", io.Discard); !errors.Is(err, ErrCloneRefused) {
				t.Errorf("a clone: %v, want ErrCloneRefused", err)
			}
			if c.notOurs { // the room storage-max leaves is everybody's
				if _, err := st.UsedBytes(true); err != nil {
					t.Errorf("the wiki's size: %v", err)
				}
			}
			folders, err := st.StoreFolders()
			repos, err2 := st.Repositories()
			if err != nil || err2 != nil || !slices.Contains(folders, "plans") ||
				slices.ContainsFunc(repos, func(r Repository) bool { return r.Key == "plans" }) {
				t.Errorf("the parts %q, %v; the repositories %v, %v; want plans a part and no repository", folders, err, repos, err2)
			}
			st.KeepStoresMade()
			if !strings.Contains(name, "list lost") && name != "the list is lost" { // main's own line went with it
				if _, _, err := st.OpenPages(storage.NameRules{}).HistoryAt("main/p.md"); err != nil {
					t.Errorf("main's history: %v", err)
				}
			}
			if ran, err := os.ReadFile(git); err != nil || strings.Contains(string(ran), dir) {
				t.Errorf("git ran in plans (%v):\n%s", err, ran)
			}
			if _, err := os.Lstat(dir); err == nil && makerTree(t, dir) != before || err != nil && before != "" {
				t.Errorf("what was there changed (%v), before:\n%s", err, before)
			}

			if c.mend == nil {
				lostStoreMust(t, os.RemoveAll(dir))
			} else {
				lostStoreMust(t, c.mend(st, dir))
			}
			makerTake(st) // makes them, as KeepStoresMade said
			if err := st.closedErr("plans"); err != nil || !slices.Contains(takeFolderKeys(st), "plans") {
				t.Errorf("mended: closed %v, the stores %q", err, takeFolderKeys(st))
			}
			if _, err := landText(t, st, "plans/p.md", "# Ours\n"); err != nil {
				t.Errorf("mended, a write: %v", err)
			}
		})
	}
}

// closedNoRights: the test skipped where the folder dir, without rights, is
// read all the same (root).
func closedNoRights(t *testing.T, dir string) {
	t.Helper()
	if _, err := os.ReadDir(dir); err == nil {
		t.Skip("a folder without permissions is read here (root with CAP_DAC_OVERRIDE)")
	}
}

// A user's folder that can't be listed closes that user's stores alone, and
// makes nothing there: everybody else's are made, one signed up meanwhile
// too. Listed again, theirs are made as well.
func TestAUsersFolderThatCantBeListedClosesTheirsAlone(t *testing.T) {
	st := makerStore(t)
	carol := filepath.Join(st.Cfg.Data, "~", "carol")
	lostStoreMust(t, os.MkdirAll(carol, 0o777), os.Chmod(carol, 0))
	t.Cleanup(func() { _ = os.Chmod(carol, 0o777) })
	closedNoRights(t, carol)
	finishStderr(t, func() { makerTake(st); st.KeepStoresMade() })
	st.Settings().Users["newone"] = &User{Name: "newone"}
	finishStderr(t, func() { makerTake(st) })
	want := []storage.StoreKey{"dev", "plans", "~/alice/home", "~/alice/journal", "~/newone/home"}
	if made := makerMade(t, st); !slices.Equal(made, want) {
		t.Errorf("made %q, want %q", made, want)
	}
	if why := st.closedErr("~/carol/home"); why == nil || errors.Is(why, router.ErrNotOurs) || len(st.repos.closed) != 1 {
		t.Errorf("closed %v; want carol's home alone, as one that can't be told", st.repos.closed)
	}
	if err := os.Chmod(carol, 0o777); err != nil {
		t.Fatal(err)
	}
	makerTake(st)
	if made := makerMade(t, st); len(made) != len(want)+1 {
		t.Errorf("listed again: made %q", made)
	}
}

// Stores in the table whose user's folder can't be listed any more stay as
// they were, neither closed nor taken for lost; one its user no longer has
// leaves the table, and comes back closed, not lost, then with its history.
func TestAUsersFolderThatCantBeListedKeepsWhatWasThere(t *testing.T) {
	st := makerStore(t)
	st.KeepStoresMade()
	was, lines := makerMade(t, st), reposListOf(t, st)
	alice := filepath.Join(st.Cfg.Data, "~", "alice")
	lostStoreMust(t, os.Chmod(alice, 0))
	t.Cleanup(func() { _ = os.Chmod(alice, 0o777) })
	closedNoRights(t, alice)
	finishStderr(t, func() { makerTake(st) })
	if keys := takeFolderKeys(st); len(keys) != len(was)+1 || st.unopenableErr("~/alice/home") != nil || len(st.repos.closed) != 0 {
		t.Errorf("the stores %q (alice's home: %v), closed %v; want %q as before", keys, st.unopenableErr("~/alice/home"), st.repos.closed, was)
	}
	delete(st.Settings().Users, "alice")
	finishStderr(t, func() { makerTake(st) })
	if keys := takeFolderKeys(st); slices.Contains(keys, "~/alice/home") {
		t.Errorf("alice removed: the stores %q", keys)
	}
	st.Settings().Users["alice"] = &User{Name: "alice"}
	finishStderr(t, func() { makerTake(st) })
	if keys := takeFolderKeys(st); slices.Contains(keys, "~/alice/home") || st.closedErr("~/alice/home") == nil {
		t.Errorf("alice there again: the stores %q, her home closed: %v", keys, st.closedErr("~/alice/home"))
	}
	lostStoreMust(t, os.Chmod(alice, 0o777))
	makerTake(st)
	if made := makerMade(t, st); !slices.Equal(made, was) || !maps.Equal(reposListOf(t, st), lines) {
		t.Errorf("her folder there again: the stores %q, the list %v; want %q, %v, no history begun anew", made, reposListOf(t, st), was, lines)
	}
}

// A store on the list of those Zonewiki made, moved away by hand while its
// user was none, a file or a link in its place as they are there again: its
// history is ours and only away, so it is never passed over as another's
// (router.ErrNotOurs: a sign-up would get a name it holds).
func TestAFileInPlaceOfAStoreMadeHidesItsHistory(t *testing.T) {
	for name, put := range map[string]func(dir string) error{
		"a file": func(dir string) error { return os.WriteFile(dir, nil, 0o666) },
		"a link": func(dir string) error { return os.Symlink(t.TempDir(), dir) },
	} {
		st := makerStore(t)
		st.KeepStoresMade()
		home := filepath.Join(st.Cfg.Data, "~", "alice", "home")
		delete(st.Settings().Users, "alice")
		makerTake(st)
		lostStoreMust(t, os.Rename(home, filepath.Join(t.TempDir(), "home")), put(home))
		st.Settings().Users["alice"] = &User{Name: "alice"}
		finishStderr(t, func() { makerTake(st) })
		if why := st.closedErr("~/alice/home"); why == nil || errors.Is(why, router.ErrNotOurs) {
			t.Errorf("%s: closed: %v; want closed, its history as one that can't be told", name, why)
		}
	}
}

// A store not made yet holds nothing, and says so: its reads are not there,
// a page of it has no draft, and the listings of the whole wiki go on
// without it (one home not made breaks nobody's). It is no part of the wiki.
// A page's name in it is refused, and so is a landing's store, not as no
// one's; nothing is made. One no space or user lists is no one's.
func TestAStoreNotMadeYetIsEmptyAndTakesNoWrite(t *testing.T) {
	st := makerStore(t)
	if log := finishStderr(t, func() { makerTake(st) }); log != "" {
		t.Errorf("a store not made yet is said in the log: %s", log)
	}
	for what, err := range closedReads(t, st) {
		switch {
		case what == "Draft" || strings.Contains(what, "whole") || strings.Contains(what, "in it"):
			if err != nil {
				t.Errorf("%s: %v", what, err)
			}
		case what == "PagePath":
			if !errors.Is(err, router.ErrNotMade) || errors.Is(err, storage.ErrNotExist) {
				t.Errorf("%s: %v, want ErrNotMade", what, err)
			}
		case strings.HasPrefix(what, "Files.List") || what == "Taken":
			if err != nil && !errors.Is(err, storage.ErrNotExist) {
				t.Errorf("%s: %v", what, err)
			}
		default:
			if !errors.Is(err, storage.ErrNotExist) {
				t.Errorf("%s: %v, want ErrNotExist", what, err)
			}
		}
	}
	for _, key := range makerAll {
		if _, err := st.storeFor(storage.Landing{Also: []string{string(key) + "/p.md"}}); !errors.Is(err, router.ErrNotMade) || errors.Is(err, storage.ErrBadName) {
			t.Errorf("a landing's store %s: %v, want ErrNotMade", key, err)
		}
	}
	if folders, err := st.StoreFolders(); err != nil || !slices.Equal(folders, []string{"main"}) {
		t.Errorf("the parts %q, %v; want main alone", folders, err)
	}
	for _, key := range []storage.StoreKey{"ops", "~/bob/home", "~/alice/notes"} {
		if err := st.absentErr(key); err != nil {
			t.Errorf("%s, on no list: %v", key, err)
		}
		if _, err := st.Draft(string(key) + "/p.md"); err == nil {
			t.Errorf("Draft in %s, on no list: no error", key)
		}
	}
	makerNothing(t, st)

	off := takeFolderStore(t, "3\n", true, "main/.git")
	if err := off.TakeFolder(off.Cfg); err == nil {
		t.Fatal("format 3 taken")
	}
	if err := off.absentErr("plans"); err == nil || errors.Is(err, router.ErrNotMade) || errors.Is(err, storage.ErrNotExist) {
		t.Errorf("under a table that refuses: %v, want its error", err)
	}
}

// A space deleted for good or moved to a private one is no one's: its name
// is not there, neither closed nor to be made, whatever lies at its place.
func TestASpaceGoneIsNotClosed(t *testing.T) {
	t.Parallel()
	st := makerStore(t)
	makerFile(t, st, "plans", "ended = erased\n")
	lostStoreMust(t, os.WriteFile(keyDir(st.Cfg.Data, "plans"), nil, 0o666))
	makerTake(st)
	if why := st.absentErr("plans"); why != nil {
		t.Errorf("plans, deleted for good: %v", why)
	}
}

// Where the registry can't tell whether a store is listed (the spaces'
// files not read, a user's that can't be listed), that is the error of its
// reads, its draft and its page's path: never "not there" nor "not made".
func TestARegistryThatCantTellIsNeverNotThere(t *testing.T) {
	t.Parallel()
	st := makerStore(t)
	good := st.Settings()
	pages := st.OpenPages(storage.NameRules{Page: func(string) bool { return true }})
	check := func(what, slug string) {
		t.Helper()
		_, path := pages.PagePath(t.Context(), slug)
		_, stat := pages.Stat(t.Context(), slug)
		_, draft := st.Draft(slug + ".md")
		for how, err := range map[string]error{"PagePath": path, "Stat": stat, "Draft": draft} {
			if err == nil || errors.Is(err, storage.ErrNotExist) || errors.Is(err, router.ErrNotMade) {
				t.Errorf("%s: %s of %s: %v, want the registry's error", what, how, slug, err)
			}
		}
	}
	st.Current.Store(&Settings{Users: map[string]*User{"alice": {Name: "alice"}}})
	check("the spaces' files not read", "plans/p")
	alice := filepath.Join(st.StatePath(people.SpaceFilesDir), "~alice")
	lostStoreMust(t, os.Chmod(alice, 0))
	t.Cleanup(func() { _ = os.Chmod(alice, 0o777) })
	if _, err := os.ReadDir(alice); err == nil {
		t.Skip("a folder without permissions is read here (root with CAP_DAC_OVERRIDE)")
	}
	st.Current.Store(good.WithSpaceBook(people.LoadSpaceBook(st.StatePath(people.SpaceFilesDir), good.Spaces())))
	check("alice's spaces' files can't be listed", "~/alice/somename/p")
	makerNothing(t, st)
}

// unmadeWay: nil where nothing is at a store's place or on the way; an
// error for a file, a folder or a link at the place, for a link or a file on
// the way, for a way that can't be looked at and a wiki's folder that isn't
// there: never fs.ErrNotExist, nothing made through a link.
func TestTheWayOfAStoreNotMade(t *testing.T) {
	t.Parallel()
	elsewhere := t.TempDir()
	for name, c := range map[string]struct {
		key storage.StoreKey
		put func(data string) error
	}{
		"a file at the place":   {"plans", func(data string) error { return os.WriteFile(filepath.Join(data, "plans"), nil, 0o666) }},
		"a folder at the place": {"plans", func(data string) error { return os.Mkdir(filepath.Join(data, "plans"), 0o777) }},
		"a link at the place":   {"plans", func(data string) error { return os.Symlink(elsewhere, filepath.Join(data, "plans")) }},
		"a link at ~":           {"~/carol/home", func(data string) error { return os.Symlink(elsewhere, filepath.Join(data, "~")) }},
		"a file on the way":     {"~/carol/home", func(data string) error { return os.WriteFile(filepath.Join(data, "~"), nil, 0o666) }},
		"the folder gone":       {"plans", os.Remove},
		"~ without rights": {"~/carol/home", func(data string) error {
			home := filepath.Join(data, "~")
			t.Cleanup(func() { _ = os.Chmod(home, 0o777) })
			return errors.Join(os.Mkdir(home, 0o777), os.Chmod(home, 0))
		}},
	} {
		data := t.TempDir()
		if err := unmadeWay(data, c.key); err != nil {
			t.Errorf("%s, before: %v", name, err)
		}
		lostStoreMust(t, c.put(data))
		if _, err := os.ReadDir(filepath.Join(data, "~")); name == "~ without rights" && err == nil {
			continue // root looks past the rights
		}
		if err := unmadeWay(data, c.key); err == nil || errors.Is(err, fs.ErrNotExist) {
			t.Errorf("%s: %v, want an error", name, err)
		}
	}
	if es, err := os.ReadDir(elsewhere); err != nil || len(es) != 0 {
		t.Errorf("through the link: %v, %v", es, err)
	}
}
