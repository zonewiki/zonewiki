package tasks

import (
	"errors"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/place"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/tasklogic"
	"zonewiki/internal/taskmodel"
)

// A list whose task's files can't go along isn't shared, moved or deleted
// into another space's list: refused in Zonewiki's words, which its dialog
// says again, the list, its task and its files where they were.
func TestAListWhoseTasksFilesCantGoStaysOnEveryStore(t *testing.T) {
	alice, garden := access.AsUser("alice"), taskmodel.SpaceOwner("garden")
	type op func(cn *Tasks, ph shared.PagesHeld, yes string) error
	for _, c := range []struct {
		name    string
		private bool
		into    string // the list the refusal names
		do      op
		check   func(cn *Tasks) error // what its dialog says again, with no yes
	}{
		{"shared", true, "herbs", func(cn *Tasks, ph shared.PagesHeld, yes string) error {
			_, err := cn.ShareListOp(ph, alice, "private/herbs", "garden", yes, "")
			return err
		}, func(cn *Tasks) error { return cn.CheckShareList(alice, "private/herbs", "garden") }},
		{"moved", false, "herbs", func(cn *Tasks, ph shared.PagesHeld, yes string) error {
			_, err := cn.SetListPlaceOp(ph, alice, "herbs", "garden", yes, "")
			return err
		}, func(cn *Tasks) error { return cn.CheckListPlace(alice, "herbs", "garden") }},
		{"deleted", true, "beds", func(cn *Tasks, ph shared.PagesHeld, yes string) error {
			_, err := cn.DeleteListOp(ph, alice, "private/herbs", "garden/beds", true, yes, "")
			return err
		}, func(cn *Tasks) error { return cn.CheckListDelete(alice, "private/herbs", "garden/beds", true) }},
	} {
		t.Run(c.name, func(t *testing.T) {
			foldersOnStores(t, func(t *testing.T, cn *Tasks) {
				storetest.GitOn(t, cn.Store, "garden", "~/alice/home")
				ph := sharedtest.HoldPages(t, cn)
				if _, err := cn.CreateListOp(ph, alice, "beds", false, false, "garden", ""); err != nil {
					t.Fatal(err)
				}
				herbs := mustList(t, ph, cn, "alice", "herbs", c.private)
				task := newTestTask(t, ph, cn, "alice", "Sow", c.private, "list", herbs)
				scan := layouttest.Uploads(layouttest.TaskFiles(place.OwnerFolder(task.Owner), task.ID), "scan.png")
				accesstest.ByHand(t, cn.Access, scan, plaintest.TextPtr("scan"))
				inTheWay := layouttest.Uploads(layouttest.TaskFiles(place.OwnerFolder(garden), task.ID))
				accesstest.ByHand(t, cn.Access, inTheWay, plaintest.TextPtr("in the way"))

				err := c.do(cn, ph, "")
				if ask := (*shared.AskError)(nil); errors.As(err, &ask) {
					err = c.do(cn, ph, ask.Digest())
				}
				want := refusal.RefuseAs(refusal.RefusedConflict, msgTaskFilesStay, c.into, layouttest.TaskFiles(place.OwnerFolder(garden), task.ID))
				for how, err := range map[string]error{"done": err, "asked by its dialog": c.check(cn)} {
					if !foldersRefused(err, refusal.RefusedConflict) || err.Error() != want.Error() {
						t.Errorf("%s with a file in the way: %v, want %v", how, err, want)
					}
				}
				if cn.TaskFiles.ReadLists(task.Owner).Find("herbs") == nil || cn.TaskFiles.ReadLists(garden).Find("herbs") != nil {
					t.Error("the list isn't where it was")
				}
				open, err := cn.TaskFiles.ReadOpenStrict(alice)
				if err != nil || len(open) != 1 || open[0].Owner != task.Owner || open[0].List != "herbs" || !open[0].IsOpen() {
					t.Errorf("the open tasks: %v, %v, want Sow in herbs as it was", open, err)
				}
				if at, err := cn.FileStore().Stat(t.Context(), scan); err != nil {
					t.Errorf("its file: %v, %v", at, err)
				}
			})
		})
	}
}

// An undo that takes a task back from its user's private space to their
// Inbox is refused, before anything is written, where its files can't go
// along.
func TestAnUndoWhoseFilesCantGoIsRefusedOnEveryStore(t *testing.T) {
	foldersOnStores(t, func(t *testing.T, cn *Tasks) {
		accesstest.WriteSpace(t, cn.Access, "~alice/journal", "title = Journal\n")
		storetest.GitOn(t, cn.Store, "garden", "~/alice/home", "~/alice/journal")
		listsContentJournalList(t, cn, "days")
		listsContentWriteTasks(t, cn, listsContentJournalOwner, &access.Task{ID: foldersTaskID, Title: "Sow", List: "days", Owner: listsContentJournalOwner})
		open, err := cn.TaskFiles.ReadOpenStrict(access.AsUser("alice"))
		if err != nil || len(open) != 1 {
			t.Fatalf("the open tasks: %v, %v", open, err)
		}
		left := open[0].Clone()
		to := left.Clone()
		to.List, to.Owner = "", taskmodel.UserOwner("alice")
		undo := func() error {
			cn.TaskFiles.Lock()
			defer cn.TaskFiles.Unlock()
			_, err := cn.TaskUndoLocked(access.AsUser("alice"), []*tasklogic.TaskUndo{{ID: left.ID, To: to, Left: left}})
			return err
		}
		accesstest.ByHand(t, cn.Access, layouttest.Uploads(layouttest.TaskFiles(place.OwnerFolder(left.Owner), left.ID), "scan.png"), plaintest.TextPtr("scan"))
		if err := undo(); err != nil {
			t.Fatalf("with nothing in the way: %v", err)
		}
		inTheWay := layouttest.Uploads(layouttest.TaskFiles(place.OwnerFolder(to.Owner), left.ID))
		accesstest.ByHand(t, cn.Access, inTheWay, plaintest.TextPtr("in the way"))
		if err, want := undo(), refusal.RefuseAs(refusal.RefusedConflict, msgTaskFilesStay, "inbox", layouttest.TaskFiles(place.OwnerFolder(to.Owner), left.ID)); !foldersRefused(err, refusal.RefusedConflict) || err.Error() != want.Error() {
			t.Errorf("with a file in the way: %v, want %v", err, want)
		}
	})
}
