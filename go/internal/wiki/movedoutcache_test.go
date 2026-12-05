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
	t.Parallel()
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

// Remove all I may: one write takes every entry of the space's Moved out
// that the asker may remove (mayRemoveMoved) out, of every list, and
// leaves the others; who may remove none is told as for one entry, and
// who isn't in the space as for a list there is none of.
func TestRemoveAllIMay(t *testing.T) {
	t.Parallel()
	wk := taskMoveWiki(t)
	garden := taskmodel.GroupOwner("garden")
	if _, err := wk.CreateListOp(AsUser("alice"), "rows", false, false, "garden", ""); err != nil {
		t.Fatal(err)
	}
	bobs := newTestTask(t, wk, "bob", "Weed", false, "list", "garden/beds")
	moveWithYes(t, wk, "bob", bobs.ID, "wide/all")
	for _, l := range []string{"garden/beds", "garden/rows"} {
		x := newTestTask(t, wk, "alice", "Sow", false, "list", l)
		moveWithYes(t, wk, "alice", x.ID, "yard/plots")
	}
	count := func() int {
		m, err := wk.readMovedOut(wk.movedOutPath(garden), garden)
		if err != nil {
			t.Fatal(err)
		}
		return len(m.Entries)
	}
	if count() != 3 {
		t.Fatalf("entries: %d", count())
	}
	n, err := wk.RemoveAllMovedOut(AsUser("bob"), "garden/beds", "")
	if err != nil || n != 1 || count() != 2 {
		t.Errorf("bob's: %d %v, left %d", n, err, count())
	}
	one := wk.RemoveMovedOut(AsUser("bob"), "garden/beds", movedOutOf(t, wk, "bob", "garden/beds")[0].ID, "")
	if _, err := wk.RemoveAllMovedOut(AsUser("bob"), "garden/beds", ""); err == nil || one == nil || err.Error() != one.Error() {
		t.Errorf("bob, who may remove none: %v, as for one: %v", err, one)
	}
	outside := wk.RemoveMovedOut(AsUser("carol"), "garden/beds", "x", "")
	if _, err := wk.RemoveAllMovedOut(AsUser("carol"), "garden/beds", ""); err == nil || outside == nil || err.Error() != outside.Error() {
		t.Errorf("carol, outside: %v, as for one: %v", err, outside)
	}
	if n, err := wk.RemoveAllMovedOut(AsUser("alice"), "garden/beds", ""); err != nil || n != 2 || count() != 0 {
		t.Errorf("alice's: %d %v, left %d", n, err, count())
	}
}
