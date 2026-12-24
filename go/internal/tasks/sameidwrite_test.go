package tasks

import (
	"errors"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/shared"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/taskmodel"
)

const sameIDWritten = "0a1b2c3d-0000-4000-8000-0000000000e5"

// sameIDHeld: owner's tasks of the id, open and closed, as their files hold
// them: each its title and state.
func sameIDHeld(t *testing.T, cn *Tasks, owner access.Owner) string {
	t.Helper()
	open, closed, err := cn.TaskFiles.OwnerTasksStrict(owner)
	if err != nil {
		t.Fatal(err)
	}
	var held []string
	for _, x := range append(open, closed...) {
		if x.ID == sameIDWritten {
			held = append(held, x.Title+map[bool]string{true: " open", false: " closed"}[x.IsOpen()])
		}
	}
	return strings.Join(held, ", ")
}

// sameIDUpdate: alice's write of the task by its id, a move's question said
// yes to.
func sameIDUpdate(cn *Tasks, key string, value any) error {
	data := jsonobj.Obj{}
	data.Set(key, value)
	_, err := cn.UpdateTask(access.AsUser("alice"), sameIDWritten, data, "")
	if ask := (*shared.AskError)(nil); errors.As(err, &ask) {
		data.Set("confirm", ask.Yes())
		_, err = cn.UpdateTask(access.AsUser("alice"), sameIDWritten, data, "")
	}
	return err
}

// What a write by an id takes out of the open or the closed tasks is the
// one it changes: another owner's task of that id stays as it is.
func TestAWriteByAnIDKeepsTheOtherOwnersTask(t *testing.T) { sameIDWriteKeepsTheOther(t) }

func TestSQLiteAWriteByAnIDKeepsTheOtherOwnersTask(t *testing.T) {
	storetest.OnSQLite(t, writersSQLiteOpen, "TestAWriteByAnIDKeepsTheOtherOwnersTask")
	sameIDWriteKeepsTheOther(t)
}

func sameIDWriteKeepsTheOther(t *testing.T) {
	main, garden := taskmodel.SharedOwner(), taskmodel.SpaceOwner("garden")
	inbox, journal := taskmodel.UserOwner("alice"), taskmodel.PrivateSpaceOwner("alice", "journal")
	const repeats = `,"due_date":"2026-01-05","recurrence":{"type":"daily"}`
	update := func(key string) func(cn *Tasks) error {
		return func(cn *Tasks) error { return sameIDUpdate(cn, key, true) }
	}
	for op, c := range map[string]struct {
		file, more, after string
		do                func(cn *Tasks) error
	}{
		"done":       {"tasks", "", " closed", update("completed")},
		"won't do":   {"tasks", "", " closed", update("wont_do")},
		"skip":       {"tasks", repeats, " closed", update("skip")},
		"reopen":     {"closed", `,"closed_at":"2099-01-01T00:00:00Z"`, " open", func(cn *Tasks) error { return sameIDUpdate(cn, "completed", false) }},
		"not won't":  {"closed", `,"closed_at":"2099-01-01T00:00:00Z","wont_do":true`, " open", func(cn *Tasks) error { return sameIDUpdate(cn, "wont_do", false) }},
		"delete":     {"tasks", "", "", func(cn *Tasks) error { return cn.DeleteTask(access.AsUser("alice"), sameIDWritten, "Delete task") }},
		"delete old": {"closed", `,"closed_at":"2099-01-01T00:00:00Z"`, "", func(cn *Tasks) error { return cn.DeleteTask(access.AsUser("alice"), sameIDWritten, "Delete task") }},
		"delete several": {"tasks", "", "", func(cn *Tasks) error {
			cn.TaskFiles.Lock()
			defer cn.TaskFiles.Unlock()
			return cn.DeleteTasksLocked(access.AsUser("alice"), map[string]bool{sameIDWritten: true}, "Delete tasks")
		}},
	} {
		for pair, owners := range map[string][2]access.Owner{"main and garden": {main, garden}, "main and Inbox": {main, inbox}, "Inbox and a private space": {inbox, journal}} {
			t.Run(op+", "+pair, func(t *testing.T) {
				var puts []sameIDPut
				for _, o := range owners {
					puts = append(puts, sameIDPut{o, c.file, sameIDWritten, `,"created_at":"2026-01-01T00:00:00Z"` + c.more})
				}
				cn := sameIDWiki(t, puts)
				_, _, first, err := findForWriteSameID(cn, access.AsUser("alice"), sameIDWritten)
				if err != nil {
					t.Fatal(err)
				}
				other := owners[0]
				if first.Owner == other {
					other = owners[1]
				}
				before := sameIDHeld(t, cn, other)
				if err := c.do(cn); err != nil {
					t.Fatal(err)
				}
				if got := sameIDHeld(t, cn, other); got != before || got == "" {
					t.Errorf("%s's is %q, was %q", other, got, before)
				}
				want := ""
				if c.after != "" {
					want = "of " + first.Owner.String() + c.after
				}
				if got := sameIDHeld(t, cn, first.Owner); got != want {
					t.Errorf("%s's is %q, want %q", first.Owner, got, want)
				}
			})
		}
	}
}

