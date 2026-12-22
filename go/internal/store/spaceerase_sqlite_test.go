//go:build sqlitestore

package store

// The writes a space's open deletion holds back in the SQLite store
// (spaceWaits), and one refused as the space's past can't be read.

import (
	"context"
	"errors"
	"os"
	"slices"
	"testing"
	"zonewiki/internal/sqlitestore"
	"zonewiki/internal/storage"
)

// spaceEraseSQLiteStore: a SQLite store as its test bends it: unmoved
// fails every reading of the boundaries.
type spaceEraseSQLiteStore struct {
	*sqlitestore.Store
	bend *spaceEraseSQLiteBend
}

type spaceEraseSQLiteBend struct{ unmoved bool }

func (s spaceEraseSQLiteStore) SpaceMoves(ctx context.Context) ([]storage.SpaceBoundary, error) {
	if s.bend.unmoved {
		return nil, errors.New("no boundaries")
	}
	return s.Store.SpaceMoves(ctx)
}

// spaceEraseSQLite: a wiki on SQLite (bent by the bend returned) holding
// dev/p.md, dev/_assets/x.png and main/m.md.
func spaceEraseSQLite(t *testing.T) (*Store, *spaceEraseSQLiteBend) {
	t.Helper()
	bend := &spaceEraseSQLiteBend{}
	set(t, &openStore, &Opener{Caps: storage.Caps{History: true},
		Open: func(db string, rules storage.NameRules, sync bool) (storage.Store, error) {
			s, err := sqlitestore.Open(context.Background(), db, rules, sqlitestore.Options{NoSync: !sync})
			if err != nil {
				return nil, err
			}
			t.Cleanup(func() { s.Close() })
			return spaceEraseSQLiteStore{s, bend}, nil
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
	return st, bend
}

// spaceEraseSQLiteRels: what lies under key.
func spaceEraseSQLiteRels(t *testing.T, st *Store, key storage.StoreKey) (rels []string) {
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

// While a space's deletion is open in a store that keeps the wiki whole, a
// write in the space is refused at every stage, one across it and main too;
// one in another space lands.
func TestSpaceIntentSQLiteHoldsTheSpaceAlone(t *testing.T) {
	st, _ := spaceEraseSQLite(t)
	si := spaceEraseWritten(t, st, "dev", "")
	for _, stage := range eraseStages {
		if stage == SpaceStageGone {
			must(0, st.EraseSpaceStore(si.ID))
		}
		must(0, st.StageSpaceIntent(si.ID, stage))
		if err := spaceIntentLand(t, st, "dev/p.md"); !errors.Is(err, storage.ErrSpaceErasing) {
			t.Errorf("%q: a write in dev: %v, want refused", stage, err)
		}
		if err := spaceIntentLand(t, st, "main/m.md"); err != nil {
			t.Errorf("%q: a write in main: %v", stage, err)
		}
		if _, err := st.LandWrites(t.Context(), Landing{User: "alice", Message: "Both", AsksNoRoom: true,
			Writes: []storage.Write{routedText("dev/n.md", stage), routedText("main/m.md", stage)}}); !errors.Is(err, storage.ErrSpaceErasing) {
			t.Errorf("%q: a write in dev and main: %v, want refused", stage, err)
		}
	}
}

// A deletion for good in a store that keeps the wiki whole whose space's
// past can't be read is refused before anything is written, and one
// written before does nothing.
func TestSpaceEraseSQLiteRefused(t *testing.T) {
	st, bend := spaceEraseSQLite(t)
	bend.unmoved = true
	if si, err := st.WriteSpaceIntent(spaceEraseOf("plans", "")); err == nil {
		t.Errorf("written %+v, %v", si, err)
	}
	if es, _ := os.ReadDir(st.StatePath(sequencesFolder)); len(es) != 0 {
		t.Errorf("the sequences hold %v, want none", es)
	}
	const id = "00000000000000bb"
	spaceIntentFileAt(t, st, id, `{"format": 1, "id": "`+id+`", "kind": "space", "user": "dana", "at": "", "rename": ["dev", ""], "direction": "erase", "erase": {"owner": "", "half": "", "lists": null, "archives": null}, "stage": ""}`)
	if err := st.EraseSpaceStore(id); err == nil || len(spaceEraseSQLiteRels(t, st, "dev")) != 2 {
		t.Errorf("answers %v, dev holds %v", err, spaceEraseSQLiteRels(t, st, "dev"))
	}
}
