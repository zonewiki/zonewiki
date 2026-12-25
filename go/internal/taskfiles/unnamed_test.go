package taskfiles

import (
	"maps"
	"slices"
	"testing"
	"zonewiki/internal/asker"
)

// unnamedClosed: unnamedTask closed at.
func unnamedClosed(title, at string) *Task {
	x := unnamedTask(title, "2026-01-01T10:00:00")
	x.ClosedAt = at
	return x
}

// unnamedTitles: how often each task without an id is in d's files.
func unnamedTitles(d onDisk) map[string]int {
	out := map[string]int{}
	for _, h := range d.tasks[""] {
		out[h.task.Title]++
	}
	return out
}

// Tasks without an id are told apart by no write: each stays, once, whatever
// is filed where another of them is, and none refuses a write.
func TestAWriteKeepsEveryUnnamedTask(t *testing.T) {
	edit := func(id string) func(*fixture, []*Task, []*Task) ([]*Task, []*Task) {
		return func(f *fixture, a, c []*Task) ([]*Task, []*Task) { retitle(a, c, id); return a, c }
	}
	hands := func(all ...func(*testing.T, *fixture)) func(*testing.T, *fixture) {
		return func(t *testing.T, f *fixture) {
			for _, hand := range all {
				hand(t, f)
			}
		}
	}
	both := hands(gardenHand("beds", "tasks.json", unnamedTask("Open", "2026-05-01T10:00:00")), gardenHand("beds", "closed.json", unnamedClosed("Done", "2026-06-01T08:00:00")))
	for _, c := range []partCase{
		{name: "filed into an archive not read", ids: []string{"ga"}, change: edit("ga"), hand: hands(
			gardenHand("beds", "closed-2026-03.json", doubledTask("ga", "beds", "2026-03-01T08:00:00"), unnamedClosed("Filed", "2026-02-01T08:00:00")),
			gardenHand("beds", "closed-2026-02.json", unnamedClosed("There", "2026-02-02T08:00:00")))},
		{name: "a month ended, others elsewhere", ids: []string{"o1"}, now: july, change: edit("o1"), hand: hands(both, func(t *testing.T, f *fixture) {
			x := unnamedTask("Mine", "2026-05-01T10:00:00")
			x.Owner, x.List = mine, ""
			f.putTasks(t, openIn(f.dirOf(mine, "")), []*Task{x})
		})},
		{name: "a month ended, one of two filed", ids: []string{"o1"}, now: july, change: edit("o1"), hand: hands(
			gardenHand("beds", "closed.json", unnamedClosed("June", "2026-06-01T08:00:00"), unnamedClosed("July", "2026-07-01T08:00:00")),
			gardenHand("beds", "closed-2026-06.json", doubledTask("ge", "beds", "2026-06-02T08:00:00")))},
		{name: "the open one closed", ids: []string{"g1", "gc"}, hand: both, change: func(f *fixture, a, c []*Task) ([]*Task, []*Task) {
			x := titled(a, "Open")
			x.ClosedAt = "2026-06-01T10:00:00"
			return slices.DeleteFunc(a, func(t *Task) bool { return t == x }), append(c, x)
		}},
		{name: "the closed one reopened", ids: []string{"g1", "gc"}, hand: both, change: func(f *fixture, a, c []*Task) ([]*Task, []*Task) {
			x := titled(c, "Done")
			x.ClosedAt = ""
			return append(a, x), slices.DeleteFunc(c, func(t *Task) bool { return t == x })
		}},
	} {
		for _, all := range []bool{false, true} {
			done := c.run(t, all, 0, partKill)
			if before, after := unnamedTitles(done.before), unnamedTitles(done.after); done.err != nil || !maps.Equal(before, after) {
				t.Errorf("%s (every task read: %v): err %v, before %v, after %v", c.name, all, done.err, before, after)
			}
			for k := 1; k <= done.writes; k++ {
				r := c.run(t, all, k, partKill)
				for title := range unnamedTitles(r.before) {
					if unnamedTitles(r.after)[title] == 0 {
						t.Errorf("%s (every task read: %v), killed at %d: %q is in no file", c.name, all, k, title)
					}
				}
			}
		}
	}
}

// Where the open moves can't be told, a reader still sees each of the tasks
// without an id.
func TestUnnamedTasksAreShownWhileMovesAreUntold(t *testing.T) {
	c := partCase{name: "a look", ids: []string{"o1"}, hand: gardenHand("beds", "tasks.json", unnamedTask("One", "2026-05-01T10:00:00"), unnamedTask("Two", "2026-05-02T10:00:00")),
		change: func(f *fixture, a, cl []*Task) ([]*Task, []*Task) {
			f.OpenMoves = func() ([]OpenMove, error) { return nil, errStopped }
			f.forgetMoves(true)
			n := 0
			for _, x := range f.readOpen(asker.User("alice")) {
				if x.ID == "" {
					n++
				}
			}
			if n != 2 {
				t.Errorf("a reader sees %d of the 2", n)
			}
			return a, cl
		}}
	c.run(t, false, 0, partKill)
}
