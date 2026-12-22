//go:build sqlitestore

package store

// The boundaries a space's move leaves in the SQLite store: when its
// landing is done (moveSpaceEntries), and a space's past read from them.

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

// spacePastSQLiteMoves: the moves of all a space of spaceRenameSQLite
// holds, from old to new.
func spacePastSQLiteMoves(old, new string) []storage.Write {
	return []storage.Write{{Rel: new + "/p.md", From: old + "/p.md"}, {Rel: new + "/_assets/x.png", From: old + "/_assets/x.png"}}
}

// When a space's landing is done, by what each key holds and the newest
// boundary naming the old one: moved, done already (no version made) or
// refused with nothing written, over boundaries left stale too.
func TestSpacePastSQLiteWhenALandingIsDone(t *testing.T) {
	const journal = string(spaceRenameJournal)
	there, back := &storage.SpaceMove{Old: "dev", New: spaceRenameJournal}, &storage.SpaceMove{Old: spaceRenameJournal, New: "dev"}
	text := "# Other\n"
	gone := []storage.Write{{Rel: "dev/p.md"}, {Rel: "dev/_assets/x.png"}}
	type step func(t *testing.T, s *sqlitestore.Store)
	land := func(move *storage.SpaceMove, writes ...storage.Write) step {
		return func(t *testing.T, s *sqlitestore.Store) { spacePastSQLiteLand(t, s, move, writes...) }
	}
	for name, c := range map[string]struct {
		steps           []step
		bend            func(*spaceRenameSQLiteBend)
		refused, landed bool
		atNew           int // entries at the new key after it
	}{
		"held, empty":                          {landed: true, atNew: 2},
		"held, empty, the landing lost":        {steps: []step{land(there, spacePastSQLiteMoves("dev", journal)...), land(nil, spacePastSQLiteMoves(journal, "dev")...)}, landed: true, atNew: 2},
		"held, held":                           {steps: []step{land(nil, storage.Write{Rel: journal + "/a.md", Text: &text})}, refused: true, atNew: 1},
		"held, held, a boundary":               {steps: []step{land(there, spacePastSQLiteMoves("dev", journal)...), land(nil, storage.Write{Rel: "dev/a.md", Text: &text})}, refused: true, atNew: 2},
		"empty, held, the boundary":            {steps: []step{land(there, spacePastSQLiteMoves("dev", journal)...)}, atNew: 2},
		"empty, held, no boundary":             {steps: []step{land(nil, spacePastSQLiteMoves("dev", journal)...)}, refused: true, atNew: 2},
		"empty, held, an older boundary":       {steps: []step{land(there, spacePastSQLiteMoves("dev", journal)...), land(back, spacePastSQLiteMoves(journal, "dev")...), land(nil, spacePastSQLiteMoves("dev", journal)...)}, refused: true, atNew: 2},
		"empty, held, boundaries unread":       {steps: []step{land(there, spacePastSQLiteMoves("dev", journal)...)}, bend: func(b *spaceRenameSQLiteBend) { b.unmoved = true }, refused: true, atNew: 2},
		"empty, empty, the boundary":           {steps: []step{land(nil, gone...), land(there)}},
		"empty, empty, no boundary":            {steps: []step{land(nil, gone...)}, landed: true},
		"empty, empty, an older boundary":      {steps: []step{land(nil, gone...), land(there), land(back)}, landed: true},
		"empty, empty, boundaries unread":      {steps: []step{land(nil, gone...)}, bend: func(b *spaceRenameSQLiteBend) { b.unmoved = true }, refused: true},
		"empty, empty, moved elsewhere by now": {steps: []step{land(nil, gone...), land(there), land(&storage.SpaceMove{Old: "dev", New: "~/bob/dev"})}, landed: true},
	} {
		t.Run(name, func(t *testing.T) {
			st, bend, si := spaceRenameSQLite(t)
			p, _ := st.pagesOpened()
			s := p.(spaceRenameSQLiteStore).Store
			for _, f := range c.steps {
				f(t, s)
			}
			before, err := s.SpaceMoves(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			versions := len(spaceRenameSQLiteLog(t, st))
			if c.bend != nil {
				c.bend(bend)
			}
			if err := st.RenameSpaceStore(si.ID); (err != nil) != c.refused {
				t.Errorf("answers %v; refused wanted: %v", err, c.refused)
			}
			after, err := s.SpaceMoves(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			want := before
			if c.landed {
				versions++
				want = slices.Insert(slices.Clone(before), 0, storage.SpaceBoundary{Version: must(s.Head(t.Context())), SpaceMove: *there})
			}
			if n := len(spaceRenameSQLiteLog(t, st)); n != versions || !slices.Equal(after, want) {
				t.Errorf("%d versions, want %d; the boundaries %+v, want %+v", n, versions, after, want)
			}
			if got := spaceRenameSQLiteRels(t, st, spaceRenameJournal); len(got) != c.atNew {
				t.Errorf("the new key holds %q, want %d entries", got, c.atNew)
			}
		})
	}
}

// A space's past read from the store: the stretches at both keys and the
// boundaries between; an error where they can't be read or the store
// isn't open, never "no past". Its move always needs an intent.
func TestSpacePastSQLiteReadsTheBoundaries(t *testing.T) {
	st, bend, si := spaceRenameSQLite(t)
	if err := st.RenameSpaceStore(si.ID); err != nil {
		t.Fatal(err)
	}
	p, _ := st.pagesOpened()
	v := must(p.Head(t.Context()))
	past, err := st.SpacePast(spaceRenameJournal)
	if err != nil || !slices.Equal(past.Stretches, []storage.SpaceStretch{{Key: spaceRenameJournal, After: v}, {Key: "dev", Before: v}}) || past.Left != "" ||
		!slices.Equal(past.Passed, []storage.SpaceBoundary{{Version: v, SpaceMove: storage.SpaceMove{Old: "dev", New: spaceRenameJournal}}}) {
		t.Errorf("the past %+v, %v", past, err)
	}
	if past, err := st.SpacePast("dev"); err != nil || past.Left != spaceRenameJournal {
		t.Errorf("the key left: %+v, %v", past, err)
	}
	for _, key := range []storage.StoreKey{"dev", spaceRenameJournal} {
		if need, err := st.SpaceMoveNeedsIntent(key); err != nil || !need {
			t.Errorf("%s needs an intent: %v, %v", key, need, err)
		}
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
