package taskfiles

import (
	"maps"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/asker"
	"zonewiki/internal/taskmodel"
)

// A task that lies in two owners' files is two tasks: every read gives both to
// who sees both, open, closed and archived, whether they are alike or not, and
// to who sees one place that one alone.
func TestBothOwnersTasksOfOneIDAreRead(t *testing.T) {
	const bobs = "~/bob/home/_tasks/"
	titles := func(tasks []*Task) string {
		var out []string
		for _, x := range tasks {
			out = append(out, x.Title+" of "+x.Owner.String())
		}
		slices.Sort(out)
		return strings.Join(out, ", ")
	}
	year := func(year string) func(f *fixture, who asker.Asker) []*Task {
		return func(f *fixture, who asker.Asker) []*Task { return tasksRead(f.ClosedInYear(who, year)) }
	}
	page := func(f *fixture, who asker.Asker) []*Task {
		tasks, total, _ := f.ClosedPage(who, "2026", func(*Task) bool { return true }, 5, taskmodel.TaskRef{})
		if total != len(tasks) {
			t.Errorf("%d tasks shown of %d", len(tasks), total)
		}
		return tasks
	}
	all := func(f *fixture, who asker.Asker) []*Task { return tasksRead(f.All(who)) }
	for name, c := range map[string]struct {
		file, more string
		reads      map[string]func(f *fixture, who asker.Asker) []*Task
	}{
		"open": {"tasks.json", "", map[string]func(f *fixture, who asker.Asker) []*Task{"All": all,
			"Open": func(f *fixture, who asker.Asker) []*Task { return f.Open(who) }}},
		"closed": {"closed.json", `,"closed_at":"2026-06-01T10:00:00"`, map[string]func(f *fixture, who asker.Asker) []*Task{"All": all,
			"ClosedInYear": year("2026"), "ClosedPage": page, "RecentClosed": func(f *fixture, who asker.Asker) []*Task {
				return tasksRead(f.RecentClosed(who, func(*Task) bool { return true }))
			}}},
		"archived": {"closed-2025-03.json", `,"closed_at":"2025-03-01T10:00:00"`, map[string]func(f *fixture, who asker.Asker) []*Task{"All": all,
			"ClosedInYear": year("2025")}},
	} {
		for _, title := range []string{"X", "X, changed"} {
			f := newStore(t, "alice", "bob")
			f.put(t, "main/_tasks/"+c.file, `[{"id":"x","title":"X"`+c.more+`}]`)
			f.put(t, bobs+c.file, `[{"id":"x","title":"`+title+`"`+c.more+`}]`)
			one := "X of " + taskmodel.SharedOwner().String()
			both := titles([]*Task{{Title: "X", Owner: taskmodel.SharedOwner()}, {Title: title, Owner: taskmodel.UserOwner("bob")}})
			for _, read := range slices.Sorted(maps.Keys(c.reads)) {
				for who, want := range map[string]string{"alice": one, "bob": both} {
					if got := titles(c.reads[read](f, asker.User(who))); got != want {
						t.Errorf("%s, %s by %s: %q, want %q", name, read, who, got, want)
					}
				}
			}
			if got := titles(f.Every()); got != both {
				t.Errorf("%s, Every: %q, want %q", name, got, both)
			}
		}
	}
}