// A list deleted with its open tasks closed closes its own, and keeps a
// task of the same id in the Inbox.
func TestAListsDeleteKeepsTheOtherOwnersTask(t *testing.T) { sameIDListDelete(t) }

func TestSQLiteAListsDeleteKeepsTheOtherOwnersTask(t *testing.T) {
	storetest.OnSQLite(t, writersSQLiteOpen, "TestAListsDeleteKeepsTheOtherOwnersTask")
	sameIDListDelete(t)
}

func sameIDListDelete(t *testing.T) {
	inbox := taskmodel.UserOwner("alice")
	cn := sameIDWiki(t, []sameIDPut{{inbox, "tasks", sameIDWritten, ""}})
	sameIDOn(t, cn, taskmodel.SharedOwner(), "board", "tasks.json", "")
	cn.WithPagesLocked(func(ph shared.PagesHeld) {
		if _, err := cn.DeleteListOp(ph, access.AsUser("alice"), "board", "later", true, "", ""); err != nil {
			t.Fatal(err)
		}
	})
	if got := sameIDHeld(t, cn, inbox); got != "of "+inbox.String()+" open" {
		t.Errorf("the Inbox's is %q", got)
	}
	if got := sameIDHeld(t, cn, taskmodel.SharedOwner()); got != "On board closed" {
		t.Errorf("the list's is %q", got)
	}
}

// sameIDOn: the task of the id "On <list>" in file of owner's list, closed
// at that time ("": open).
func sameIDOn(t *testing.T, cn *Tasks, owner access.Owner, list, file, closed string) {
	t.Helper()
	storeTasksByHand(t, cn, cn.TaskFiles.PathIn(owner, list, file), &access.Task{ID: sameIDWritten, Title: "On " + list, List: list, Owner: owner, CreatedAt: "2026-01-01T00:00:00Z", ClosedAt: closed})
}

// A repeating task reopened takes its own next copy away, not the one of
// another owner's task of its id.
func TestAReopenKeepsTheOtherOwnersNextCopy(t *testing.T) { sameIDReopen(t) }

func TestSQLiteAReopenKeepsTheOtherOwnersNextCopy(t *testing.T) {
	storetest.OnSQLite(t, writersSQLiteOpen, "TestAReopenKeepsTheOtherOwnersNextCopy")
	sameIDReopen(t)
}

func sameIDReopen(t *testing.T) {
	owners := []access.Owner{taskmodel.SharedOwner(), taskmodel.UserOwner("alice")}
	cn := sameIDWiki(t, nil)
	rec := &taskmodel.Recurrence{Type: "daily"}
	for i, o := range owners {
		x := &access.Task{ID: sameIDWritten, Title: "Water", Owner: o, CreatedAt: "2026-01-01T00:00:00Z", ClosedAt: "2099-01-01T00:00:00Z", Recurrence: rec}
		next := &access.Task{ID: strings.Replace(sameIDWritten, "e5", []string{"f1", "f2"}[i], 1), Title: "Water", Owner: o, CreatedAt: "2026-01-02T00:00:00Z", Recurrence: rec,
			SpawnedFrom: sameIDWritten, History: []taskmodel.HistoryEntry{{At: "2026-01-02T00:00:00", Event: "repeat"}}}
		storeTasksByHand(t, cn, strings.Replace(cn.TaskFiles.OpenPath(o), "tasks.json", "closed.json", 1), x)
		storeTasksByHand(t, cn, cn.TaskFiles.OpenPath(o), next)
	}
	if err := sameIDUpdate(cn, "completed", false); err != nil {
		t.Fatal(err)
	}
	for i, want := range []string{sameIDWritten, strings.Replace(sameIDWritten, "e5", "f2", 1)} {
		open, _, err := cn.TaskFiles.OwnerTasksStrict(owners[i])
		if err != nil || len(open) != 1 || open[0].ID != want {
			t.Errorf("%s's open tasks: %+v %v, want %s alone", owners[i], open, err, want)
		}
	}
}
