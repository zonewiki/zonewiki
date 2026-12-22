//go:build sqlitestore

package sqlitestore

import (
	"context"
	"os"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/storage"
	"zonewiki/internal/storage/storagetest"
)

// spaceMovesDev: a store holding dev/a.md, dev/b.md and main/m.md, and the
// landings its hook was told of.
func spaceMovesDev(t *testing.T) (*Store, *[]storage.Landed) {
	t.Helper()
	told := &[]storage.Landed{}
	hooks := storage.Hooks{Landed: func(_ storage.Landing, d storage.Landed) { *told = append(*told, d) }}
	return sqliteWith(t, storagetest.Rules(), hooks, map[string]string{"dev/a.md": "# A\n", "dev/b.md": "# B\n", "main/m.md": "# M\n"}), told
}

// spaceMovesOf: the landing that moves dev to alice's dev by writes.
func spaceMovesOf(writes ...storage.Write) storage.Landing {
	return storage.Landing{User: "alice", Message: "Move", Quiet: true, Writes: writes, SpaceMove: &storage.SpaceMove{Old: "dev", New: "~/alice/dev"}}
}

// spaceMovesBoth: the moves of all dev holds (spaceMovesDev).
func spaceMovesBoth() []storage.Write {
	return []storage.Write{{Rel: "~/alice/dev/a.md", From: "dev/a.md"}, {Rel: "~/alice/dev/b.md", From: "dev/b.md"}}
}

// spaceMovesWant: the boundaries s records are want, the newest first.
func spaceMovesWant(t *testing.T, s *Store, want ...storage.SpaceBoundary) {
	t.Helper()
	if got, err := s.SpaceMoves(context.Background()); err != nil || !slices.Equal(got, want) {
		t.Errorf("the boundaries %+v, %v; want %+v", got, err, want)
	}
}

// A space's move is a version and its boundary, both there; a space that
// holds nothing leaves a version without changes, which the hook is told
// of and the log lists; the newest boundary is read first.
func TestSpaceMovesRecordsAMoveWithItsVersion(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, told := spaceMovesDev(t)
	there := storage.SpaceMove{Old: "dev", New: "~/alice/dev"}
	spaceMovesWant(t, s)
	first, err := s.Land(ctx, spaceMovesOf(spaceMovesBoth()...))
	if err != nil || first.Version != "1" || len(first.Changed) != 4 {
		t.Fatalf("the move: %+v, %v", first, err)
	}
	spaceMovesWant(t, s, storage.SpaceBoundary{Version: "1", SpaceMove: there})
	empty, err := s.Land(ctx, spaceMovesOf())
	if err != nil || empty.Version != "2" || empty.Parent != "1" || len(empty.Changed) != 0 {
		t.Fatalf("the move of nothing: %+v, %v", empty, err)
	}
	spaceMovesWant(t, s, storage.SpaceBoundary{Version: "2", SpaceMove: there}, storage.SpaceBoundary{Version: "1", SpaceMove: there})
	if len(*told) != 2 || (*told)[1].Version != "2" {
		t.Errorf("the hook was told of %+v, want both versions", *told)
	}
	var said []string
	if err := s.Log(ctx, storage.LogAsk{In: storage.Whole()}, func(c storage.Change) bool {
		said = append(said, string(c.ID)+" "+c.Message)
		return true
	}); err != nil || !slices.Equal(said, []string{"2 Move", "1 Move"}) {
		t.Errorf("the log %q, %v", said, err)
	}
	if d, err := s.Land(ctx, storage.Landing{User: "alice", Message: "Nothing"}); err != nil || d.Version != "" {
		t.Errorf("a landing of nothing that is no space's move: %+v, %v; want no version", d, err)
	}
}

// An entry only drafted before the move is a file added at its new name,
// saying nothing of the old one: the boundary alone tells the move.
func TestSpaceMovesTellsTheMoveOfWhatWasNeverLanded(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s := sqliteWith(t, storagetest.Rules(), storage.Hooks{}, nil)
	if _, err := s.Land(ctx, storage.Landing{User: "bob", Draft: true, Writes: []storage.Write{{Rel: "dev/a.md", Text: storagetest.Text("draft")}}}); err != nil {
		t.Fatal(err)
	}
	d, err := s.Land(ctx, spaceMovesOf(spaceMovesBoth()[0]))
	if err != nil {
		t.Fatal(err)
	}
	if row := sqliteAsk[string](t, s.read, "SELECT rel || how || coalesce(from_rel, '-') FROM changes"); row != "~/alice/dev/a.md1-" {
		t.Errorf("the change %q, want added, from nowhere", row)
	}
	spaceMovesWant(t, s, storage.SpaceBoundary{Version: d.Version, SpaceMove: storage.SpaceMove{Old: "dev", New: "~/alice/dev"}})
}

// A boundary that can't be written takes its version and its moves with
// it, and the hook is told of none.
func TestSpaceMovesLandsNeitherWithoutTheOther(t *testing.T) {
	t.Parallel()
	s, told := spaceMovesDev(t)
	if _, err := s.write.Exec("CREATE TRIGGER f BEFORE INSERT ON space_moves BEGIN SELECT RAISE(ABORT, 'planted'); END"); err != nil {
		t.Fatal(err)
	}
	was := sqliteDump(t, s)
	without := spaceMovesOf()
	without.SpaceMove = &storage.SpaceMove{Old: "empty", New: "~/alice/empty"}
	for name, l := range map[string]storage.Landing{"with entries": spaceMovesOf(spaceMovesBoth()...), "without": without} {
		if d, err := s.Land(context.Background(), l); err == nil || !strings.Contains(err.Error(), "planted") || d.Version != "" || len(*told) != 0 {
			t.Errorf("%s: %+v, %v, told %+v; want the row's own error", name, d, err, *told)
		}
		if now := sqliteDump(t, s); now != was {
			t.Errorf("%s: landed in part:\n%s\nwas\n%s", name, now, was)
		}
	}
}

