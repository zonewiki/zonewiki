package tasks

import (
	"errors"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/shared"
	"zonewiki/internal/store/storetest"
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
		for there, c := range map[string]struct{ file, closed, state string }{
			"open":     {"tasks.json", "", " open"},
			"archived": {"closed-2020-01.json", "2020-01-05T10:00:00", " closed"},
		} {
			t.Run(move+", "+there, func(t *testing.T) {
				cn := sameIDWiki(t, nil)
				sameIDOn(t, cn, main, "board", "tasks.json", "")
				sameIDOn(t, cn, garden, "beds", c.file, c.closed)
				if err := do(cn); err == nil || !strings.Contains(err.Error(), "another task with the same id") {
					t.Errorf("answered %v", err)
				}
				if got := sameIDHeld(t, cn, main); got != "On board open" {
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
		active, _, err := cn.TaskFiles.ReadTaskForWriteLocked(access.AsUser("alice"), sameIDWritten)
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
