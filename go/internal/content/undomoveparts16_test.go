package content

import (
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/shared"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/storage"
)

// undoMoveParts16Refused: alice's undo of each store's newest commit
// alone (a part of the move just made) is refused in words saying what
// moved (want), and no store's head moves.
func undoMoveParts16Refused(t *testing.T, ph shared.PagesHeld, cn *Content, want string) {
	t.Helper()
	for _, key := range []storage.StoreKey{"dev", "main"} {
		head := versionsPrintedHead(t, cn, key)
		_, err := cn.UndoChangesOp(ph, access.AsUser("alice"), []storage.VersionAt{{Store: key, ID: head}}, "", nil)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("alice's undo of %s's part of the move: %v; want refused, %q", key, err, want)
		}
		if now := versionsPrintedHead(t, cn, key); now != head {
			t.Errorf("%s's head moved to %s after the refused undo", key, now)
		}
	}
}

// A task moved from a list of main's to one of dev's lands as two
// commits, one per store, marked Zone-Move (4g1): an undo of either alone
// would leave the task in both stores or in neither, so each is refused
// in the words for tasks.
func TestUndoRefusesAPartOfATaskMoveAcrossStores(t *testing.T) {
	cn, _ := versionsPrintedSplit(t)
	accesstest.Groups(t, cn.Access, nil, "alice:dev,main")
	alice := access.AsUser("alice")
	ph := sharedtest.HoldPages(t, cn)
	board, err := cn.CreateListOp(ph, alice, "board", false, false, "", "")
	if err != nil {
		t.Fatal(err)
	}
	task, devboard := undoAcrossDevTask(t, ph, cn, "", "In dev")
	data := jsonobj.Obj{}
	data.Set("title", "Moves")
	data.Set("list", board)
	moving, err := cn.CreateTask(alice, data, "Create task")
	if err != nil {
		t.Fatal(err)
	}
	if err := moveTask(cn, "alice", moving.ID, devboard, sharedtest.ConfirmOf(t, moveTask(cn, "alice", moving.ID, devboard, ""), devboard)); err != nil {
		t.Fatalf("the task's move to dev's list: %v", err)
	}
	if got := openByID(cn, "alice")[moving.ID]; got == nil || got.Owner != task.Owner {
		t.Fatalf("the task after the move: %+v; want dev's, as %s is", got, task.ID)
	}
	undoMoveParts16Refused(t, ph, cn, "moved or changed tasks")
}

// A list moved from main to dev lands as two commits marked Zone-Move
// (4g2): an undo of either alone is refused as a list moved.
func TestUndoRefusesAPartOfAListMoveAcrossStores(t *testing.T) {
	cn, _ := versionsPrintedSplit(t)
	accesstest.Groups(t, cn.Access, nil, "alice:dev,main")
	alice := access.AsUser("alice")
	ph := sharedtest.HoldPages(t, cn)
	board, err := cn.CreateListOp(ph, alice, "board", false, false, "", "")
	if err != nil {
		t.Fatal(err)
	}
	data := jsonobj.Obj{}
	data.Set("title", "On the board")
	data.Set("list", board)
	if _, err := cn.CreateTask(alice, data, "Create task"); err != nil {
		t.Fatal(err)
	}
	_, asked := cn.SetListPlaceOp(ph, alice, "board", "dev", "", "")
	if moved, err := cn.SetListPlaceOp(ph, alice, "board", "dev", sharedtest.AskDigest(t, asked), ""); err != nil || moved.Ref != "dev/board" {
		t.Fatalf("the list's move to dev: %+v, %v", moved, err)
	}
	undoMoveParts16Refused(t, ph, cn, "moved a list")
}