// A landing said to move a space that is more or less than that move is
// refused, nothing written.
func TestSpaceMovesRefusesWhatIsNotTheMoveAlone(t *testing.T) {
	t.Parallel()
	both := spaceMovesBoth()
	with := func(w storage.Write) storage.Landing { return spaceMovesOf(append(spaceMovesBoth(), w)...) }
	keys := func(old, new storage.StoreKey) storage.Landing {
		l := spaceMovesOf()
		l.SpaceMove = &storage.SpaceMove{Old: old, New: new}
		return l
	}
	draft, also := spaceMovesOf(), spaceMovesOf(both...)
	draft.Draft, also.Also = true, []string{"main/m.md"}
	failing := both[1]
	failing.From, failing.MayFail = "dev/none.md", true
	for name, l := range map[string]storage.Landing{
		"a draft":                       draft,
		"another's file taken along":    also,
		"a text":                        with(storage.Write{Rel: "~/alice/dev/n.md", Text: storagetest.Text("new")}),
		"a removal":                     spaceMovesOf(both[0], storage.Write{Rel: "dev/b.md"}),
		"a move with a new text":        spaceMovesOf(both[0], storage.Write{Rel: both[1].Rel, From: both[1].From, Text: storagetest.Text("new")}),
		"a move from elsewhere":         with(storage.Write{Rel: "~/alice/dev/m.md", From: "main/m.md"}),
		"a move to elsewhere":           spaceMovesOf(both[0], storage.Write{Rel: "main/b.md", From: "dev/b.md"}),
		"a move to a name that extends": spaceMovesOf(both[0], storage.Write{Rel: "~/alice/dev2/b.md", From: "dev/b.md"}),
		"an entry left":                 spaceMovesOf(both[0]),
		"every entry left":              spaceMovesOf(),
		"a move that failed":            spaceMovesOf(both[0], failing),
		"no old key":                    keys("", "dev"),
		"no new key":                    keys("gone", ""),
		"one key":                       keys("gone", "gone"),
		"a key in the other":            keys("gone", "gone/in"),
		"a key around the other":        keys("gone/in", "gone"),
	} {
		t.Run(name, func(t *testing.T) {
			s, told := spaceMovesDev(t)
			was := sqliteDump(t, s)
			if d, err := s.Land(context.Background(), l); err == nil || d.Version != "" || len(d.Written) != 0 || len(*told) != 0 {
				t.Errorf("%+v, %v; want it refused", d, err)
			}
			if now := sqliteDump(t, s); now != was {
				t.Errorf("written:\n%s\nwas\n%s", now, was)
			}
		})
	}
}

// Boundaries that can't be read are an error, never none.
func TestSpaceMovesUnreadIsAnError(t *testing.T) {
	t.Parallel()
	s, _ := spaceMovesDev(t)
	if _, err := s.Land(context.Background(), spaceMovesOf(spaceMovesBoth()...)); err != nil {
		t.Fatal(err)
	}
	ended, end := context.WithCancel(context.Background())
	end()
	if got, err := s.SpaceMoves(ended); err == nil {
		t.Errorf("asked too late: %+v, want an error", got)
	}
	if _, err := s.write.Exec("ALTER TABLE space_moves RENAME TO lost"); err != nil {
		t.Fatal(err)
	}
	if got, err := s.SpaceMoves(context.Background()); err == nil {
		t.Errorf("the table lost: %+v, want an error", got)
	}
}

// A database made before there were boundaries is refused and left byte
// for byte, the way out in the words; one a later Zonewiki gave more indexes at the same schema
// version opens, its boundaries read.
func TestSpaceMovesOpensOnlyADatabaseWithTheTable(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		change string
		opens  bool
	}{
		"made before":   {"DROP TABLE space_moves", false},
		"a later piece": {"CREATE INDEX space_moves_old ON space_moves(old, version)", true},
	} {
		s, path := sqliteOpenFresh(t, Options{})
		if _, err := s.Land(context.Background(), spaceMovesOf()); err != nil {
			t.Fatal(err)
		}
		s.Close()
		raw := sqliteRaw(t, path)
		if _, err := raw.Exec(c.change); err != nil {
			t.Fatal(name, err)
		}
		raw.Close()
		before, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		s, err = Open(context.Background(), path, storagetest.Rules(), Options{})
		if c.opens {
			if err != nil {
				t.Fatalf("%s: refused: %v", name, err)
			}
			spaceMovesWant(t, s, storage.SpaceBoundary{Version: "1", SpaceMove: storage.SpaceMove{Old: "dev", New: "~/alice/dev"}})
			s.Close()
			continue
		}
		if err == nil {
			s.Close()
			t.Fatalf("%s: opened", name)
		}
		if after, _ := os.ReadFile(path); !strings.Contains(err.Error(), "not a store") || !strings.Contains(err.Error(), "no table space_moves") || !strings.Contains(err.Error(), "make the wiki anew") || string(after) != string(before) {
			t.Errorf("%s: %v; the file changed: %v", name, err, string(after) != string(before))
		}
	}
}
