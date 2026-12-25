package access

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/modetest"
	"zonewiki/internal/people"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
)

// unmadeNamedAccess: a wiki in format 4 taken and scanned with no store
// made: the space ops made (its file written), the users alice and bob,
// git on. Skipped where the wiki is kept in another store.
func unmadeNamedAccess(t *testing.T) *Access {
	t.Helper()
	accessOnDiskOnly(t, "the stores of format 4 are folders on disk")
	ac := testAccess(t, nil)
	writeSpace(t, ac, "ops", "title = Ops\n")
	ac.Settings().Users = map[string]*people.User{"alice": {Name: "alice"}, "bob": {Name: "bob"}}
	mustDo(t, os.WriteFile(filepath.Join(ac.Cfg.Data, store.FormatFileName), []byte("4\n"), 0o666))
	mustDo(t, ac.TakeFolder(ac.Cfg))
	storetest.StartUnmade(t, ac.Store, ac.Settings())
	return ac
}

// A page in a listed space or a listed user's home whose store isn't made
// yet has no name (PageNamed, SafePath, PagePathKey), and who sees the place
// is told that it couldn't be judged, not that no page can be there; reads
// find nothing there. A store no list names (a space with no file, a user
// not in the settings) has none either.
func TestUnmadeStoresPageUnjudged(t *testing.T) {
	ac := unmadeNamedAccess(t)
	ctx := context.Background()
	for slug, who := range map[string]string{"~/bob/home/x": "bob", "~/alice/home/x": "alice"} {
		if ac.PageNamed(slug) || ac.SafePath(slug) != "" || ac.PagePathKey(slug) != "" {
			t.Errorf("%s, its store not made: named", slug)
		}
		if n := ac.NameFor(AsUser(who), slug); n != NameUnjudged {
			t.Errorf("%s for %s: %v, want NameUnjudged", slug, who, n)
		}
	}
	if n := ac.NameFor(AsUser("alice"), "~/bob/home/x"); n != NameUnseen {
		t.Errorf("bob's home for alice: %v, want NameUnseen", n)
	}
	for _, slug := range []string{"ops/p", "~/bob/home/x"} {
		if _, _, err := ac.wikiPages().Read(ctx, slug); !errors.Is(err, storage.ErrNotExist) {
			t.Errorf("Read(%s): %v, want ErrNotExist", slug, err)
		}
		if _, err := ac.wikiPages().Stat(ctx, slug); !errors.Is(err, storage.ErrNotExist) {
			t.Errorf("Stat(%s): %v, want ErrNotExist", slug, err)
		}
	}
	for _, slug := range []string{"junk/p", "~/carol/home/x", "~/bob/notes/x"} {
		if ac.PageNamed(slug) || ac.SafePath(slug) != "" || ac.PagePathKey(slug) != "" {
			t.Errorf("%s, no list's: named", slug)
		}
	}
}

// alice's home closed, another's repository in its folder: it is a part of
// the wiki whose listing failed, which alice is told of and bob isn't. Her
// clone of it is let through to the store, which refuses it with why; to bob
// it isn't there, as a store on no list.
func TestAClosedStoreIsAPartUnread(t *testing.T) {
	ac := unmadeNamedAccess(t)
	mustDo(t, os.MkdirAll(filepath.Join(ac.Cfg.Data, "~", "alice", "home", ".git"), 0o777))
	storetest.ReadAgain(ac.Store)
	left, err := ac.ByParts(context.Background(), func(in storage.Scope, _ string) error {
		return ac.wikiPages().Names(context.Background(), in, func(string) bool { return true })
	})
	if err != nil || !left.Failed("~/alice/home/x") || !left.SeenBy(AsUser("alice")) || left.SeenBy(AsUser("bob")) {
		t.Errorf("left out %q, %v; told alice %v, bob %v", left.FailedParts(), err, left.SeenBy(AsUser("alice")), left.SeenBy(AsUser("bob")))
	}
	ac.Settings().Clone = true
	if got, _, err := ac.Clone(context.Background(), AsUser("alice"), "~/alice/home", nil, nil, io.Discard); got.Verdict != Clones || !errors.Is(err, store.ErrCloneRefused) {
		t.Errorf("alice's clone: %+v, %v; want ErrCloneRefused", got, err)
	}
	for _, key := range []storage.StoreKey{"~/alice/home", "~/ghost/home"} {
		if got, _, err := ac.Clone(context.Background(), AsUser("bob"), key, nil, nil, io.Discard); got != (CloneAnswer{}) || err != nil {
			t.Errorf("bob's clone of %s: %+v, %v; want none there", key, got, err)
		}
	}
}

// closedHere: the store key's place in ac's wiki holding another's
// repository, or, unlisted, its folder's parent one that can't be listed.
func closedHere(t *testing.T, ac *Access, key string, unlisted bool) {
	t.Helper()
	dir := filepath.Join(ac.Cfg.Data, filepath.FromSlash(key))
	if _, err := os.Lstat(dir); err == nil {
		storetest.Unmade(t, ac.Store, key)
	}
	if !unlisted {
		mustDo(t, os.MkdirAll(filepath.Join(dir, ".git"), 0o777))
	} else {
		parent := filepath.Dir(dir)
		mustDo(t, os.MkdirAll(parent, 0o777))
		mustDo(t, os.Chmod(parent, 0))
		t.Cleanup(func() { _ = os.Chmod(parent, 0o777) })
		if _, err := os.ReadDir(parent); err == nil {
			t.Skip("a folder without permissions is read here (root)")
		}
	}
	storetest.ReadAgain(ac.Store)
	parts, err := ac.EveryPart()
	if err != nil || !slices.Contains(parts, key) || slices.Contains(ac.HistoryKeys(), storage.StoreKey(key)) {
		t.Fatalf("%s isn't closed: the parts %q (%v), the stores %q", key, parts, err, ac.HistoryKeys())
	}
}

