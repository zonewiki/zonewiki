package web

import (
	"encoding/json"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/shared"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/wiki/wikitest"
)

// The browser's lists and a task's list by their addresses: two lists of
// one name in the main space and dev are two choices, each with its name,
// its space and the space's title; a task of dev's says dev/todo.
func TestListChoicesCarryTheirAddress(t *testing.T) {
	wk := wikitest.ImportOpWiki(t)
	alice := access.AsUser("alice")
	wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
		wikitest.MustList(ph, t, wk, "alice", "todo", false)
		if _, err := wk.Tasks.CreateListOp(ph, alice, "todo", false, false, "dev", ""); err != nil {
			t.Fatal(err)
		}
	})
	var got []listChoice
	if err := json.Unmarshal([]byte(web(wk).listChoicesJSON(alice, wk.Tasks.TaskLists(alice))), &got); err != nil {
		t.Fatal(err)
	}
	want := map[string]listChoice{
		"todo":     {Ref: "todo", Name: "todo", Space: "main", SpaceTitle: wk.Access.SpaceTitle(wk.Access.OwnerPlace(taskmodel.SharedOwner()))},
		"dev/todo": {Ref: "dev/todo", Name: "todo", Space: "dev", SpaceTitle: wk.Access.SpaceTitle(wk.Access.OwnerPlace(taskmodel.SpaceOwner("dev")))},
	}
	n := 0
	for _, c := range got {
		w, ok := want[c.Ref]
		if !ok {
			continue
		}
		n++
		if c.Name != w.Name || c.Space != w.Space || c.SpaceTitle != w.SpaceTitle || c.SpaceTitle == "" {
			t.Errorf("%q: %+v, want %+v", c.Ref, c, w)
		}
	}
	if n != 2 {
		t.Errorf("choices %+v, want both todos", got)
	}
	var task *access.Task
	wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
		task = wikitest.NewTask(ph, t, wk, "alice", "In dev", false, "list", "dev/todo")
	})
	b, err := json.Marshal(wk.Tasks.APITasks([]*access.Task{task})[0])
	if err != nil {
		t.Fatal(err)
	}
	var js struct{ List string }
	if json.Unmarshal(b, &js); js.List != "dev/todo" {
		t.Errorf("the task's list %q, want dev/todo: %s", js.List, b)
	}
	if task.List != "todo" {
		t.Errorf("its file's list %q, want the name", task.List)
	}
}
