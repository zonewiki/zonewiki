package store

// What a deletion for good asks of the store beside its folder and rows:
// the spaces' files in effect at once, its folder no lost store, its folder
// shown where its record is lost.

import (
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/people"
)

// spaceSwapNow: SwapSpacesNow as a deletion calls it.
func spaceSwapNow(st *Store) error {
	st.ReloadMu.Lock()
	rest, err := st.SwapSpacesNow()
	st.ReloadMu.Unlock()
	rest()
	return err
}

// SwapSpacesNow puts the change waiting for a request in flight in effect
// now, with the spaces' files as they are, and the request's end puts
// nothing back: not a deleted space's file the change was read with.
func TestSwapSpacesNowTakesTheWaitingChange(t *testing.T) {
	st := firstWriteStore(t, true)
	if st.Settings().Spaces().Space("dev") == nil {
		t.Fatal("dev has no file")
	}
	st.BeginRequest()
	users := maps.Clone(st.Settings().Users)
	users["dave"] = &User{Name: "dave"}
	st.BetweenRequests(st.Settings().WithUsers(users))
	must(0, os.WriteFile(st.StatePath(people.SpaceFilesDir, "dev"), []byte("ended = erased\nlists = todo\n"), 0o600))
	if err := spaceSwapNow(st); err != nil {
		t.Fatal(err)
	}
	now := st.Settings()
	if now.Users["dave"] == nil || st.LatestSettings() != now || !now.Spaces().Space("dev").Erased {
		t.Error("the waiting change, or the space's file, isn't in effect")
	}
	st.EndRequest()
	if st.Settings() != now {
		t.Error("the request's end put the change waiting in effect")
	}
}

// SwapSpacesNow returns the error of the stores' reading, where the list of
// the repositories can't be read, and without settings.
func TestSwapSpacesNowSaysAFailedScan(t *testing.T) {
	st := firstWriteStore(t, true)
	if err := spaceSwapNow(st); err != nil {
		t.Errorf("the list whole: %v", err)
	}
	must(0, os.WriteFile(reposListPath(st.Cfg.Data), []byte("dev\n"), 0o600))
	if err := spaceSwapNow(st); err == nil {
		t.Error("a list that can't be read passed over")
	}
	st = firstWriteStore(t, true)
	st.Current.Store(nil)
	if err := spaceSwapNow(st); err == nil {
		t.Error("no settings passed over")
	}
}

// A stop with the tombstone written, the folder gone and its line back on
// the list of the repositories: no store that is lost, where a closed
// space's is.
func TestACutOffErasesTombstoneAwaitsNoStore(t *testing.T) {
	st, _ := spaceEraseWiki(t)
	for text, want := range map[string]bool{"title = Dev\nended = yes\n": true, "ended = erased\nlists = todo\n": false} {
		must(0, os.RemoveAll(filepath.Join(st.Cfg.Data, "dev")))
		must(0, os.WriteFile(st.StatePath(people.SpaceFilesDir, "dev"), []byte(text), 0o600))
		s := st.Settings().WithSpaceBook(people.LoadSpaceBook(st.StatePath(people.SpaceFilesDir), nil))
		if awaited, err := storeAwaited(s, "dev"); err != nil || awaited != want {
			t.Errorf("%q: awaited %v, %v", text, awaited, err)
		}
	}
	if err := spaceSwapNow(st); err != nil {
		t.Errorf("the stores read beside it: %v", err)
	}
}

// With the list of the repositories lost a space without a folder isn't
// taken for one never written in: its folder may be away.
func TestALostListOfRepositoriesDeletesNoSpaceWithoutAFolder(t *testing.T) {
	st, _ := spaceEraseWiki(t)
	must(0, os.Remove(reposListPath(st.Cfg.Data)))
	if _, err := st.WriteSpaceIntent(spaceEraseOf(spaceEraseJournal)); err == nil || !strings.Contains(err.Error(), "lacks even the main space's") {
		t.Errorf("answers %v", err)
	}
}

