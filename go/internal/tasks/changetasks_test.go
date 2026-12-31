package tasks

import (
	"cmp"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/shared"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/taskfiles"
)

// changeTasksOf: a batch's changes, each from its JSON.
func changeTasksOf(changes ...string) []jsonobj.Obj {
	var out []jsonobj.Obj
	for _, c := range changes {
		out = append(out, changeTaskData(c))
	}
	return out
}

// Fields of several tasks are one commit, which the hook is told of once,
// with every task; one no longer there is skipped, and where none is there
// nothing is written or told. Who had a task is told by its bare id, also of
// one the browser names <id>@<space>.
func TestChangeTasksIsOneWriteToldOnce(t *testing.T) {
	alice := access.AsUser("alice")
	cn, ids, _, commits := completeTasksWiki(t, map[string]string{"One": "", "Two": `, "assignee": "carol"`})
	var told [][]TaskWrite
	cn.hooks.TaskWritten = func(w ...TaskWrite) { told = append(told, w) }
	got, refused, err := cn.ChangeTasks(alice, changeTasksOf(`{"id": "`+ids["One"]+`", "assignee": "bob", "description": "Ask @carol"}`,
		`{"id": "gone", "title": "x"}`, `{"id": "`+ids["Two"]+`@main", "assignee": "bob"}`), nil)
	if err != nil || refused != "" || len(got) != 2 {
		t.Fatalf("answered %d tasks, %q, %v", len(got), refused, err)
	}
	want := [][]TaskWrite{{{By: "alice", Task: got[0], Before: AssignedBefore{ids["One"]: ""}, Named: []string{"carol"}},
		{By: "alice", Task: got[1], Before: AssignedBefore{ids["Two"]: "carol"}}}}
	if !reflect.DeepEqual(told, want) {
		t.Errorf("the hook got %+v, want %+v", told, want)
	}
	if !reflect.DeepEqual(*commits, []string{"Update tasks"}) {
		t.Errorf("commits %q", *commits)
	}
	if got, _, err := cn.ChangeTasks(alice, changeTasksOf(`{"id": "gone", "title": "x"}`), nil); err != nil || got == nil || len(got) != 0 || len(told) != 1 || len(*commits) != 1 {
		t.Errorf("none there: %v, %v; told %d, commits %q", got, err, len(told), *commits)
	}
}

// One change refused refuses all, and says which task's it is: a move to
// another space that asks first among them. A status, a position, a look, or
// a task named twice, is refused before.
func TestChangeTasksRefusesAllAndSaysWhich(t *testing.T) {
	alice := access.AsUser("alice")
	cn := taskMoveWiki(t)
	one := seriesTask(t, cn, `{"title": "One", "list": "board"}`).ID
	two := seriesTask(t, cn, `{"title": "Two", "list": "board"}`).ID
	commits, told := changeTaskCommits(cn), 0
	cn.hooks.TaskWritten = func(...TaskWrite) { told++ }
	titled := `{"id": "` + one + `", "title": "Changed"}`
	for _, c := range []struct{ change, refused string }{
		{`{"id": "` + two + `", "list": "garden/beds"}`, two},
		{`{"id": "` + two + `", "title": ""}`, two},
		{`{"id": "` + two + `", "completed": true}`, ""},
		{`{"id": "` + two + `", "wont_do": false}`, ""},
		{`{"id": "` + two + `", "skip": true}`, ""},
		{titled, ""},
		{`{"id": "` + two + `", "title": "Two again", "position": "top"}`, ""},
		{`{"id": "` + two + `", "title": "Two again", "seen": true}`, ""},
		{`{"id": "` + two + `", "seen": false}`, ""},
	} {
		got, refused, err := cn.ChangeTasks(alice, changeTasksOf(titled, c.change), nil)
		if err == nil || refused != c.refused || got != nil {
			t.Errorf("%s: %v, refused %q, want %q; %v", c.change, got, refused, c.refused, err)
		}
	}
	if x := cn.TaskFiles.Find(one); x.Title != "One" || len(*commits) != 0 || told != 0 {
		t.Errorf("refused, and written: %q, %q, %d told", x.Title, *commits, told)
	}
}

