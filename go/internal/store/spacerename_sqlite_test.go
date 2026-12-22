//go:build sqlitestore

package store

// A space's entries moved to its new key in the SQLite store (step 3a),
// and the writes held back meanwhile (spaceWaits).

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/sqlitestore"
	"zonewiki/internal/storage"
)

// spaceRenameSQLiteStore: a SQLite store as its test bends it: busy
// answers ErrBusy to so many landings, unlisted fails every listing,
// undrafted every look at the drafts, unmoved every reading of the
// boundaries, and landing is run before each landing.
type spaceRenameSQLiteStore struct {
	*sqlitestore.Store
	bend *spaceRenameSQLiteBend
}

type spaceRenameSQLiteBend struct {
	busy, tries int
	unlisted    bool
	undrafted   bool
	unmoved     bool
	landing     func(s *sqlitestore.Store)
}

func (s spaceRenameSQLiteStore) Land(ctx context.Context, l storage.Landing) (storage.Landed, error) {
	s.bend.tries++
	if s.bend.busy > 0 {
		s.bend.busy--
		return storage.Landed{}, storage.ErrBusy
	}
	if s.bend.landing != nil {
		s.bend.landing(s.Store)
	}
	return s.Store.Land(ctx, l)
}

func (s spaceRenameSQLiteStore) Unversioned(ctx context.Context, ask storage.UnversionedAsk) ([]storage.Unversioned, error) {
	if s.bend.undrafted {
		return nil, errors.New("no drafts")
	}
	return s.Store.Unversioned(ctx, ask)
}

func (s spaceRenameSQLiteStore) SpaceMoves(ctx context.Context) ([]storage.SpaceBoundary, error) {
	if s.bend.unmoved {
		return nil, errors.New("no boundaries")
	}
	return s.Store.SpaceMoves(ctx)
}

func (s spaceRenameSQLiteStore) Files() storage.Files {
	return spaceRenameSQLiteFiles{s.Store.Files(), s.bend}
}

type spaceRenameSQLiteFiles struct {
	storage.Files
	bend *spaceRenameSQLiteBend
}

func (f spaceRenameSQLiteFiles) Entries(ctx context.Context, in storage.Scope, each func(storage.Entry) bool) error {
	if f.bend.unlisted {
		return errors.New("not listed")
	}
	return f.Files.Entries(ctx, in, each)
}

// spaceRenameSQLite: a wiki on SQLite (bent by the bend returned) holding
// dev/p.md, dev/_assets/x.png and main/m.md, and the open intent moving
// dev to alice's journal; first is run before the intent is written.
func spaceRenameSQLite(t *testing.T, first ...func(st *Store)) (*Store, *spaceRenameSQLiteBend, SpaceIntent) {
	t.Helper()
	bend := &spaceRenameSQLiteBend{}
	set(t, &openStore, &Opener{Caps: storage.Caps{History: true},
		Open: func(db string, rules storage.NameRules, sync bool) (storage.Store, error) {
			s, err := sqlitestore.Open(context.Background(), db, rules, sqlitestore.Options{NoSync: !sync})
			if err != nil {
				return nil, err
			}
			t.Cleanup(func() { s.Close() })
			return spaceRenameSQLiteStore{s, bend}, nil
		}})
	st := testStore(t, nil)
	st.Cfg.Caps = openStore.Caps
	all := func(string) bool { return true }
	st.OpenPages(storage.NameRules{Page: all, File: all})
	for _, rel := range []string{"dev/p.md", "dev/_assets/x.png", "main/m.md"} {
		if err := spaceIntentLand(t, st, rel); err != nil {
			t.Fatal(err)
		}
	}
	for _, f := range first {
		f(st)
	}
	si, err := st.WriteSpaceIntent(SpaceIntent{User: "alice", Old: "dev", New: spaceRenameJournal, Direction: SpacePrivate, File: json.RawMessage(`{"title":"Dev"}`)})
	if err != nil {
		t.Fatal(err)
	}
	bend.tries = 0
	return st, bend, si
}

// spaceRenameSQLiteRels: what lies under key.
func spaceRenameSQLiteRels(t *testing.T, st *Store, key storage.StoreKey) (rels []string) {
	t.Helper()
	es, err := st.spaceEntries(key)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range es {
		rels = append(rels, e.Rel)
	}
	slices.Sort(rels)
	return rels
}

// spaceRenameSQLiteLog: the wiki's versions' messages, newest first.
func spaceRenameSQLiteLog(t *testing.T, st *Store) (said []string) {
	t.Helper()
	p, err := st.openPagesNow()
	if err != nil {
		t.Fatal(err)
	}
	if err := r5WholeHistory(p).Log(context.Background(), storage.LogAsk{In: storage.Whole()}, func(c storage.Change) bool { said = append(said, c.Author+": "+c.Message); return true }); err != nil {
		t.Fatal(err)
	}
	return said
}

