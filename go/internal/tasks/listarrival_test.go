package tasks

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/shared"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/tasklogic"
)

// listArrivalWay: a write by alice that takes the task id somewhere, first
// with no yes (ask nil), then with the one to what it asked.
type listArrivalWay func(cn *Tasks, ph shared.PagesHeld, id string, ask *shared.AskError) error

// listArrivalMove: the task moved to the list to.
func listArrivalMove(to string) listArrivalWay {
	return func(cn *Tasks, _ shared.PagesHeld, id string, ask *shared.AskError) error {
		if ask != nil {
			return moveTask(cn, "alice", id, to, ask.Yes())
		}
		return moveTask(cn, "alice", id, to, "")
	}
}

// listArrivalList: op, on the task's whole list.
func listArrivalList(op func(cn *Tasks, ph shared.PagesHeld, yes string) error) listArrivalWay {
	return func(cn *Tasks, ph shared.PagesHeld, _ string, ask *shared.AskError) error {
		if ask != nil {
			return op(cn, ph, ask.Digest())
		}
		return op(cn, ph, "")
	}
}

// listArrivalDelete: the list from deleted, its tasks into board.
func listArrivalDelete(from string) listArrivalWay {
	return listArrivalList(func(cn *Tasks, ph shared.PagesHeld, yes string) error {
		_, err := cn.DeleteListOp(ph, access.AsUser("alice"), from, "board", false, yes, "")
		return err
	})
}

// listArrivalEvents: what the history of the task id says, in order.
func listArrivalEvents(cn *Tasks, id string) string {
	var out []string
	for _, e := range cn.TaskFiles.Find(id).History {
		out = append(out, e.Event)
	}
	return strings.Join(out, " ")
}

// Each way into a shared list logs one "listed", which names no place, and
// is told once to who follows the list. A list that moves whole, or is made
// shared, takes its tasks along: they say "moved" or "shared" as a task that
// goes alone, and nobody is told that each was added.
func TestEachWayIntoAListIsLoggedAndToldOnce(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		from, follows, into string // the list bob follows; the task's list after
		way                 listArrivalWay
		events, news        string // after "created"; what bob is told
	}{
		"filed":                                 {"private/own", "board", "board", listArrivalMove("board"), "shared assigned listed", "alice added it"},
		"moved within the space":                {"later", "board", "board", listArrivalMove("board"), "listed", "alice added it"},
		"moved from another space":              {"garden/beds", "board", "board", listArrivalMove("board"), "moved listed", "alice added it"},
		"its list deleted":                      {"later", "board", "board", listArrivalDelete("later"), "listed", "alice added it"},
		"its list deleted into another space's": {"garden/beds", "board", "board", listArrivalDelete("garden/beds"), "moved listed", "alice added it"},
		"its private list deleted":              {"private/own", "board", "board", listArrivalDelete("private/own"), "shared assigned listed", "alice added it"},
		"into a private list":                   {"private/own", "board", "", listArrivalMove("inbox"), "", ""},
		"its list moved to another space": {"garden/beds", "garden/beds", "beds", listArrivalList(func(cn *Tasks, ph shared.PagesHeld, yes string) error {
			_, err := cn.SetListPlaceOp(ph, access.AsUser("alice"), "garden/beds", "", yes, "")
			return err
		}), "moved", ""},
		"its list made shared": {"private/own", "board", "own", listArrivalList(func(cn *Tasks, ph shared.PagesHeld, yes string) error {
			_, err := cn.ShareListOp(ph, access.AsUser("alice"), "private/own", "", yes, "")
			return err
		}), "shared assigned", ""},
	} {
		t.Run(name, func(t *testing.T) {
			cn := taskMoveWiki(t)
			storetest.GitOn(t, cn.Store) // a move across spaces needs history
			now := clock(t, cn, time.Date(2026, 7, 20, 9, 0, 0, 0, time.UTC))
			ph := sharedtest.HoldPages(t, cn)
			task := newTestTask(t, ph, cn, "alice", "Sow", false, "list", c.from)
			*now = now.Add(24 * time.Hour)
			bob := access.AsUser("bob")
			if _, err := cn.FollowListOp(bob, c.follows, true); err != nil {
				t.Fatal(err)
			}
			*now = now.Add(24 * time.Hour)
			err := c.way(cn, ph, task.ID, nil)
			if ask := (*shared.AskError)(nil); errors.As(err, &ask) {
				err = c.way(cn, ph, task.ID, ask)
			}
			if err != nil {
				t.Fatal(err)
			}
			got := cn.TaskFiles.Find(task.ID)
			if events := listArrivalEvents(cn, task.ID); got.List != c.into || events != strings.TrimSpace("created "+c.events) {
				t.Errorf("in %q, its history %q; want %q, created %q", got.List, events, c.into, c.events)
			}
			if e := got.History[len(got.History)-1]; e.Event == "listed" && (e.By != "alice" || e.From != "" || e.To != "") {
				t.Errorf("the entry says %+v", e)
			}
			if said := tasklogic.NewsText(cn.NewsAll(got, bob), "you", " · "); said != c.news {
				t.Errorf("bob is told %q, want %q", said, c.news)
			}
		})
	}
}

