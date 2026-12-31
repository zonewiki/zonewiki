package taskfiles

import (
	"errors"
	"maps"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/asker"
	"zonewiki/internal/taskmodel"
)

// Writes over partSeed's tasks that change a file of a space alice only
// reads in (reads): each is refused whole.
var readerRefused = []partCase{
	{name: "an edit", ids: []string{"g1"}, reads: []Owner{garden}, change: func(f *fixture, a, c []*Task) ([]*Task, []*Task) {
		retitle(a, c, "g1")
		return a, c
	}},
	{name: "a comment", ids: []string{"g1"}, reads: []Owner{garden}, change: func(f *fixture, a, c []*Task) ([]*Task, []*Task) {
		x := pick(a, c, "g1")
		x.Comments = append(x.Comments, taskmodel.Comment{ID: "k-new", At: "2026-06-01T11:00:00", By: "alice", Text: "Me too"})
		return a, c
	}},
	{name: "an assignment", ids: []string{"g1"}, reads: []Owner{garden}, change: func(f *fixture, a, c []*Task) ([]*Task, []*Task) {
		pick(a, c, "g1").Assignee = "bob"
		return a, c
	}},
	{name: "a reorder", ids: []string{"o1", "o2"}, reads: []Owner{taskmodel.SharedOwner()}, change: func(f *fixture, a, c []*Task) ([]*Task, []*Task) {
		i, j := slices.Index(a, pick(a, c, "o1")), slices.Index(a, pick(a, c, "o2"))
		a[i], a[j] = a[j], a[i]
		return a, c
	}},
	{name: "a reopen", ids: []string{"gc"}, reads: []Owner{garden}, change: func(f *fixture, a, c []*Task) ([]*Task, []*Task) {
		x := pick(a, c, "gc")
		x.ClosedAt = ""
		return append(a, x), slices.DeleteFunc(c, func(t *Task) bool { return t == x })
	}},
	{name: "a move into the space", ids: []string{"o1"}, reads: []Owner{garden}, change: func(f *fixture, a, c []*Task) ([]*Task, []*Task) {
		moveTo(a, c, "o1", garden, "beds")
		return a, c
	}},
	{name: "a move out of the space", ids: []string{"g1"}, reads: []Owner{garden}, change: func(f *fixture, a, c []*Task) ([]*Task, []*Task) {
		moveTo(a, c, "g1", taskmodel.SharedOwner(), "board")
		return a, c
	}},
	{name: "a move out of the space, the open ones written", ids: []string{"g1"}, reads: []Owner{garden}, openOnly: true,
		change: func(f *fixture, a, c []*Task) ([]*Task, []*Task) {
			moveTo(a, c, "g1", yard, "plots")
			return a, c
		}},
	{name: "an edit beside a move into the space", ids: []string{"o1", "o2"}, reads: []Owner{yard}, change: func(f *fixture, a, c []*Task) ([]*Task, []*Task) {
		retitle(a, c, "o2")
		moveTo(a, c, "o1", yard, "plots")
		return a, c
	}},
	{name: "an edit in a file out of order", ids: []string{"g1"}, reads: []Owner{garden}, made: gardenOutOfOrder, change: func(f *fixture, a, c []*Task) ([]*Task, []*Task) {
		retitle(a, c, "g1")
		return a, c
	}},
	{name: "a removal from a file out of order", ids: []string{"g1"}, reads: []Owner{garden}, made: gardenOutOfOrder, change: func(f *fixture, a, c []*Task) ([]*Task, []*Task) {
		return slices.DeleteFunc(a, func(t *Task) bool { return t.ID == "g1" }), c
	}},
	{name: "a move into a file out of order", ids: []string{"o1"}, reads: []Owner{garden}, made: gardenOutOfOrder, change: func(f *fixture, a, c []*Task) ([]*Task, []*Task) {
		moveTo(a, c, "o1", garden, "beds")
		return a, c
	}},
	{name: "a reorder of two made in the same second", ids: []string{"g1", "g2"}, reads: []Owner{garden},
		made: map[string]string{"g1": "2026-05-02T10:00:00", "g2": "2026-05-02T10:00:00"}, change: func(f *fixture, a, c []*Task) ([]*Task, []*Task) {
			i, j := slices.Index(a, pick(a, c, "g1")), slices.Index(a, pick(a, c, "g2"))
			a[i], a[j] = a[j], a[i]
			return a, c
		}},
}

// gardenOutOfOrder: garden's file has g1 before g2, which was made earlier, as
// a move into the space or a reopening leaves it.
var gardenOutOfOrder = map[string]string{"g1": "2026-05-02T10:00:00", "g2": "2026-05-01T10:00:00"}