// The rename is one version of the mover's that moves every entry, tells
// no one, and names who wrote a draft it takes in; done again, it finds
// it done and makes none.
func TestSpaceRenameSQLiteIsOneVersion(t *testing.T) {
	draft := "# Bob's\n"
	st, _, si := spaceRenameSQLite(t, func(st *Store) {
		if _, err := st.LandWrites(t.Context(), Landing{User: "bob", Message: "Edit", Draft: true, Writes: []storage.Write{{Rel: "dev/p.md", Text: &draft}}}); err != nil {
			t.Fatal(err)
		}
	})
	var told []Commit
	st.Committed = func(c Commit) { told = append(told, c) }
	before := len(spaceRenameSQLiteLog(t, st))
	for range 2 {
		if err := st.RenameSpaceStore(si.ID); err != nil {
			t.Fatal(err)
		}
	}
	want := []string{"~/alice/journal/_assets/x.png", "~/alice/journal/p.md"}
	if got := spaceRenameSQLiteRels(t, st, spaceRenameJournal); !slices.Equal(got, want) || len(spaceRenameSQLiteRels(t, st, "dev")) != 0 {
		t.Errorf("moved to %q, want %q; dev holds %q", got, want, spaceRenameSQLiteRels(t, st, "dev"))
	}
	said := spaceRenameSQLiteLog(t, st)
	if len(said) != before+1 || !strings.HasPrefix(said[0], "alice: Move dev/ to ~/alice/journal/") || !strings.Contains(said[0], "Co-authored-by: bob") {
		t.Errorf("%d versions more, the last %q", len(said)-before, said[0])
	}
	if len(told) != 1 || told[0].Tells {
		t.Errorf("told %+v, want the version, telling no one", told)
	}
	if p, ok := st.pagesOpened(); ok {
		if text, _, err := p.Read(t.Context(), "~/alice/journal/p"); err != nil || text != draft {
			t.Errorf("the page: %q, %v", text, err)
		}
	}
}

// Both keys held, a listing that fails, drafts that can't be
// read (their writers would go unnamed) or an entry changed since it was
// listed: refused, nothing moved, the intent kept.
func TestSpaceRenameSQLiteRefuses(t *testing.T) {
	other := "# Other\n"
	land := func(t *testing.T, writes ...storage.Write) func(s *sqlitestore.Store) {
		return func(s *sqlitestore.Store) {
			if _, err := s.Land(context.Background(), storage.Landing{Message: "Past the wiki", Writes: writes}); err != nil {
				t.Fatal(err)
			}
		}
	}
	for name, bent := range map[string]func(t *testing.T, bend *spaceRenameSQLiteBend, s *sqlitestore.Store){
		"both": func(t *testing.T, _ *spaceRenameSQLiteBend, s *sqlitestore.Store) {
			land(t, storage.Write{Rel: "~/alice/journal/a.md", Text: &other})(s)
		},
		"unlisted":      func(_ *testing.T, bend *spaceRenameSQLiteBend, _ *sqlitestore.Store) { bend.unlisted = true },
		"drafts unread": func(_ *testing.T, bend *spaceRenameSQLiteBend, _ *sqlitestore.Store) { bend.undrafted = true },
		"changed since": func(t *testing.T, bend *spaceRenameSQLiteBend, _ *sqlitestore.Store) {
			bend.landing = land(t, storage.Write{Rel: "dev/p.md", Text: &other})
		},
	} {
		t.Run(name, func(t *testing.T) {
			st, bend, si := spaceRenameSQLite(t)
			s, _ := st.pagesOpened()
			bent(t, bend, s.(spaceRenameSQLiteStore).Store)
			if err := st.RenameSpaceStore(si.ID); err == nil {
				t.Error("renamed, want refused")
			}
			if there, err := st.SpaceHeld("dev"); name == "unlisted" && (err == nil || there) {
				t.Errorf("SpaceHeld of what can't be listed: %v, %v; want an error", there, err)
			}
			bend.unlisted, bend.undrafted, bend.landing = false, false, nil
			for _, rel := range spaceRenameSQLiteRels(t, st, spaceRenameJournal) {
				if name != "both" || rel != "~/alice/journal/a.md" {
					t.Errorf("%s was moved", rel)
				}
			}
			if n := len(spaceRenameSQLiteRels(t, st, "dev")); n != 2 {
				t.Errorf("dev holds %d entries, want 2", n)
			}
			if open, err := st.OpenSpaceIntents(); err != nil || len(open) != 1 {
				t.Errorf("the intent: %+v, %v; want it kept", open, err)
			}
		})
	}
}

