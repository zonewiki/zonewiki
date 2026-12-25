package tasks

import (
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/place"
	"zonewiki/internal/shared/sharedtest"
)

// What every reader of a place sees of the tasks a page there names
// (TasksEveryReaderSees, for the search index): a private page's
// user's own alone, never by way of a space, the main space neither (a
// connection of theirs may be given their private place alone); a page of
// the main space the shared ones; a made space's none (a connection given
// it alone may lack the main space); before naming, in spaces/ none.
func TestWhatEveryReaderOfAPlaceSees(t *testing.T) {
	t.Parallel()
	slugs := []string{"main/notes/x", layouttest.Own("alice", "x"), "~/Alice/home/x", layouttest.Own("bob", "x"), layouttest.Own("zed", "x"), layouttest.Own("x"),
		layouttest.Space("dev", "x"), layouttest.Space("ops", "x"), layouttest.Space("nobody", "x"), layouttest.Space("Not_A_Group", "x")}
	seen := func(cn *Tasks, slug string, tasks []*access.Task) []string {
		refs := make([]string, 0, 2*len(tasks)+1)
		for _, task := range tasks {
			refs = append(refs, task.ID, task.ID[:8])
		}
		got := []string{}
		for ref, task := range cn.TasksEveryReaderSees(cn.PlaceOf(slug), append(refs, "ffffffffffff")) {
			if task == nil {
				continue // what it names isn't seen, or isn't there
			}
			got = append(got, task.Title+" by "+map[bool]string{true: "id", false: "start"}[len(ref) > 8])
		}
		slices.Sort(got)
		return got
	}

	t.Run("not named yet", func(t *testing.T) {
		cn := testTasks(t, nil)
		ph := sharedtest.HoldPages(t, cn)
		tasks := []*access.Task{newTestTask(t, ph, cn, "alice", "A task", false), newTestTask(t, ph, cn, "bob", "Another", false)}
		for _, slug := range slugs[1:] {
			if got, want := seen(cn, slug, tasks), []string{}; !slices.Equal(got, want) {
				t.Errorf("%s: %v, want %v", slug, got, want)
			}
		}
	})
	t.Run("with users", func(t *testing.T) {
		cn := testTasks(t, nil)
		accesstest.Groups(t, cn.Access, nil, "alice:dev", "bob:ops", "carol:dev")
		ph := sharedtest.HoldPages(t, cn)
		devList, err := cn.CreateListOp(ph, access.AsUser("alice"), "devwork", false, false, "dev", "")
		if err != nil {
			t.Fatal(err)
		}
		opsList, err := cn.CreateListOp(ph, access.AsUser("bob"), "opswork", false, false, "ops", "")
		if err != nil {
			t.Fatal(err)
		}
		tasks := []*access.Task{newTestTask(t, ph, cn, "alice", "Shared", false), newTestTask(t, ph, cn, "alice", "Alice's", true),
			newTestTask(t, ph, cn, "bob", "Bob's", true), newTestTask(t, ph, cn, "alice", "Dev's", false, "list", devList),
			newTestTask(t, ph, cn, "bob", "Ops's", false, "list", opsList)}
		alices := []string{"Alice's by id", "Alice's by start"}
		want := map[string][]string{"main/notes/x": {"Shared by id", "Shared by start"}, layouttest.Own("alice", "x"): alices,
			layouttest.Own("bob", "x"): {"Bob's by id", "Bob's by start"}}
		for _, when := range []string{"alice in dev", "alice in no group"} {
			if when == "alice in no group" {
				accesstest.Groups(t, cn.Access, nil, "alice", "bob:ops", "carol:dev")
			}
			for _, slug := range slugs {
				w := want[slug]
				if w == nil {
					w = []string{}
				}
				if got := seen(cn, slug, tasks); !slices.Equal(got, w) {
					t.Errorf("%s, %s: %v, want %v", when, slug, got, w)
				}
			}
		}
	})
}

// The three answers of what every reader of a place sees of the tasks a
// page there names (TasksEveryReaderSees), pinned case by case as they were
// before access kept only who asks (EveryReaderAsk) and the tasks the rest:
// a personal place its user's own private tasks, asked as that user given no
// space (not the shared task, not their group's list's); the main space and
// the guide the shared task alone, while every reader there is in the main
// space, and the guide none once the main space is narrowed; any other place
// (a made space, no one's) none.
func TestTasksEveryReaderSeesByPlaceKind(t *testing.T) {
	t.Parallel()
	cn := testTasks(t, nil)
	accesstest.Groups(t, cn.Access, nil, "alice:dev", "bob:ops", "dana:admins")
	ph := sharedtest.HoldPages(t, cn)
	devList, err := cn.CreateListOp(ph, access.AsUser("alice"), "devwork", false, false, "dev", "")
	if err != nil {
		t.Fatal(err)
	}
	tasks := []*access.Task{newTestTask(t, ph, cn, "alice", "Shared", false), newTestTask(t, ph, cn, "alice", "Alice's", true),
		newTestTask(t, ph, cn, "bob", "Bob's", true), newTestTask(t, ph, cn, "alice", "Dev's", false, "list", devList)}
	refs := []string{}
	for _, task := range tasks {
		refs = append(refs, task.ID)
	}
	seen := func(slug string) string {
		got := []string{}
		for _, task := range cn.TasksEveryReaderSees(cn.PlaceOf(slug), refs) {
			if task != nil {
				got = append(got, task.Title)
			}
		}
		slices.Sort(got)
		return strings.Join(got, "|")
	}
	if !cn.PlaceOf("main/wiki-guide").WikiGuide() {
		t.Fatal("wiki-guide is not the guide's place")
	}
	for _, c := range []struct{ when, slug, want string }{
		{"open", layouttest.Own("alice", "x"), "Alice's"},
		{"open", layouttest.Own("bob", "x"), "Bob's"},
		{"open", "main/notes/x", "Shared"},
		{"open", "main/wiki-guide", "Shared"},
		{"open", layouttest.Space("dev", "x"), ""},
		{"open", layouttest.Space("nobody", "x"), ""},
		{"narrowed", layouttest.Own("alice", "x"), "Alice's"},
		{"narrowed", "main/notes/x", "Shared"},
		{"narrowed", "main/wiki-guide", ""},
		{"narrowed", layouttest.Space("dev", "x"), ""},
	} {
		if c.when == "narrowed" && cn.Within(cn.PlaceOf("main/wiki-guide"), place.Everyone()) {
			accesstest.WriteSpace(t, cn.Access, place.MainSpaceFile, "members = @dev, admins:owns\n")
		}
		if got := seen(c.slug); got != c.want {
			t.Errorf("%s, %s: %q, want %q", c.when, c.slug, got, c.want)
		}
	}
}
