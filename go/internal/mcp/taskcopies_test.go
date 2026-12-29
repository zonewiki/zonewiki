package mcp

import (
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/wiki/wikitest"
)

// The tools show who sees a task's id in two spaces each copy's space with it,
// and take that name, its link too, for that copy; the other stays as it was.
func TestTheToolsTakeTheCopyTheyName(t *testing.T) {
	wk, tl, task := underLockTask(t, `{"title": "Report", "tags": ["here"]}`)
	alice, short := access.AsUser("alice"), shortID(task.ID)
	copied := `[{"id":"` + task.ID + `","title":"Copy","created_by":"alice","created_at":"2026-01-01T00:00:00Z"}]`
	wikitest.ByHand(t, wk, "main/_tasks/tasks.json", &copied)
	shown, err := tl.searchTasks(underLockObj(t, `{}`), "", alice)
	if err != nil || !strings.Contains(shown, "id: "+short+"@main\n") || !strings.Contains(shown, "id: "+short+"@~/alice/home\n") {
		t.Fatalf("search_tasks: %v\n%s", err, shown)
	}
	titles := func() (main, own string) {
		for _, x := range wk.Access.TaskFiles.Open(alice) {
			if x.Owner.Shared() {
				main = x.Title + " " + strings.Join(x.Tags, " ")
			} else {
				own = x.Title + " " + strings.Join(x.Tags, " ")
			}
		}
		return main, own
	}
	for _, c := range []struct{ args, main, own string }{
		{`{"id": "` + short + `@main", "title": "One"}`, "One ", "Report here"},
		{`{"id": "` + short + `@~/alice/home", "title": "Two"}`, "One ", "Two here"},
		{`{"id": "/tasks?task=` + task.ID + `%40~%2Falice%2Fhome&view=open", "title": "Three"}`, "One ", "Three here"},
		{`{"ids": ["` + short + `@main"], "add_tags": ["new"]}`, "One new", "Three here"},
	} {
		if _, err := tl.updateTaskTool(underLockObj(t, c.args), "", alice); err != nil {
			t.Errorf("%s: %v", c.args, err)
		}
		if main, own := titles(); main != c.main || own != c.own {
			t.Errorf("%s: %q and %q, want %q and %q", c.args, main, own, c.main, c.own)
		}
	}
	for _, page := range []string{short + "@~/alice/home", task.ID + "@~/alice/home"} {
		if id, _, err := tl.uploadTaskRef(alice, page); err == nil || !strings.Contains(err.Error(), "nothing was uploaded") {
			t.Errorf("a file for %s goes to %q, %v", page, id, err)
		}
	}
	for _, id := range []string{short + "@nowhere", "ffffffff"} {
		if _, err := tl.updateTaskTool(underLockObj(t, `{"id": "`+id+`", "title": "X"}`), "", alice); err == nil || !strings.HasPrefix(err.Error(), `No task with id "`+id+`"`) {
			t.Errorf("%s: %v", id, err)
		}
	}
}