// A write that would change a task file of a space its writer only reads
// in is refused while it is planned, before any file is written: the
// wiki's folder is byte for byte as it was, no file was even begun (no
// task file), nothing is committed, and it is refused for the right it lacks
// (MayWrite), not as one to retry (ErrChanged). Over an edit, a comment, an assignment, a reorder,
// a reopen, moves into and out of the space, each with the tasks read for
// the write alone and with every task read.
func TestAWriteInASpaceOnlyReadIsRefusedWhole(t *testing.T) {
	for _, c := range readerRefused {
		for _, all := range []bool{false, true} {
			r := c.run(t, all, 0, partKill)
			if r.err == nil || errors.Is(r.err, ErrChanged) || r.writes != 0 || r.commits != 0 || !maps.Equal(r.before.bytes, r.after.bytes) {
				t.Errorf("%s (every task read: %v): err %v, %d files written, %d commits, folder changed: %v",
					c.name, all, r.err, r.writes, r.commits, !maps.Equal(r.before.bytes, r.after.bytes))
			}
		}
	}
}

// A write that leaves the files of a space its writer only reads as they
// are goes through: one of their own tasks, or the main space's, where
// they read garden too, whatever the write read.
func TestAWriteBesideASpaceOnlyReadGoesThrough(t *testing.T) {
	for _, c := range []partCase{
		{name: "an edit", ids: []string{"o1"}, reads: []Owner{garden}, change: func(f *fixture, a, c []*Task) ([]*Task, []*Task) {
			retitle(a, c, "o1")
			return a, c
		}},
		{name: "a move between two others", ids: []string{"p1"}, reads: []Owner{garden}, change: func(f *fixture, a, c []*Task) ([]*Task, []*Task) {
			moveTo(a, c, "p1", yard, "plots")
			return a, c
		}},
		{name: "an edit once garden's closed task waits for its month's archive", ids: []string{"o1"}, reads: []Owner{garden}, now: july,
			change: func(f *fixture, a, c []*Task) ([]*Task, []*Task) {
				retitle(a, c, "o1")
				return a, c
			}},
		{name: "an edit where garden's file is out of order", ids: []string{"o1"}, reads: []Owner{garden}, made: gardenOutOfOrder,
			change: func(f *fixture, a, c []*Task) ([]*Task, []*Task) {
				retitle(a, c, "o1")
				return a, c
			}},
		{name: "an edit of her own where garden's file is out of order", ids: []string{"p1"}, reads: []Owner{garden}, made: gardenOutOfOrder,
			change: func(f *fixture, a, c []*Task) ([]*Task, []*Task) {
				retitle(a, c, "p1")
				return a, c
			}},
	} {
		for _, all := range []bool{false, true} {
			r := c.run(t, all, 0, partKill)
			if r.err != nil || r.commits != 1 {
				t.Errorf("%s (every task read: %v): err %v, %d commits", c.name, all, r.err, r.commits)
			}
			for rel, raw := range r.before.bytes {
				if strings.HasPrefix(rel, keptIn(garden)+"/") && r.after.bytes[rel] != raw {
					t.Errorf("%s: %s changed", c.name, rel)
				}
			}
		}
	}
}

// A list's registry is written only where its writer writes: refused in
// a space they only read; their own registry, which holds their pins, is
// theirs to write all the same.
func TestListsOfASpaceOnlyReadAreRefused(t *testing.T) {
	f := groupsStore(t)
	ops := taskmodel.SpaceOwner("ops")
	f.MayWrite = func(_ asker.Asker, owners ...Owner) error {
		if slices.Contains(owners, ops) {
			return errors.New("only reads in ops")
		}
		return nil
	}
	before := f.text(t, f.relIn(f.ListsPath(ops)))
	f.Lock()
	defer f.Unlock()
	if _, err := f.WriteListsLocked(asker.User("alice"), ops, &Registry{}); err == nil {
		t.Error("alice wrote the lists of a space she only reads")
	}
	if after := f.text(t, f.relIn(f.ListsPath(ops))); after != before {
		t.Errorf("a refused write changed the lists: %q", after)
	}
	if _, err := f.WriteListsLocked(asker.User("alice"), taskmodel.UserOwner("alice"), &Registry{Pinned: []string{"@ops/hiring"}, PinsSet: true}); err != nil {
		t.Errorf("alice's own pins: %v", err)
	}
}