// Tasks that come into another space go on top there together, in the order
// they had, and the commit says the move, once the question is answered.
func TestChangeTasksPutsWhatArrivesOnTop(t *testing.T) {
	alice := access.AsUser("alice")
	cn := taskMoveWiki(t)
	storetest.GitOn(t, cn.Store, "garden")
	there := seriesTask(t, cn, `{"title": "There", "list": "garden/beds"}`).ID
	two := seriesTask(t, cn, `{"title": "Two", "list": "board"}`).ID
	one := seriesTask(t, cn, `{"title": "One", "list": "board"}`).ID // on top of Two
	commits := changeTaskCommits(cn)
	yes := map[string]string{}
	var err error
	for range 3 { // each asks first, one by one
		var changes []string
		for _, id := range []string{two, one} {
			changes = append(changes, `{"id": "`+id+`", "list": "garden/beds", "confirm": "`+yes[id]+`"}`)
		}
		var refused string
		_, refused, err = cn.ChangeTasks(alice, changeTasksOf(changes...), nil)
		ask := (*shared.AskError)(nil)
		if !errors.As(err, &ask) {
			break
		}
		yes[refused] = ask.Yes()
	}
	if err != nil || len(yes) != 2 {
		t.Fatalf("asked of %d: %v", len(yes), err)
	}
	place := func(id string) float64 {
		x := cn.TaskFiles.Find(id)
		if x.SortOrder == nil || x.List != "beds" {
			t.Fatalf("%s: list %q, place %v", x.Title, x.List, x.SortOrder)
		}
		return *x.SortOrder
	}
	if place(one) >= place(two) || place(two) >= place(there) {
		t.Errorf("One %v, Two %v, There %v", place(one), place(two), place(there))
	}
	if !reflect.DeepEqual(*commits, []string{"Move tasks to another space"}) {
		t.Errorf("commits %q", *commits)
	}
}

// A batch over two spaces' tasks that stops between them says it is saved in
// part and to be made again, not that a task is in two places, and made again
// changes them all. The hook is told of the first space's task as it lands,
// given to bob, and by the change made again of the other as given to him
// alone: bob had the first by then.
func TestChangeTasksStoppedBetweenSpacesIsMadeAgain(t *testing.T) {
	storetest.OnDiskOnly(t, "a landing in two repositories")
	cn := taskMoveWiki(t)
	storetest.GitOn(t, cn.Store, "garden")
	ids := []string{seriesTask(t, cn, `{"title": "Here", "list": "board"}`).ID, seriesTask(t, cn, `{"title": "There", "list": "garden/beds"}`).ID}
	change := func() error {
		_, _, err := cn.ChangeTasks(access.AsUser("alice"), changeTasksOf(`{"id": "`+ids[0]+`", "importance": "high", "assignee": "bob"}`, `{"id": "`+ids[1]+`", "importance": "high", "assignee": "bob"}`), nil)
		return err
	}
	changed := func() (n int) {
		for _, id := range ids {
			if cn.TaskFiles.Find(id).Importance == "high" {
				n++
			}
		}
		return n
	}
	var told []string // each task told of, and who had it
	cn.hooks.TaskWritten = func(writes ...TaskWrite) {
		for _, w := range writes {
			told = append(told, w.Task.Title+" had by "+cmp.Or(w.Before[w.Task.ID], "no one"))
		}
	}
	cn.Steps = func(step store.Step, _ store.Landing) error {
		if step == store.StepLand {
			return errors.New("no space left on device")
		}
		return nil
	}
	if err := change(); err == nil || !strings.HasPrefix(err.Error(), "Saved only in part: ") || errors.Is(err, taskfiles.ErrInBoth) || changed() != 1 || !slices.Equal(told, []string{"Here had by no one"}) {
		t.Fatalf("stopped before its second space: %v, %d changed, told %q", err, changed(), told)
	}
	cn.Steps, told = nil, nil
	if err := change(); err != nil || changed() != 2 || !slices.Equal(told, []string{"Here had by bob", "There had by no one"}) {
		t.Errorf("made again: %v, %d changed, told %q", err, changed(), told)
	}
}
