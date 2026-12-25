package taskfiles

import (
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/asker"
	"zonewiki/internal/taskmodel"
)

// gardenHand: garden's file named, of its list, gets tasks beside those it
// has, by hand.
func gardenHand(list, file string, tasks ...*Task) func(*testing.T, *fixture) {
	return func(t *testing.T, f *fixture) {
		t.Helper()
		rel := f.relIn(filepath.Join(f.dirOf(garden, list), file))
		var held []*Task
		if raw := f.text(t, rel); raw != "" {
			var ok bool
			if held, ok = taskmodel.Parse([]byte(raw)); !ok {
				t.Fatalf("%s: unreadable", rel)
			}
		}
		text, err := taskmodel.Encode(append(held, tasks...))
		if err != nil {
			t.Fatal(err)
		}
		f.put(t, rel, text)
	}
}

// gardenDamage: garden's files as a hand leaves them, each of which the next
// write of who writes there changes.
var gardenDamage = []struct {
	name string
	now  time.Time
	hand func(*testing.T, *fixture)
}{
	{name: "another task of an id in the file", hand: gardenHand("beds", "tasks.json", doubledTask("g1", "beds", ""))},
	{name: "another task of an id in another list's file", hand: gardenHand("herbs", "tasks.json", doubledTask("g1", "herbs", ""))},
	{name: "a task open and closed", hand: gardenOpenAndClosed},
	{name: "a closed task twice in the file", hand: gardenHand("beds", "closed.json", doubledTask("gc", "beds", "2026-06-01T08:00:00"))},
	{name: "a closed task in an archive too, and an open one doubled", hand: func(t *testing.T, f *fixture) {
		gardenHand("beds", "closed-2026-03.json", doubledTask("gc", "beds", "2026-03-01T08:00:00"))(t, f)
		gardenHand("beds", "tasks.json", doubledTask("g1", "beds", ""))(t, f)
	}},
	{name: "an id doubled and a month ended", now: july, hand: gardenHand("beds", "tasks.json", doubledTask("g1", "beds", ""))},
	{name: "two without an id, out of order", hand: gardenHand("beds", "tasks.json", unnamedTask("Later", "2026-05-02T10:00:00"), unnamedTask("Earlier", "2026-05-01T10:00:00"))},
}

// gardenOpenAndClosed: a task x1 in garden's open file and its closed one,
// which is the one read (newer).
func gardenOpenAndClosed(t *testing.T, f *fixture) {
	gardenHand("beds", "tasks.json", doubledTask("x1", "beds", ""))(t, f)
	gardenHand("beds", "closed.json", doubledTask("x1", "beds", "2026-06-01T08:00:00"))(t, f)
}

// doubledTask: another task of the id, in garden's list.
func doubledTask(id, list, closedAt string) *Task {
	x := in(list, task(id, garden, closedAt))
	x.Title = "Another of " + id
	return x
}

// unnamedTask: a task of garden's beds without an id.
func unnamedTask(title, made string) *Task {
	return &Task{Title: title, List: "beds", Owner: garden, CreatedAt: made}
}

// titled: the task of that title among active.
func titled(active []*Task, title string) *Task {
	return active[slices.IndexFunc(active, func(x *Task) bool { return x.Title == title })]
}

// Beside a space only read whose files a hand left with a doubled id, or
// with tasks without one, a write of other tasks goes through: made, that
// space's files left byte for byte and out of its commit.
func TestDoubledIDBesideAReadersWriteGoesThrough(t *testing.T) {
	for _, d := range gardenDamage {
		for _, c := range []partCase{
			{name: "an edit in main", ids: []string{"o1"}, change: func(f *fixture, a, c []*Task) ([]*Task, []*Task) {
				retitle(a, c, "o1")
				return a, c
			}},
			{name: "an edit of her own, the open ones written", ids: []string{"p1"}, openOnly: true, change: func(f *fixture, a, c []*Task) ([]*Task, []*Task) {
				retitle(a, c, "p1")
				return a, c
			}},
			{name: "a move between two others", ids: []string{"p1"}, change: func(f *fixture, a, c []*Task) ([]*Task, []*Task) {
				moveTo(a, c, "p1", yard, "plots")
				return a, c
			}},
			{name: "a close of her own", ids: []string{"p1"}, change: func(f *fixture, a, c []*Task) ([]*Task, []*Task) {
				x := pick(a, c, "p1")
				x.ClosedAt = "2026-06-01T10:00:00"
				return slices.DeleteFunc(a, func(t *Task) bool { return t == x }), append(c, x)
			}},
			// The archive that holds the doubled closed task is read too.
			{name: "an edit of an archived one", ids: []string{"a1", "gc"}, change: func(f *fixture, a, c []*Task) ([]*Task, []*Task) {
				retitle(a, c, "a1")
				return a, c
			}},
		} {
			if c.openOnly && strings.Contains(d.name, "open and closed") {
				continue // read with the closed ones and written without them: no door does
			}
			c.reads, c.now, c.hand = []Owner{garden}, d.now, d.hand
			for _, all := range []bool{false, true} {
				r := c.run(t, all, 0, partKill)
				if r.err != nil || r.commits != 1 {
					t.Errorf("%s beside %s (every task read: %v): err %v, %d commits", c.name, d.name, all, r.err, r.commits)
					continue
				}
				if id := c.ids[0]; len(r.after.tasks[id]) != 1 || r.after.tasks[id][0].task.Same(r.before.tasks[id][0].task) && r.after.tasks[id][0].owner == r.before.tasks[id][0].owner {
					t.Errorf("%s beside %s (every task read: %v): %s isn't changed", c.name, d.name, all, id)
				}
				if !maps.Equal(gardenBytes(r.before), gardenBytes(r.after)) || slices.ContainsFunc(r.committed, inGarden) {
					t.Errorf("%s beside %s (every task read: %v): garden's files changed, or committed: %v", c.name, d.name, all, r.committed)
				}
			}
		}
	}
}

