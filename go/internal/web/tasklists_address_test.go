package web

import (
	"encoding/json"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/place"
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

// Each list the task app offers says, under SpaceStores, the space its
// tasks' texts resolve their links from (Store, as a task's "space"), so
// a new or moved task's text completes from there (completion.js
// taskTextPage): the main space's list main, dev's dev, alice's own her
// personal space, a private space's its own; under OneStore none, the
// choices' JSON as before.
func TestListChoicesSayTheirStore(t *testing.T) {
	for _, l := range []place.StoreLayout{place.OneStore, place.SpaceStores} {
		d := linksDoorsWiki(t, l, nil)
		alice := access.AsUser("alice")
		d.wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
			wikitest.MustList(ph, t, d.wk, "alice", "todo", false)
			wikitest.MustList(ph, t, d.wk, "alice", "jot", true)
			if _, err := d.wk.Tasks.CreateListOp(ph, alice, "todo", false, false, "dev", ""); err != nil {
				t.Fatal(err)
			}
		})
		js := web(d.wk).listChoicesJSON(alice, d.wk.Tasks.TaskLists(alice))
		var got []listChoice
		if err := json.Unmarshal([]byte(js), &got); err != nil {
			t.Fatal(err)
		}
		want := map[string]string{"todo": "main", "dev/todo": "dev", "private/jot": "~/alice/home"}
		n := 0
		for _, c := range got {
			w, ok := want[c.Ref]
			if !ok {
				continue
			}
			n++
			if l == place.OneStore {
				w = ""
			}
			if c.Store != w {
				t.Errorf("%v %q: store %q, want %q", l, c.Ref, c.Store, w)
			}
		}
		if n != len(want) {
			t.Errorf("%v: choices %s, want %v", l, js, want)
		}
		if l == place.OneStore && strings.Contains(js, `"store"`) {
			t.Errorf("OneStore choices name a store: %s", js)
		}
	}
	if got := listStore(place.SpaceStores, taskmodel.PrivateSpaceOwner("alice", "journal")); got != "~/alice/journal" {
		t.Errorf("a private space's list: store %q", got)
	}
	if got := listStore(place.OneStore, taskmodel.PrivateSpaceOwner("alice", "journal")); got != "" {
		t.Errorf("OneStore: store %q", got)
	}
}
