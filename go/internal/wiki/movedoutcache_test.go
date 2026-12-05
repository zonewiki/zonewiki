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

// A view of a list asks whether its space's Moved out lists anything of it
// at the cost of a look at the file, not a parse: what it lists is kept
// once read, and set by every write of it, so a view right after a remove
// is right without a parse; a hand edit is seen by the file's size and
// time.
func TestAViewOfAListParsesMovedOutOnce(t *testing.T) {
	wk := taskMoveWiki(t)
	a := newTestTask(t, wk, "alice", "Sow", false, "list", "board")
	moveWithYes(t, wk, "alice", a.ID, "garden/beds")
	fillMovedOut(t, wk, taskmodel.SharedOwner, "board", 200)
	b := newTestTask(t, wk, "alice", "Reap", false, "list", "later")
	moveWithYes(t, wk, "alice", b.ID, "garden/beds")
	alice := AsUser("alice")
	if wk.MovedOutShown(alice, "board", "") != "board" || wk.MovedOutShown(alice, "later", "") != "later" {
		t.Fatal("not shown")
	}
	before := wk.movedOutParses.Load()
	for range 3 {
		if wk.MovedOutShown(alice, "board", "") != "board" || wk.MovedOutShown(alice, "later", "") != "later" || wk.MovedOutShown(alice, "devboard", "") != "" {
			t.Fatal("shown otherwise the second time")
		}
	}
	if n := wk.movedOutParses.Load() - before; n != 0 {
		t.Errorf("a view parsed Moved out %d times again", n)
	}
	if err := wk.RemoveMovedOut(alice, "later", onlyEntry(t, wk, "alice", "later").ID, ""); err != nil {
		t.Fatal(err)
	}
	before = wk.movedOutParses.Load()
	if wk.MovedOutShown(alice, "later", "") != "" || wk.MovedOutShown(alice, "board", "") != "board" {
		t.Error("after the remove")
	}
	if n := wk.movedOutParses.Load() - before; n != 0 {
		t.Errorf("a view after the remove parsed Moved out %d times", n)
	}
	// By hand: the file emptied of its entries.
	if err := os.WriteFile(wk.movedOutPath(taskmodel.SharedOwner), []byte(`{"entries": []}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if wk.MovedOutShown(alice, "board", "") != "" {
		t.Error("a hand edit isn't seen")
	}
}
