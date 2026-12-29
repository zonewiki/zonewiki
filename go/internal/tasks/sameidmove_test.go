package tasks

import (
	"errors"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/shared"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/tasklogic"
	"zonewiki/internal/taskmodel"
)

// A task moved, alone or with its list, to a space that has another of its
// id is refused, nothing written, wherever the other lies there: one owner's
// files keep one task of an id.
func TestAMoveBesideATaskOfTheSameIDIsRefused(t *testing.T) { sameIDMoveRefused(t) }

func TestSQLiteAMoveBesideATaskOfTheSameIDIsRefused(t *testing.T) {
	storetest.OnSQLite(t, writersSQLiteOpen, "TestAMoveBesideATaskOfTheSameIDIsRefused")
	sameIDMoveRefused(t)
}

func sameIDMoveRefused(t *testing.T) {
	main, garden, alice := taskmodel.SharedOwner(), taskmodel.SpaceOwner("garden"), access.AsUser("alice")
	for move, do := range map[string]func(cn *Tasks) error{
		"task":          func(cn *Tasks) error { return sameIDUpdate(cn, "list", "garden/beds") },
		"list's delete": func(cn *Tasks) (err error) { return partDeleteAgain(cn, "board", "garden/beds") },
		"list": func(cn *Tasks) (err error) {
			cn.WithPagesLocked(func(ph shared.PagesHeld) {
				_, err = cn.SetListPlaceOp(ph, alice, "board", "garden", "", "")
				if ask := (*shared.AskError)(nil); errors.As(err, &ask) {
					_, err = cn.SetListPlaceOp(ph, alice, "board", "garden", ask.Digest(), "")
				}
			})
			return err
		},
	} {
		for there, c := range map[string]struct {
			file, closed, state string
			both                bool // the one that moves is archived too, in the same month
		}{
			"open":          {"tasks.json", "", " open", false},
			"archived":      {"closed-2020-01.json", "2020-01-05T10:00:00", " closed", false},
			"both archived": {"closed-2020-01.json", "2020-01-05T10:00:00", " closed", true},
		} {
			t.Run(move+", "+there, func(t *testing.T) {
				cn := sameIDWiki(t, nil)
				if c.both {
					sameIDOn(t, cn, main, "board", c.file, c.closed)
				} else {
					sameIDOn(t, cn, main, "board", "tasks.json", "")
				}
				sameIDOn(t, cn, garden, "beds", c.file, c.closed)
				if err := do(cn); err == nil || !strings.Contains(err.Error(), "another task with the same id") {
					t.Errorf("answered %v", err)
				}
				if got := sameIDHeld(t, cn, main); got != "On board"+map[bool]string{true: " closed", false: " open"}[c.both] {
					t.Errorf("main's is %q", got)
				}
				if got := sameIDHeld(t, cn, garden); got != "On beds"+c.state {
					t.Errorf("garden's is %q", got)
				}
				if _, ok := cn.TaskLists(alice)["board"]; !ok {
					t.Error("the list is gone")
				}
			})
		}
	}
}

// The undo of a move back to where another task of the id lies by now is
// refused, as one changed since.
func TestAnUndoOfAMoveBesideATaskOfTheSameIDIsRefused(t *testing.T) { sameIDUndoRefused(t) }

func TestSQLiteAnUndoOfAMoveBesideATaskOfTheSameIDIsRefused(t *testing.T) {
	storetest.OnSQLite(t, writersSQLiteOpen, "TestAnUndoOfAMoveBesideATaskOfTheSameIDIsRefused")
	sameIDUndoRefused(t)
}

func sameIDUndoRefused(t *testing.T) {
	inbox, journal := taskmodel.UserOwner("alice"), taskmodel.PrivateSpaceOwner("alice", "journal")
	for _, another := range []bool{false, true} {
		puts := []sameIDPut{{journal, "tasks", sameIDWritten, ""}}
		if another {
			puts = append(puts, sameIDPut{inbox, "tasks", sameIDWritten, ""})
		}
		cn := sameIDWiki(t, puts)
		cn.TaskFiles.Lock()
		active, _, err := cn.TaskFiles.ReadTaskForWriteLocked(access.AsUser("alice"), taskmodel.TaskRef{ID: sameIDWritten})
		if err != nil {
			t.Fatal(err)
		}
		var left *access.Task
		for _, x := range active {
			if x.Owner == journal {
				left = x.Clone()
			}
		}
		to := left.Clone()
		to.Owner = inbox
		tw, err := cn.TaskUndoLocked(access.AsUser("alice"), []*tasklogic.TaskUndo{{ID: sameIDWritten, To: to, Left: left}})
		cn.TaskFiles.Unlock()
		if another != (err != nil && strings.Contains(err.Error(), "changed again since")) {
			t.Errorf("another there %v: %+v, %v", another, tw, err)
		}
	}
}