// An import adds its tasks to a list as any way in; a task deleted and
// imported back comes back as it was, and one in an Inbox says nothing.
func TestAnImportIntoAListIsAWayIn(t *testing.T) {
	t.Parallel()
	cn := taskMoveWiki(t)
	ph := sharedtest.HoldPages(t, cn)
	alice := access.AsUser("alice")
	imported := func(file, list string) string {
		t.Helper()
		got, err := cn.ImportTasksOp(ph, alice, json.RawMessage(file), list, "", "", "")
		if err != nil || len(got.IDs) != 1 {
			t.Fatalf("import: %+v, %v", got, err)
		}
		return listArrivalEvents(cn, got.IDs[0])
	}
	if got := imported(`[{"title": "Milk"}]`, "board"); got != "listed" {
		t.Errorf("into a shared list: %q", got)
	}
	if got := imported(`[{"title": "Bread"}]`, "inbox"); got != "" {
		t.Errorf("into the Inbox: %q", got)
	}
	task := newTestTask(t, ph, cn, "alice", "Sow", false, "list", "board")
	file, err := json.Marshal([]any{cn.APITaskFor(alice, task)})
	if err != nil {
		t.Fatal(err)
	}
	if err := cn.DeleteTask(alice, task.ID, "Delete"); err != nil {
		t.Fatal(err)
	}
	if got := imported(string(file), "board"); got != "created" {
		t.Errorf("deleted and imported back: %q", got)
	}
}

// The undo of a move within a space takes its entry back, and leaves none
// for itself; one whose task was moved on since stays.
func TestTheUndoOfAMoveTakesItsEntryBack(t *testing.T) {
	t.Parallel()
	for name, on := range map[string]bool{"as it was left": false, "moved on since": true} {
		cn := taskMoveWiki(t)
		ph := sharedtest.HoldPages(t, cn)
		alice := access.AsUser("alice")
		mustList(t, ph, cn, "alice", "third", false)
		task := newTestTask(t, ph, cn, "alice", "Sow", false, "list", "later")
		undos := tasklogic.Undos{}
		if _, err := cn.ChangeTask(alice, task.ID, tasklogic.TaskChange{Data: changeTaskData(`{"list": "board"}`), Undos: undos}); err != nil {
			t.Fatal(err)
		}
		list, events := "later", "created"
		if on {
			if err := moveTask(cn, "bob", task.ID, "third", ""); err != nil {
				t.Fatal(err)
			}
			list, events = "third", "created listed listed"
		}
		if _, err := cn.ChangeTask(alice, task.ID, tasklogic.TaskChange{Data: undoFieldsOf(t, undos, task.ID, "")}); err != nil {
			t.Fatal(err)
		}
		if got := cn.TaskFiles.Find(task.ID).List; got != list || listArrivalEvents(cn, task.ID) != events {
			t.Errorf("%s: in %q, its history %q; want %q, %q", name, got, listArrivalEvents(cn, task.ID), list, events)
		}
	}
}

// Who moves a whole list, or deletes it into another, hasn't read its tasks:
// what was news to them on each still is.
func TestAListsMoveReadsNoneOfItsTasksNews(t *testing.T) {
	t.Parallel()
	for name, way := range map[string]listArrivalWay{
		"moved to another space": listArrivalList(func(cn *Tasks, ph shared.PagesHeld, yes string) error {
			_, err := cn.SetListPlaceOp(ph, access.AsUser("alice"), "garden/beds", "", yes, "")
			return err
		}),
		"deleted into another space's": listArrivalDelete("garden/beds"),
	} {
		t.Run(name, func(t *testing.T) {
			cn := taskMoveWiki(t)
			storetest.GitOn(t, cn.Store) // a move across spaces needs history
			now := clock(t, cn, time.Date(2026, 7, 20, 9, 0, 0, 0, time.UTC))
			ph := sharedtest.HoldPages(t, cn)
			task := newTestTask(t, ph, cn, "alice", "Sow", false, "list", "garden/beds")
			*now = now.Add(time.Hour)
			if _, err := cn.UpdateTask(access.AsUser("bob"), task.ID, changeTaskData(`{"due_date": "2026-08-01"}`), ""); err != nil {
				t.Fatal(err)
			}
			*now = now.Add(time.Hour)
			err := way(cn, ph, task.ID, nil)
			if ask := (*shared.AskError)(nil); errors.As(err, &ask) {
				err = way(cn, ph, task.ID, ask)
			}
			if err != nil {
				t.Fatal(err)
			}
			got := cn.TaskFiles.Find(task.ID)
			if said := tasklogic.NewsText(cn.NewsAll(got, access.AsUser("alice")), "you", " · "); !got.Owner.Shared() || said != "bob changed the due date" {
				t.Errorf("in %q of %q, alice is told %q", got.List, got.Owner, said)
			}
		})
	}
}
