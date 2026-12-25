//go:build sqlitestore

package store

import (
	"context"
	"maps"
	"testing"
	"zonewiki/internal/storage"
)

// x5Land: lands writes on st as alice, failing the test where it can't;
// the version it made.
func x5Land(t *testing.T, st *Store, message string, writes ...storage.Write) string {
	t.Helper()
	d, err := st.LandWrites(context.Background(), Landing{User: "alice", Message: subjectMadeUp(message), Writes: writes})
	if err != nil || d.Version == "" {
		t.Fatalf("%s: %+v, %v", message, d, err)
	}
	return string(d.Version)
}

// On SQLite a version's moves and files are read as its history names
// versions (a decimal number), not only for git's sha: a move is the
// move, not a deletion and a creation apart; a version not in the
// history's form has nothing.
func TestOnSQLiteAVersionsMovesAreReadByItsOwnID(t *testing.T) {
	st := openStoreSQLite(t)
	text := "# A\n"
	wrote := x5Land(t, st, "Add a", storage.Write{Rel: "main/a.md", Text: &text})
	moved := x5Land(t, st, "Move a", storage.Write{Rel: "main/b.md", From: "main/a.md"})
	cs, err := portChangesOf(st, []string{moved}, true)
	if got, want := portMoves(cs), map[string]map[string]string{moved: {"main/a.md": "main/b.md"}}; err != nil || !maps.EqualFunc(got, want, maps.Equal) {
		t.Errorf("moves: %v %v, want %v", got, err, want)
	}
	cs, err = portChangesOf(st, []string{moved}, false)
	if got := FilesOf(cs[moved]); err != nil || len(got) != 2 || got[0] != (FileChange{Path: "main/a.md", Kind: byte(storage.Removed)}) || got[1] != (FileChange{Path: "main/b.md", Kind: byte(storage.Added)}) {
		t.Errorf("files: %v %v, want a.md removed and b.md added by %s", got, err, moved)
	}
	for _, junk := range []string{"../" + moved, "-1"} {
		if got, _ := portChangesOf(st, []string{junk}, true); len(got) != 0 {
			t.Errorf("Changes of %q: %v, want none", junk, got)
		}
	}
	if added, deleted, old, err := portRenamedTo(st, moved, "main/b.md"); err != nil || old != "main/a.md" || added != 0 || deleted != 0 {
		t.Errorf("RenamedTo: %d %d %q %v, want a.md", added, deleted, old, err)
	}
	if _, _, old, err := portRenamedTo(st, "../"+moved, "main/b.md"); err == nil || old != "" {
		t.Errorf("RenamedTo of no version: %q %v, want refused", old, err)
	}
	after := func(v string) int {
		ids, err := portIDs(st, storage.LogAsk{In: storage.Whole(), After: storage.Version(v)})
		if err != nil {
			return -1
		}
		return len(ids)
	}
	if far, near, none := after(wrote), after(moved), after("../"+wrote); far <= near || none != -1 {
		t.Errorf("versions after the first: %d, after the move: %d, after a version not its own: %d", far, near, none)
	}
}