// A store busy for a moment is asked again, as any landing's is; one
// busy each time refuses, nothing moved, and the next run ends it.
func TestSpaceRenameSQLiteTriesABusyStoreAgain(t *testing.T) {
	st, bend, si := spaceRenameSQLite(t)
	bend.busy = landBusyTries
	if err := st.RenameSpaceStore(si.ID); !errors.Is(err, storage.ErrBusy) || bend.tries != landBusyTries {
		t.Errorf("%v after %d tries, want ErrBusy after %d", err, bend.tries, landBusyTries)
	}
	if n := len(spaceRenameSQLiteRels(t, st, "dev")); n != 2 {
		t.Errorf("dev holds %d entries, want both", n)
	}
	bend.busy = landBusyTries - 1
	if err := st.RenameSpaceStore(si.ID); err != nil {
		t.Errorf("busy for a moment: %v", err)
	}
	if n := len(spaceRenameSQLiteRels(t, st, "dev")); n != 0 {
		t.Errorf("dev still holds %d entries", n)
	}
}

// While a space moves, a write in it is refused at its old key at every
// stage and at its new one until "renamed"; one in another space lands,
// and from "renamed" on one across the new key and main too, a single
// version there.
func TestSpaceIntentSQLiteHoldsTheSpaceAlone(t *testing.T) {
	st, _, si := spaceRenameSQLite(t)
	for _, stage := range spaceStages {
		if stage != SpaceStageStart {
			if err := st.StageSpaceIntent(si.ID, stage); err != nil {
				t.Fatal(err)
			}
		}
		if err := spaceIntentLand(t, st, "dev/p.md"); !errors.Is(err, storage.ErrSpaceMoving) {
			t.Errorf("%q: a write in dev: %v, want refused", stage, err)
		}
		if err := spaceIntentLand(t, st, "main/m.md"); err != nil {
			t.Errorf("%q: a write in main: %v", stage, err)
		}
		early := stage == SpaceStageStart || stage == SpaceStageFiles
		_, err := st.LandWrites(t.Context(), Landing{User: "alice", Message: "Both", AsksNoRoom: true,
			Writes: []storage.Write{routedText("~/alice/journal/n.md", stage), routedText("main/m.md", stage)}})
		if errors.Is(err, storage.ErrSpaceMoving) != early || !early && err != nil {
			t.Errorf("%q: a write in the journal and main: %v, refused wanted: %v", stage, err, early)
		}
	}
}

// A deletion for good in a store that keeps the wiki whole whose space's
// past can't be read is refused before anything is written, and one
// written before does nothing.
func TestSpaceEraseSQLiteRefused(t *testing.T) {
	st, bend, move := spaceRenameSQLite(t)
	bend.unmoved = true
	if si, err := st.WriteSpaceIntent(spaceEraseOf("plans", "")); err == nil {
		t.Errorf("written %+v, %v", si, err)
	}
	if es, err := os.ReadDir(st.StatePath(sequencesFolder)); err != nil || len(es) != 1 || es[0].Name() != move.ID {
		t.Errorf("the sequences hold %v, %v; want the move alone", es, err)
	}
	must(0, os.RemoveAll(st.StatePath(sequencesFolder, move.ID)))
	const id = "00000000000000bb"
	spaceIntentFileAt(t, st, id, `{"format": 1, "id": "`+id+`", "kind": "space", "user": "dana", "at": "", "rename": ["dev", ""], "direction": "erase", "erase": {"owner": "", "half": "", "lists": null, "archives": null}, "stage": ""}`)
	if err := st.EraseSpaceStore(id); err == nil || len(spaceRenameSQLiteRels(t, st, "dev")) != 2 {
		t.Errorf("answers %v, dev holds %v", err, spaceRenameSQLiteRels(t, st, "dev"))
	}
	if err := st.SpaceLandedAgain(id); err == nil || len(spaceRenameSQLiteRels(t, st, "dev")) != 2 {
		t.Errorf("taken for a move: %v", err)
	}
}

// A draft of another space whose row is damaged keeps no space from its
// rename; one of the space's own refuses it, nothing moved.
func TestSpaceRenameSQLitePastAnotherSpacesDamagedDraft(t *testing.T) {
	for rel, refused := range map[string]bool{"main/d.md": false, "dev/d.md": true} {
		t.Run(rel, func(t *testing.T) {
			st, _, si := spaceRenameSQLite(t, func(st *Store) {
				text := "# D\n"
				if _, err := st.LandWrites(t.Context(), Landing{User: "bob", Draft: true, Writes: []storage.Write{{Rel: rel, Text: &text}}}); err != nil {
					t.Fatal(err)
				}
			})
			db, err := sql.Open("sqlite", "file:"+filepath.Join(st.Cfg.Data, DBName)+"?_pragma=busy_timeout(10000)")
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			if _, err := db.Exec("UPDATE entries SET modified = 'broken' WHERE rel = ?", rel); err != nil {
				t.Fatal(err)
			}
			if err := st.RenameSpaceStore(si.ID); (err != nil) != refused {
				t.Errorf("answers %v; refused wanted: %v", err, refused)
			}
			if got := spaceRenameSQLiteRels(t, st, spaceRenameJournal); (len(got) == 0) != refused {
				t.Errorf("the new key holds %q; refused wanted: %v", got, refused)
			}
		})
	}
}
