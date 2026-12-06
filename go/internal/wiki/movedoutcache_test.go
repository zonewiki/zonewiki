package wiki

import (
	"os"
	"testing"
	"zonewiki/internal/taskmodel"
)

// fillMovedOut: the Moved out of owner's space with n more copies of its
// first entry, each of its own id, listed under list.
func fillMovedOut(t *testing.T, wk *Wiki, owner Owner, list string, n int) {
	t.Helper()
	path := wk.movedOutPath(owner)
	m, err := wk.readMovedOut(path, owner)
	if err != nil || len(m.Entries) == 0 {
		t.Fatalf("Moved out: %v %v", m, err)
	}
	for range n {
		e := *m.Entries[0]
		e.ID, e.List = UUID4(), list
		m.Entries = append(m.Entries, &e)
	}
	if err := m.write(wk, path); err != nil {
		t.Fatal(err)
	}
}

// A move's check of whether the space it leaves has room in its Moved out
// (mayKeepMovedOut) costs a look at the file, not a parse: what it lists
// is kept once read, and set by every write of it, so a check right after
// a move is right without a parse; a hand edit is seen by the file's size
// and time.
func TestAMovesCheckParsesMovedOutOnce(t *testing.T) {
	t.Parallel()
	wk := taskMoveWiki(t)
	a := newTestTask(t, wk, "alice", "Sow", false, "list", "board")
	moveWithYes(t, wk, "alice", a.ID, "garden/beds")
	fillMovedOut(t, wk, taskmodel.SharedOwner, "board", 200)
	if err := wk.mayKeepMovedOut(taskmodel.SharedOwner); err != nil {
		t.Fatal(err)
	}
	before := wk.movedOutParses.Load()
	for range 3 {
		if err := wk.mayKeepMovedOut(taskmodel.SharedOwner); err != nil {
			t.Fatal(err)
		}
	}
	if n := wk.movedOutParses.Load() - before; n != 0 {
		t.Errorf("a check parsed Moved out %d times again", n)
	}
	b := newTestTask(t, wk, "alice", "Reap", false, "list", "later")
	moveWithYes(t, wk, "alice", b.ID, "garden/beds")
	before = wk.movedOutParses.Load()
	if err := wk.mayKeepMovedOut(taskmodel.SharedOwner); err != nil {
		t.Fatal(err)
	}
	if n := wk.movedOutParses.Load() - before; n != 0 {
		t.Errorf("a check after a move parsed Moved out %d times", n)
	}
	// By hand: the file made unreadable.
	if err := os.WriteFile(wk.movedOutPath(taskmodel.SharedOwner), []byte(`{not json`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := wk.mayKeepMovedOut(taskmodel.SharedOwner); err == nil {
		t.Error("a hand edit isn't seen")
	}
}