// An empty objects/info/alternates borrows nothing; one with a line does,
// and so does an empty link to one.
func TestAnEmptyAlternatesBorrowsNothing(t *testing.T) {
	st, _ := spaceEraseWiki(t)
	gd := filepath.Join(st.Cfg.Data, "dev", ".git")
	at := filepath.Join(gd, "objects", "info", "alternates")
	must(0, os.MkdirAll(filepath.Dir(at), 0o700))
	for text, want := range map[string]bool{"": true, "/elsewhere\n": false} {
		must(0, os.WriteFile(at, []byte(text), 0o600))
		if err := cloneOwnObjects(st.Cfg.Data, gd); (err == nil) != want {
			t.Errorf("%q: %v", text, err)
		}
	}
	must(0, os.WriteFile(at, nil, 0o600))
	http := filepath.Join(filepath.Dir(at), "http-alternates")
	must(0, os.WriteFile(http, []byte("https://elsewhere/\n"), 0o600))
	if err := cloneOwnObjects(st.Cfg.Data, gd); err == nil {
		t.Error("beside an empty one, http-alternates isn't looked at")
	}
	must(0, os.Remove(http))
	must(0, os.Remove(at))
	must(0, os.Symlink(os.DevNull, at))
	if err := cloneOwnObjects(st.Cfg.Data, gd); err == nil {
		t.Error("a link passes")
	}
}

// The folder of a deleted space whose intent.json is lost is told by its
// id; an intent in place, one without a folder and a stray file aren't.
func TestLostErasures(t *testing.T) {
	st, _ := spaceEraseWiki(t)
	if lost, err := st.LostErasures(); err != nil || len(lost) > 0 {
		t.Errorf("no folder: %+v, %v", lost, err)
	}
	si := spaceEraseWritten(t, st, "dev")
	must(0, st.EraseSpaceStore(si.ID))
	must(0, os.Mkdir(st.StatePath(sequencesFolder, "empty"), 0o700))
	must(0, os.WriteFile(st.StatePath(sequencesFolder, "stray"), nil, 0o600))
	if lost, err := st.LostErasures(); err != nil || len(lost) > 0 {
		t.Errorf("with its intent: %+v, %v", lost, err)
	}
	must(0, os.Remove(st.StatePath(sequencesFolder, si.ID, "intent.json")))
	if lost, err := st.LostErasures(); err != nil || len(lost) != 1 || lost[0].ID != si.ID || !lost[0].Lost {
		t.Errorf("lost: %+v, %v", lost, err)
	}
	must(0, os.RemoveAll(st.StatePath(sequencesFolder)))
	must(0, os.WriteFile(st.StatePath(sequencesFolder), nil, 0o600))
	if lost, err := st.LostErasures(); err == nil {
		t.Errorf("not to be listed: %+v", lost)
	}
}

// The list of the repositories lost and the space's folder away once the
// deletion is open: it isn't finished, as the folder may come back; with
// both back it is.
func TestALostListOfRepositoriesFinishesNoDeletion(t *testing.T) {
	st, _ := spaceEraseWiki(t)
	si := spaceEraseWritten(t, st, "dev")
	list, dev, away := reposListPath(st.Cfg.Data), filepath.Join(st.Cfg.Data, "dev"), filepath.Join(t.TempDir(), "dev")
	whole := must(os.ReadFile(list))
	must(0, errors.Join(os.Remove(list), os.Rename(dev, away)))
	if err := st.EraseSpaceStore(si.ID); err == nil || !strings.Contains(err.Error(), "lacks even the main space's") {
		t.Errorf("answers %v", err)
	}
	must(0, errors.Join(os.WriteFile(list, whole, 0o600), os.Rename(away, dev)))
	if err := st.EraseSpaceStore(si.ID); err != nil || spaceEraseThere(dev) {
		t.Errorf("with both back: %v", err)
	}
}

// SwapGoingNow puts the change waiting for a request in flight in effect
// with its stores: a user added by hand while a deletion runs has the home
// the wiki keeps of theirs, not only their name.
func TestSwapGoingNowReadsTheStoresOfTheWaitingChange(t *testing.T) {
	st := firstWriteStore(t, true)
	if _, err := firstWriteLand(t, st, "~/alice/home/p.md", "# p\n"); err != nil {
		t.Fatal(err)
	}
	with, without := st.Settings(), maps.Clone(st.Settings().Users)
	delete(without, "alice")
	if _, err := st.StartStores(with.WithUsers(without)); err != nil {
		t.Fatal(err)
	}
	has := func() bool { return slices.Contains(must(st.storeKeys()), "~/alice/home") }
	if has() {
		t.Fatal("no user's home is a store")
	}
	st.BeginRequest()
	defer st.EndRequest()
	st.BetweenRequests(with)
	st.ReloadMu.Lock()
	rest := st.SwapGoingNow()
	st.ReloadMu.Unlock()
	rest()
	if st.Settings().Users["alice"] == nil || !has() {
		t.Errorf("alice in effect %v, her home a store %v", st.Settings().Users["alice"] != nil, has())
	}
}