// Without its MayWrite the store writes nothing (never: everyone may),
// and a MayWrite that fails refuses.
func TestNoMayWriteRefuses(t *testing.T) {
	for name, may := range map[string]func(asker.Asker, ...Owner) error{
		"unset": nil,
		"fails": func(asker.Asker, ...Owner) error { return errors.New("unknown") },
	} {
		f := newStore(t, "alice")
		f.MayWrite = may
		f.lockRead("alice")
		if err := f.WriteOpenLocked(asker.User("alice"), []*Task{task("a", taskmodel.SharedOwner(), "")}, "x"); err == nil {
			t.Errorf("%s: a write went through", name)
		}
		if err := f.WriteBothLocked(asker.User("alice"), []*Task{task("a", taskmodel.SharedOwner(), "")}, nil, "x"); err == nil {
			t.Errorf("%s: a write of both went through", name)
		}
		if _, err := f.WriteListsLocked(asker.User("alice"), taskmodel.UserOwner("alice"), &Registry{}); err == nil {
			t.Errorf("%s: a write of the lists went through", name)
		}
		f.Unlock()
		if len(f.commits) != 0 || f.text(t, "main/_tasks/tasks.json") != "" || f.text(t, "~/alice/home/_tasks/lists.json") != "" {
			t.Errorf("%s: something was written: %q", name, f.commits)
		}
	}
}

// A task in its owner's open file and closed.json at once (a write that
// stopped between them) is read once, its newer copy: the closed one
// where nothing tells them apart, the open one where its history is
// later or, whatever the clock said, goes on from the closed one's; Open has
// it only where the open copy wins, Closed only where the closed one does.
// All reads it once in its open file and an earlier month's archive too.
func TestATaskInAnOpenAndAClosedFileIsReadOnceTheNewer(t *testing.T) {
	const done, reopenedBefore = `{"at":"2026-06-01T10:00","event":"done"}`, `{"at":"2026-06-01T09:00","event":"reopened"}`
	for _, c := range []struct {
		open, closed string // their histories
		openWins     bool
	}{
		{"", "", false},
		{`{"at":"2026-06-02T10:00:00Z","event":"edited"}`, "", true},
		{done + "," + reopenedBefore, done, true},
		{done, done + "," + reopenedBefore, false},
	} {
		openWins := c.openWins
		f := newStore(t, "alice")
		f.put(t, "~/alice/home/_tasks/tasks.json", `[{"id":"x","title":"X","history":[`+c.open+`]}]`)
		f.put(t, "~/alice/home/_tasks/closed.json", `[{"id":"x","title":"X","closed_at":"2026-06-01T10:00:00Z","history":[`+c.closed+`]}]`)
		alice := asker.User("alice")
		var copies []bool
		for _, tk := range tasksRead(f.All(alice)) {
			if tk.ID == "x" {
				copies = append(copies, tk.IsOpen())
			}
		}
		if !slices.Equal(copies, []bool{openWins}) {
			t.Errorf("open copy newer %v: All reads x as open %v, want once", openWins, copies)
		}
		if got := slices.ContainsFunc(f.Open(alice), func(tk *Task) bool { return tk.ID == "x" }); got != openWins {
			t.Errorf("open copy newer %v: Open has x %v", openWins, got)
		}
		if n, _ := f.CountClosedInYear(alice, "2026", func(*Task) bool { return true }); (n == 0) != openWins || n > 1 {
			t.Errorf("open copy newer %v: the Closed view has x %d times", openWins, n)
		}
		f.put(t, "~/alice/home/_tasks/closed.json", `[]`)
		f.put(t, "~/alice/home/_tasks/closed-2026-03.json", `[{"id":"x","title":"X","closed_at":"2026-03-01T10:00:00Z","history":[`+c.closed+`]}]`)
		if got := tasksRead(f.All(alice)); len(got) != 1 || got[0].IsOpen() != openWins {
			t.Errorf("open copy newer %v, the closed one archived: All reads %v, want x once", openWins, got)
		}
	}
}

// Asking whether garden's file, out of order, would only be refiled leaves
// its tasks as the file has them where they are kept in memory: every
// other reader shares them.
func TestAskingBesideAFileOutOfOrderLeavesItsTasksInMemory(t *testing.T) {
	var fx *fixture
	c := partCase{ids: []string{"p1"}, reads: []Owner{garden}, made: gardenOutOfOrder,
		change: func(f *fixture, a, c []*Task) ([]*Task, []*Task) {
			fx = f
			retitle(a, c, "p1")
			return a, c
		}}
	if r := c.run(t, true, 0, partKill); r.err != nil {
		t.Fatal(r.err)
	}
	var ids []string
	held, _, ok := fx.peekFile(openIn(fx.dirOf(garden, "beds")))
	for _, x := range held {
		ids = append(ids, x.ID)
	}
	if !ok || !slices.Equal(ids, []string{"g1", "g2"}) {
		t.Errorf("read %v, garden's tasks in memory: %v", ok, ids)
	}
}