func inGarden(rel string) bool { return strings.HasPrefix(rel, keptIn(garden)+"/") }

// gardenBytes: garden's files of d.
func gardenBytes(d onDisk) map[string]string {
	out := maps.Clone(d.bytes)
	maps.DeleteFunc(out, func(rel, _ string) bool { return !inGarden(rel) })
	return out
}

// Every change of the tasks of a space only read stays refused whole where
// its files hold a doubled id or tasks without one, also of the doubled task
// itself, and where one of its files can't be read once the write is planned.
func TestDoubledIDDoesntLetAReaderChangeTheSpace(t *testing.T) {
	broken := partCase{name: "an edit elsewhere, garden's file then unreadable", ids: []string{"o1"}, reads: []Owner{garden}}
	for _, d := range gardenDamage {
		for _, c := range slices.Concat(readerRefused, moreRefused, []partCase{broken}) {
			if !slices.Contains(c.reads, garden) {
				continue
			}
			c.now, c.hand = d.now, d.hand
			if c.change == nil {
				c.change = func(f *fixture, a, cl []*Task) ([]*Task, []*Task) {
					f.put(t, f.relIn(openIn(f.dirOf(garden, "beds"))), "not a task list")
					retitle(a, cl, "o1")
					return a, cl
				}
			}
			for _, all := range []bool{false, true} {
				if c.name != broken.name {
					refusedWhole(t, c, d.name, all)
					continue
				}
				if err := brokenRun(t, c, all); err == nil {
					t.Errorf("%s beside %s (every task read: %v) went through", c.name, d.name, all)
				}
			}
		}
	}
}

// refusedWhole: c's write is refused, no file of the wiki changed.
func refusedWhole(t *testing.T, c partCase, beside string, all bool) {
	t.Helper()
	r := c.run(t, all, 0, partKill)
	if r.err == nil || r.writes != 0 || r.commits != 0 || !maps.Equal(r.before.bytes, r.after.bytes) {
		t.Errorf("%s beside %s (every task read: %v): err %v, %d files written, %d commits, folder changed: %v",
			c.name, beside, all, r.err, r.writes, r.commits, !maps.Equal(r.before.bytes, r.after.bytes))
	}
}

// brokenRun: c's error, whose change leaves a file no task list: put right
// again after the write, for the look at every file.
func brokenRun(t *testing.T, c partCase, all bool) error {
	t.Helper()
	change := c.change
	var err error
	c.change = func(f *fixture, a, cl []*Task) ([]*Task, []*Task) {
		rel := f.relIn(openIn(f.dirOf(garden, "beds")))
		was := f.text(t, rel)
		a, cl = change(f, a, cl)
		_, err = f.writeLocked(asker.User("alice"), f.Owners(asker.User("alice")), a, cl, true)
		f.put(t, rel, was)
		return a, cl
	}
	c.run(t, all, 0, partKill)
	return err
}

// A change of a task without an id, its removal, and one put twice are
// refused to who only reads the space: they are told apart by their place.
func TestUnnamedTasksOfASpaceOnlyReadStay(t *testing.T) {
	d := gardenDamage[len(gardenDamage)-1]
	for name, change := range map[string]func(a []*Task) []*Task{
		"an edit": func(a []*Task) []*Task { titled(a, "Later").Description = "x"; return a },
		"a removal": func(a []*Task) []*Task {
			x := titled(a, "Earlier")
			return slices.DeleteFunc(a, func(t *Task) bool { return t == x })
		},
		"one twice": func(a []*Task) []*Task { return append(a, titled(a, "Later").Clone()) },
		"one in the other's place": func(a []*Task) []*Task {
			*titled(a, "Earlier") = *titled(a, "Later").Clone()
			return a
		},
		"a move out": func(a []*Task) []*Task {
			x := titled(a, "Later")
			x.Owner, x.List = mine, "own"
			return a
		},
	} {
		c := partCase{name: name, ids: []string{"o1"}, reads: []Owner{garden}, hand: d.hand, change: func(f *fixture, a, c []*Task) ([]*Task, []*Task) {
			return change(a), c
		}}
		for _, all := range []bool{false, true} {
			refusedWhole(t, c, d.name, all)
		}
	}
}

// A task a hand left open and closed stays as it is, both copies, whatever
// who only reads the space would do to it.
func TestATaskOpenAndClosedOfASpaceOnlyReadStays(t *testing.T) {
	without := func(l []*Task) []*Task {
		return slices.DeleteFunc(l, func(t *Task) bool { return t.ID == "x1" })
	}
	for name, change := range map[string]func(f *fixture, a, c []*Task) ([]*Task, []*Task){
		"an edit":  func(f *fixture, a, c []*Task) ([]*Task, []*Task) { retitle(a, c, "x1"); return a, c },
		"a delete": func(f *fixture, a, c []*Task) ([]*Task, []*Task) { return without(a), without(c) },
		"a reopen": func(f *fixture, a, c []*Task) ([]*Task, []*Task) {
			x := pick(a, c, "x1")
			x.ClosedAt = ""
			return append(a, x), without(c)
		},
		"a move out": func(f *fixture, a, c []*Task) ([]*Task, []*Task) { moveTo(a, c, "x1", mine, "own"); return a, c },
	} {
		c := partCase{name: name, ids: []string{"x1"}, reads: []Owner{garden}, hand: gardenOpenAndClosed, change: change}
		for _, all := range []bool{false, true} {
			refusedWhole(t, c, "it open and closed", all)
		}
	}
}
