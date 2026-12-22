package store

import (
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
	"zonewiki/internal/router"
	"zonewiki/internal/storage"
)

// heldWiki: a format-4 wiki with dev/p.md in dev, made by its first
// write, main and the private journal not made, and its pages as a
// reader holds them.
func heldWiki(t *testing.T) (*Store, Pages) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	st := takeFolderStore(t, "4\n", true)
	if err := takeFolderScan(t, st); err != nil {
		t.Fatal(err)
	}
	every := func(string) bool { return true }
	held := st.OpenPages(storage.NameRules{Page: every, File: every})
	if _, err := firstWriteLand(t, st, "dev/p.md", "# p\n"); err != nil {
		t.Fatal(err)
	}
	return st, held
}

// heldMove: the store old moved to new as a space's move does it, its
// repository handed over, the stores then read again; between is what is
// done between the rename and the handing over.
func heldMove(t *testing.T, st *Store, old, new storage.StoreKey, between func()) {
	t.Helper()
	if err := st.renameSpaceFolder(old, new); err != nil {
		t.Fatal(err)
	}
	if err := renameRepo(st.Cfg.Data, old, new); err != nil {
		t.Fatal(err)
	}
	between()
	if err := st.HandOverRepo(old, new); err != nil {
		t.Fatal(err)
	}
	heldScan(t, st)
}

func heldScan(t *testing.T, st *Store) {
	t.Helper()
	if _, err := st.scanStores(); err != nil {
		t.Fatal(err)
	}
}

// A store made on its first write while a walk runs on pages opened
// before: the walk ends without an error, and the same pages have the
// new store's page in their next call.
func TestHeldPagesAcrossAFirstWrite(t *testing.T) {
	st, held := heldWiki(t)
	made := false
	err := held.EachHistory(storage.LogAsk{In: storage.Whole()}, func(router.Key, storage.History) error {
		if made {
			return nil
		}
		made = true
		_, err := firstWriteLand(t, st, "~/alice/journal/new.md", "# new\n")
		return err
	})
	if !made || err != nil {
		t.Fatalf("EachHistory while the journal is made: %v", err)
	}
	if text, _, err := held.Read(t.Context(), "~/alice/journal/new"); err != nil || text != "# new\n" {
		t.Errorf("Read of the new store's page on the held pages: %q, %v", text, err)
	}
}

// A sequence whose upload is read through Files taken before lands,
// though its first write makes the store it goes into.
func TestSequenceUploadIntoAStoreNotMade(t *testing.T) {
	st, held := heldWiki(t)
	up := sequenceUpload("dev/_uploads/a.png")
	if _, err := st.LandWrites(t.Context(), Landing{User: "alice", Message: "Up", AsksNoRoom: true, Writes: []storage.Write{up}}); err != nil {
		t.Fatal(err)
	}
	files := held.Files()
	to := storage.Write{Rel: "~/alice/journal/_uploads/a.png", Size: up.Size, Body: func(w io.Writer) error {
		f, err := files.Open(t.Context(), up.Rel)
		if err != nil {
			return err
		}
		defer f.Close()
		_, err = io.Copy(w, f)
		return err
	}}
	if _, err := st.LandSequence(t.Context(), Landing{User: "alice", AsksNoRoom: true, Writes: []storage.Write{{Rel: up.Rel}, to}}, sequenceSays(SequenceMove)); err != nil {
		t.Fatalf("the sequence into a store not made: %v", err)
	}
	if b, err := os.ReadFile(filepath.Join(st.Cfg.Data, "~", "alice", "journal", "_uploads", "a.png")); err != nil || string(b) != "png" {
		t.Errorf("the upload in the journal: %q, %v", b, err)
	}
}

// A store read before that a rescan finds without its repository is
// refused on pages held, never served from what was opened, nor "not
// there"; its listing too.
func TestHeldPagesUnopenableAfterARescan(t *testing.T) {
	st, held := heldWiki(t)
	if _, _, err := held.Read(t.Context(), "dev/p"); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(filepath.Join(st.Cfg.Data, "dev", ".git")); err != nil {
		t.Fatal(err)
	}
	heldScan(t, st)
	if text, _, err := held.Read(t.Context(), "dev/p"); err == nil || errors.Is(err, storage.ErrNotExist) || text != "" {
		t.Errorf("Read of a store without its repository: %q, %v; want refused, not \"not there\"", text, err)
	}
	if err := held.Names(t.Context(), storage.Whole(), func(string) bool { return true }); err == nil {
		t.Error("Names over a store without its repository: no error")
	}
}

// A store moved away and back while a walk runs is an error of the
// walk, whose list may lack what moved meanwhile.
func TestHeldPagesStoreAwayAndBackInAWalk(t *testing.T) {
	st, held := heldWiki(t)
	if _, err := firstWriteLand(t, st, "dev/q.md", "# q\n"); err != nil {
		t.Fatal(err)
	}
	moved := false
	err := held.Names(t.Context(), storage.Whole(), func(string) bool {
		if !moved {
			moved = true
			heldMove(t, st, "dev", spaceRenameJournal, func() {})
			heldMove(t, st, spaceRenameJournal, "dev", func() {})
		}
		return true
	})
	if keys := takeFolderKeys(st); !moved || !slices.Contains(keys, "dev") {
		t.Fatalf("dev not back: %v", keys)
	}
	if !errors.Is(err, router.ErrGone) {
		t.Errorf("Names while dev goes and comes back: %v, want router.ErrGone", err)
	}
}