// The undo of an archived task's move back to where another of its id lies
// in the same month's archive, which the write reads only to file it there,
// is refused, both kept.
func TestAnUndoOfAnArchivedMoveKeepsTheOneThere(t *testing.T) { sameIDUndoArchived(t) }

func TestSQLiteAnUndoOfAnArchivedMoveKeepsTheOneThere(t *testing.T) {
	storetest.OnSQLite(t, writersSQLiteOpen, "TestAnUndoOfAnArchivedMoveKeepsTheOneThere")
	sameIDUndoArchived(t)
}

func sameIDUndoArchived(t *testing.T) {
	inbox, journal, alice := taskmodel.UserOwner("alice"), taskmodel.PrivateSpaceOwner("alice", "journal"), access.AsUser("alice")
	const closed = `,"closed_at":"2020-01-05T10:00:00"`
	cn := sameIDWiki(t, []sameIDPut{{inbox, "closed-2020-01", sameIDWritten, closed}, {journal, "closed-2020-01", sameIDWritten, closed}})
	_, _, left, err := findForWriteSameID(cn, alice, sameIDWritten)
	if err != nil {
		t.Fatal(err)
	}
	to := left.Clone()
	if to.Owner = inbox; left.Owner == inbox {
		to.Owner = journal
	}
	cn.TaskFiles.Lock()
	tw, err := cn.TaskUndoLocked(alice, []*tasklogic.TaskUndo{{ID: sameIDWritten, To: to, Left: left.Clone()}})
	if err == nil {
		err = cn.TaskFiles.WriteBothLocked(alice, tw.Active, tw.Closed, "Undo")
	}
	cn.TaskFiles.Unlock()
	if !errors.Is(err, taskfiles.ErrIDTaken) {
		t.Errorf("answered %v", err)
	}
	for _, o := range []access.Owner{inbox, journal} {
		if got := sameIDHeld(t, cn, o); got != "of "+o.String()+" closed" {
			t.Errorf("%s's is %q", o, got)
		}
	}
}

// An archived task moved within its space onto an older copy of itself takes
// its place, also where another owner has a task of its id.
func TestAnArchivedTaskReplacesItsOwnOldCopy(t *testing.T) { sameIDOwnOldCopy(t) }

func TestSQLiteAnArchivedTaskReplacesItsOwnOldCopy(t *testing.T) {
	storetest.OnSQLite(t, writersSQLiteOpen, "TestAnArchivedTaskReplacesItsOwnOldCopy")
	sameIDOwnOldCopy(t)
}

func sameIDOwnOldCopy(t *testing.T) {
	main, garden := taskmodel.SharedOwner(), taskmodel.SpaceOwner("garden")
	for name, another := range map[string]bool{"alone": false, "beside another's": true} {
		t.Run(name, func(t *testing.T) {
			const beside = "0a1b2c3d-0000-4000-8000-0000000000b7"
			cn := sameIDWiki(t, nil)
			const at = "2020-01-05T10:00:00"
			storeTasksByHand(t, cn, cn.TaskFiles.PathIn(main, "board", "closed-2020-01.json"),
				&access.Task{ID: sameIDWritten, Title: "On board", List: "board", Owner: main, ClosedAt: at}, &access.Task{ID: beside, Title: "Beside", List: "board", Owner: main, ClosedAt: at})
			sameIDOn(t, cn, main, "later", "closed-2020-01.json", at)
			want := ""
			if another {
				sameIDOn(t, cn, garden, "beds", "tasks.json", "")
				want = "On beds open"
			}
			alice := access.AsUser("alice")
			cn.TaskFiles.Lock()
			// Both asked for: board's archive is read whichever task of the id is found first, later's isn't.
			active, closed, err := cn.TaskFiles.ReadTasksForWriteLocked(alice, taskmodel.RefsOf(map[string]bool{sameIDWritten: true, beside: true}))
			if err != nil || len(closed) != 2 {
				t.Fatalf("read %d closed tasks, %v", len(closed), err)
			}
			for _, x := range closed {
				x.List = "later"
			}
			err = cn.TaskFiles.WriteBothLocked(alice, active, closed, "Move")
			cn.TaskFiles.Unlock()
			if err != nil {
				t.Fatal(err)
			}
			if got := sameIDHeld(t, cn, main); got != "On board closed" {
				t.Errorf("main's is %q", got)
			}
			if got := sameIDHeld(t, cn, garden); got != want {
				t.Errorf("garden's is %q, want %q", got, want)
			}
		})
	}
}