// The history of the whole wiki (whose name is a commit's?) is told without
// a closed store that never had any; one of which that can't be told makes
// the answer "it has". Of the closed place itself it always is.
func TestTheWholeWikisHistoryIsToldWithoutAnothersRepository(t *testing.T) {
	byName := storage.LogAsk{In: storage.Whole(), Author: "newname"}
	for _, unlisted := range []bool{false, true} {
		ac := unmadeNamedAccess(t)
		storetest.GitOn(t, ac.Store)
		if ac.HistoryHas(byName) {
			t.Fatal("a history before anything is there")
		}
		closedHere(t, ac, "~/bob/home", unlisted)
		if got := ac.HistoryHas(byName); got != unlisted {
			t.Errorf("can't be listed %v: a version by newname: %v, want %v", unlisted, got, unlisted)
		}
		if !ac.FolderHasHistory("~/bob") || !ac.FolderHasHistory("~/bob/home") {
			t.Errorf("can't be listed %v: no history in the closed place", unlisted)
		}
	}
}

// A closed store hides no list's name that wasn't hidden, and shows none
// that was: its registry is looked for on the disk, and a closed home stops
// nobody from reading the spaces' names. Nor does one hold up whose files a
// task's folder has.
func TestAClosedStoreHidesNoListNameMore(t *testing.T) {
	for _, key := range []string{"ops", "~/bob/home"} {
		ac := unmadeNamedAccess(t)
		closedHere(t, ac, key, false)
		if key == "ops" {
			mustDo(t, os.MkdirAll(filepath.Join(ac.Cfg.Data, "ops", "_tasks"), 0o777))
			mustDo(t, os.WriteFile(filepath.Join(ac.Cfg.Data, "ops", "_tasks", "lists.json"), []byte(`{"lists": [{"name": "newplan"}]}`+"\n"), 0o666))
		}
		if got := ac.HideCommitNames(AsUser("alice"), hidePrivateNamesCommit, "Create list #zork", nil); got != "Create list #zork" {
			t.Errorf("%s closed: %q", key, got)
		}
		if got := ac.HideCommitNames(AsUser("alice"), hidePrivateNamesCommit, "Rename #newplan to x", nil); key == "ops" && strings.Contains(got, "newplan") {
			t.Errorf("%s closed: its list is named: %q", key, got)
		}
		if held, err := ac.TaskFolderHolds("0b8f3c52-1111-4222-8333-444455556666"); held || err != nil {
			t.Errorf("%s closed: a new task's folder held %v, %v", key, held, err)
		}
	}
}

// Ending a space or removing a place whose store is closed is refused for
// what lies there, by this check alone.
func TestAPlaceLeftIsRefusedWhereItsStoreIsClosed(t *testing.T) {
	ac := unmadeNamedAccess(t)
	if err := ac.PlaceLeftRefused("ops"); err != nil {
		t.Fatalf("not closed: %v", err)
	}
	closedHere(t, ac, "ops", false)
	if err := ac.PlaceLeftRefused("ops"); err == nil {
		t.Error("ops, another's repository at its place: not refused")
	}
}

// bob's private space, ended, whose store is closed: where that can't be
// told, neither can the ids of its tasks, never read as none (a task put
// back or imported could take one of theirs); another's repository there
// holds none, and holds nobody up.
func TestAnEndedSpaceThatCantBeToldHoldsTaskIds(t *testing.T) {
	const key = "~/bob/journal"
	for _, cantTell := range []bool{false, true} {
		ac := unmadeNamedAccess(t)
		writeSpaceFile(t, ac, "~bob/journal", "title = Journal\nended = yes\n")
		storetest.Unmade(t, ac.Store, key)
		dir := filepath.Join(ac.Cfg.Data, filepath.FromSlash(key))
		mustDo(t, os.MkdirAll(filepath.Join(dir, ".git"), 0o777))
		if cantTell {
			if !modetest.FolderModeHolds(t) {
				t.Skip("a folder's mode holds back nobody here")
			}
			mustDo(t, os.Chmod(dir, 0))
			t.Cleanup(func() { _ = os.Chmod(dir, 0o777) })
		}
		storetest.ReadAgain(ac.Store)
		if parts, err := ac.EveryPart(); err != nil || !slices.Contains(parts, key) || slices.Contains(ac.HistoryKeys(), storage.StoreKey(key)) {
			t.Fatalf("%s isn't closed: the parts %q (%v), the stores %q", key, parts, err, ac.HistoryKeys())
		}
		if ids, err := ac.TaskFiles.IDsLocked(); (err != nil) != cantTell {
			t.Errorf("can't be told %v: the ids taken %v, %v", cantTell, ids, err)
		}
	}
}
