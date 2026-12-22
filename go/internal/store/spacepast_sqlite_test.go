//go:build sqlitestore

package store

// A space's past read from the boundaries a space's move left in the SQLite
// store.

import (
	"context"
	"slices"
	"testing"
	"zonewiki/internal/sqlitestore"
	"zonewiki/internal/storage"
)

// spacePastSQLiteLand: writes landed past the wiki, as the space's move
// move where it isn't nil; the version.
func spacePastSQLiteLand(t *testing.T, s *sqlitestore.Store, move *storage.SpaceMove, writes ...storage.Write) storage.Version {
	t.Helper()
	d, err := s.Land(context.Background(), storage.Landing{Message: "Past the wiki", Writes: writes, SpaceMove: move})
	if err != nil {
		t.Fatal(err)
	}
	return d.Version
}

// spacePastSQLiteMoves: the moves of all a space of spaceEraseSQLite
// holds, from old to new.
func spacePastSQLiteMoves(old, new string) []storage.Write {
	return []storage.Write{{Rel: new + "/p.md", From: old + "/p.md"}, {Rel: new + "/_assets/x.png", From: old + "/_assets/x.png"}}
}

// A space's past read from the store: the stretches at both keys and the
// boundaries between; an error where they can't be read or the store
// isn't open, never "no past".
func TestSpacePastSQLiteReadsTheBoundaries(t *testing.T) {
	st, bend := spaceEraseSQLite(t)
	p, _ := st.pagesOpened()
	v := spacePastSQLiteLand(t, p.(spaceEraseSQLiteStore).Store, &storage.SpaceMove{Old: "dev", New: spaceEraseJournal}, spacePastSQLiteMoves("dev", string(spaceEraseJournal))...)
	past, err := st.SpacePast(spaceEraseJournal)
	if err != nil || !slices.Equal(past.Stretches, []storage.SpaceStretch{{Key: spaceEraseJournal, After: v}, {Key: "dev", Before: v}}) || past.Left != "" ||
		!slices.Equal(past.Passed, []storage.SpaceBoundary{{Version: v, SpaceMove: storage.SpaceMove{Old: "dev", New: spaceEraseJournal}}}) {
		t.Errorf("the past %+v, %v", past, err)
	}
	if past, err := st.SpacePast("dev"); err != nil || past.Left != spaceEraseJournal {
		t.Errorf("the key left: %+v, %v", past, err)
	}
	bend.unmoved = true
	if past, err := st.SpacePast("dev"); err == nil {
		t.Errorf("boundaries unread: %+v, want an error", past)
	}
	bend.unmoved = false
	st.ClosePages()
	if past, err := st.SpacePast("dev"); err == nil {
		t.Errorf("the store closed: %+v, want an error", past)
	}
}
