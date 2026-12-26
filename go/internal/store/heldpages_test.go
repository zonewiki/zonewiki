package store

import (
	"errors"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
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
	if _, err := madeLand(t, st, "dev/p.md", "# p\n"); err != nil {
		t.Fatal(err)
	}
	return st, held
}

// heldErased: the space key deleted for good, its whole deletion done, the
// stores then read again; between is what is done once its folder is gone
// and its repository is still in the table.
func heldErased(t *testing.T, st *Store, key storage.StoreKey, between func()) {
	t.Helper()
	si := spaceEraseWritten(t, st, key)
	if err := st.EraseSpaceStore(si.ID); err != nil {
		t.Fatal(err)
	}
	between()
	spaceEraseFinish(t, st, si.ID)
	heldScan(t, st)
}

func heldScan(t *testing.T, st *Store) {
	t.Helper()
	if _, err := st.scanStores(); err != nil {
		t.Fatal(err)
	}
}

// A store made while a walk runs on pages opened
// before: the walk ends without an error, and the same pages have the
// new store's page in their next call.
func TestHeldPagesWhileAStoreIsMade(t *testing.T) {
	t.Parallel()
	st, held := heldWiki(t)
	made := false
	err := held.EachHistory(storage.LogAsk{In: storage.Whole()}, func(router.Key, storage.History) error {
		if made {
			return nil
		}
		made = true
		_, err := madeLand(t, st, "~/alice/journal/new.md", "# new\n")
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
// though the store it goes into was made since.
func TestSequenceUploadIntoAStoreMadeSince(t *testing.T) {
	t.Parallel()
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
	if err := st.makeStore("~/alice/journal"); err != nil {
		t.Fatal(err)
	}
	if _, err := st.LandSequence(t.Context(), Landing{User: "alice", AsksNoRoom: true, Writes: []storage.Write{{Rel: up.Rel}, to}}, sequenceSays(SequenceMove)); err != nil {
		t.Fatalf("the sequence into a store made since: %v", err)
	}
	if b, err := os.ReadFile(filepath.Join(st.Cfg.Data, "~", "alice", "journal", "_uploads", "a.png")); err != nil || string(b) != "png" {
		t.Errorf("the upload in the journal: %q, %v", b, err)
	}
}

// A store read before that a rescan finds without its repository is
// refused on pages held, never served from what was opened, nor "not
// there"; its listing too.
func TestHeldPagesUnopenableAfterARescan(t *testing.T) {
	t.Parallel()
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

// A space deleted for good and made anew while a walk runs is an error of
// the walk, whose list may name what went meanwhile.
func TestHeldPagesStoreAwayAndBackInAWalk(t *testing.T) {
	t.Parallel()
	st, held := heldWiki(t)
	if _, err := madeLand(t, st, "dev/q.md", "# q\n"); err != nil {
		t.Fatal(err)
	}
	moved := false
	err := held.Names(t.Context(), storage.Whole(), func(string) bool {
		if !moved {
			moved = true
			heldErased(t, st, "dev", func() {})
			if _, err := madeLand(t, st, "dev/new.md", "# new\n"); err != nil {
				t.Error(err)
			}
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

// Pages held across a space's deletion for good and a new space of its
// name, the stores read again before its repository was forgotten or not,
// name the writer of a draft noted since, and none of a file edited by hand
// that had one before: they never read the notes of the repository before.
func TestHeldPagesDraftsAfterADeletion(t *testing.T) {
	t.Parallel()
	for name, between := range map[string]func(t *testing.T, st *Store){
		"at once": func(*testing.T, *Store) {},
		"scanned": heldScan,
	} {
		t.Run(name, func(t *testing.T) {
			st, held := heldWiki(t)
			edited := func(name, text, by string) {
				t.Helper()
				p := filepath.Join(keyDir(st.Cfg.Data, "dev"), name)
				if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
					t.Fatal(err)
				}
				if by != "" {
					st.NoteDraft(p, by)
				}
			}
			edited("p.md", "# p, alice's\n", "alice")
			edited("q.md", "# q, alice's\n", "alice") // no landing below clears its note
			if _, _, err := held.Read(t.Context(), "dev/p"); err != nil {
				t.Fatal(err)
			}
			heldErased(t, st, "dev", func() { between(t, st) })
			if _, err := madeLand(t, st, "dev/p.md", "# p\n"); err != nil {
				t.Fatal(err)
			}
			edited("p.md", "# p, edited\n", "carol")
			edited("q.md", "# q, alice's\n", "") // put back by hand, the same: an old note would still bear it out
			h, err := held.HistoryOf("dev")
			if err != nil {
				t.Fatal(err)
			}
			us, err := h.Unversioned(t.Context(), storage.UnversionedAsk{In: storage.Whole()})
			writers := map[string]string{}
			for _, u := range us {
				writers[u.Rel] = strings.Join(u.Writers, " ")
			}
			if err != nil || !maps.Equal(writers, map[string]string{"dev/p.md": "carol", "dev/q.md": ""}) {
				t.Errorf("Unversioned %+v, %v; want carol's p, and q no one's", us, err)
			}
		})
	}
}

// A landing whose store leaves the wiki after it was told its store is
// refused, nothing written, and not as "not there".
func TestLandingStoreLeavesBeforeItsLander(t *testing.T) {
	t.Parallel()
	st, _ := heldWiki(t)
	l := Landing{User: "alice", Message: "Write", Writes: []storage.Write{routedText("dev/late.md", "x\n")}}
	key, err := st.landingStore(&l, l.storage())
	if err != nil || key != "dev" {
		t.Fatalf("landingStore: %q, %v", key, err)
	}
	heldErased(t, st, "dev", func() {})
	if ld, err := st.lander(&l, key); ld != nil || !errors.Is(err, router.ErrGone) || errors.Is(err, storage.ErrNotExist) {
		t.Errorf("lander of a store that left: %v, %v; want router.ErrGone", ld, err)
	}
}

// A table that refuses fails the calls of pages held with why, never as
// a wiki without stores.
func TestHeldPagesOnARefusingTable(t *testing.T) {
	t.Parallel()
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

// Pages held while the wiki is kept in other stores (setStores), or its
// folder is taken again (TakeFolder), are closed over the stores they
// had: their list is told before the table changes, never the emptied
// one, which would read as a wiki without pages, nor the refusing one.
func TestHeldPagesClosedBeforeTheTableChanges(t *testing.T) {
	t.Parallel()
	for name, change := range map[string]func(t *testing.T, st *Store){
		"setStores": func(_ *testing.T, st *Store) { st.SplitStores(nil) },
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
