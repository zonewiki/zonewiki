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
	d, err := st.LandWrites(context.Background(), Landing{User: "alice", Message: message, Writes: writes})
	if err != nil || d.Version == "" {
		t.Fatalf("%s: %+v, %v", message, d, err)
	}
	return string(d.Version)
}

// On SQLite a version's moves and files are read as its history names
// versions (a decimal number), not only for git's sha: a move is the
// move, not a deletion and a creation apart; a version not in the
// history's form is not asked.
func TestOnSQLiteAVersionsMovesAreReadByItsOwnID(t *testing.T) {
	st := openStoreSQLite(t)
	text := "# A\n"
	wrote := x5Land(t, st, "Add a", storage.Write{Rel: "a.md", Text: &text})
	moved := x5Land(t, st, "Move a", storage.Write{Rel: "b.md", From: "a.md"})
	asked := []string{moved, "../" + moved, "-1", ""}
	if got, want := st.CommitsRenames(asked), map[string]map[string]string{moved: {"a.md": "b.md"}}; !maps.EqualFunc(got, want, maps.Equal) {
		t.Errorf("CommitsRenames: %v, want %v", got, want)
	}
	got := st.CommitsChanges(asked)
	if len(got) != 1 || len(got[moved]) != 2 || got[moved][0] != (FileChange{Path: "a.md", Kind: byte(storage.Removed)}) || got[moved][1] != (FileChange{Path: "b.md", Kind: byte(storage.Added)}) {
		t.Errorf("CommitsChanges: %v, want a.md removed and b.md added by %s", got, moved)
	}
	if added, deleted, old, err := st.RenamedTo(moved, "b.md"); err != nil || old != "a.md" || added != 0 || deleted != 0 {
		t.Errorf("RenamedTo: %d %d %q %v, want a.md", added, deleted, old, err)
	}
	if _, _, old, err := st.RenamedTo("../"+moved, "b.md"); err == nil || old != "" {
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