// Pages held across a store's move away and back, and across one whose
// new key a scan put in the table before the repository was handed over,
// name the writer of a draft noted since: they never read the notes of
// the repository before.
func TestHeldPagesDraftsAfterAMove(t *testing.T) {
	st, held := heldWiki(t)
	writer := func(what string, key storage.StoreKey) {
		t.Helper()
		p := filepath.Join(keyDir(st.Cfg.Data, key), "p.md")
		if err := os.WriteFile(p, []byte("# p, edited\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		st.NoteDraft(p, "carol")
		h, err := held.HistoryOf(key)
		if err != nil {
			t.Fatalf("%s: %v", what, err)
		}
		us, err := h.Unversioned(t.Context(), storage.UnversionedAsk{In: storage.Whole()})
		if err != nil || len(us) != 1 || !slices.Equal(us[0].Writers, []string{"carol"}) {
			t.Errorf("%s: Unversioned %+v, %v; want carol's p", what, us, err)
		}
	}
	read := func(slug string) {
		t.Helper()
		if _, _, err := held.Read(t.Context(), slug); err != nil {
			t.Fatal(err)
		}
	}
	read("dev/p")
	heldMove(t, st, "dev", spaceRenameJournal, func() {
		heldScan(t, st)
		read(string(spaceRenameJournal) + "/p")
	})
	writer("the new key scanned before the hand-over", spaceRenameJournal)
	heldMove(t, st, spaceRenameJournal, "dev", func() {})
	writer("away and back", "dev")
}

// A handing over marks both its keys anew where they are in the table,
// old's too until a scan drops it (one may fail, and keep it), and no
// other: what the router opened on old's entry isn't asked again.
func TestHandOverRepoMarksItsKeysAnew(t *testing.T) {
	st, _ := heldWiki(t)
	for _, rel := range []string{"main/p.md", "~/alice/journal/p.md"} {
		if _, err := firstWriteLand(t, st, rel, "# p\n"); err != nil {
			t.Fatal(err)
		}
	}
	marks := func() map[storage.StoreKey]uint64 {
		ls, err := st.listedStores()
		if err != nil {
			t.Fatal(err)
		}
		m := map[storage.StoreKey]uint64{}
		for _, l := range ls {
			m[l.Key] = l.Mark
		}
		return m
	}
	before := marks()
	if err := st.HandOverRepo("dev", spaceRenameJournal); err != nil {
		t.Fatal(err)
	}
	after := marks()
	if len(after) != 3 || after["main"] != before["main"] || after["dev"] == before["dev"] || after[spaceRenameJournal] == before[spaceRenameJournal] {
		t.Errorf("marks %v, before %v; want dev's and the journal's new, main's kept", after, before)
	}
}

// A landing whose store leaves the wiki after it was told its store is
// refused, nothing written, and not as "not there".
func TestLandingStoreLeavesBeforeItsLander(t *testing.T) {
	st, _ := heldWiki(t)
	l := Landing{User: "alice", Message: "Write", Writes: []storage.Write{routedText("dev/late.md", "x\n")}}
	key, err := st.landingStore(&l, l.storage())
	if err != nil || key != "dev" {
		t.Fatalf("landingStore: %q, %v", key, err)
	}
	heldMove(t, st, "dev", spaceRenameJournal, func() {})
	if ld, err := st.lander(&l, key); ld != nil || !errors.Is(err, router.ErrGone) || errors.Is(err, storage.ErrNotExist) {
		t.Errorf("lander of a store that left: %v, %v; want router.ErrGone", ld, err)
	}
}

// A table that refuses fails the calls of pages held with why, never as
// a wiki without stores.
func TestHeldPagesOnARefusingTable(t *testing.T) {
	st, held := heldWiki(t)
	why := errors.New("the table refuses")
	st.repos.Lock()
	st.repos.refused = why
	st.repos.Unlock()
	if _, _, err := held.Read(t.Context(), "dev/p"); err == nil || errors.Is(err, storage.ErrNotExist) {
		t.Errorf("Read: %v, want the table's why", err)
	}
	if err := held.Names(t.Context(), storage.Whole(), func(string) bool { return true }); !errors.Is(err, why) {
		t.Errorf("Names: %v, want the table's why", err)
	}
	if taken, err := held.Taken(t.Context(), "dev/x"); taken || !errors.Is(err, why) {
		t.Errorf("Taken: %v, %v, want the table's why", taken, err)
	}
	for _, key := range held.Keys() {
		if _, err := held.HistoryOf(key); !errors.Is(err, why) {
			t.Errorf("HistoryOf(%q), of Keys: %v, want the table's why", key, err)
		}
	}
}

// Pages held while the wiki is kept in other stores (setLayout), or its
// folder is taken again (TakeFolder), are closed over the stores they
// had: their list is told before the table changes, never the emptied
// one, which would read as a wiki without pages, nor the refusing one.
func TestHeldPagesClosedBeforeTheTableChanges(t *testing.T) {
	for name, change := range map[string]func(t *testing.T, st *Store){
		"setLayout": func(_ *testing.T, st *Store) { st.SplitStores(st.Layout(), nil) },
		"TakeFolder": func(t *testing.T, st *Store) {
			if err := st.TakeFolder(st.Cfg); err != nil {
				t.Fatal(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			st, held := heldWiki(t)
			change(t, st)
			if err := held.Names(t.Context(), storage.Whole(), func(string) bool { return true }); !errors.Is(err, router.ErrClosed) {
				t.Errorf("Names on pages held: %v, want router.ErrClosed", err)
			}
			if keys := held.Keys(); !slices.Equal(keys, []storage.StoreKey{"dev"}) {
				t.Errorf("Keys of pages held: %q, want dev, as before", keys)
			}
		})
	}
}
