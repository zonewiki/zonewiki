package mcp

import (
	"net/url"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/wiki/wikitest"
)

// The tools show who sees a task's id in two spaces each copy's space with it,
// and take that name, its link too, for that copy; the other stays as it was. A
// page read lists each of the two that link to it by that name.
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
				main = x.Title + " " + strings.Join(x.Tags, " ") + map[bool]string{true: " placed"}[x.SortOrder != nil]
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
		{`{"id": "` + short + `@~/alice/home", "position": "top"}`, "One new", "Three here"},
		{`{"id": "` + short + `@main", "title": "[home](/page/main/index)"}`, "[home](/page/main/index) new", "Three here"},
		{`{"id": "` + short + `@~/alice/home", "title": "[home](/page/main/index)"}`, "[home](/page/main/index) new", "[home](/page/main/index) here"},
	} {
		if _, err := tl.updateTaskTool(underLockObj(t, c.args), "", alice); err != nil {
			t.Errorf("%s: %v", c.args, err)
		}
		if main, own := titles(); main != c.main || own != c.own {
			t.Errorf("%s: %q and %q, want %q and %q", c.args, main, own, c.main, c.own)
		}
	}
	linked := tl.mcpLinkedTasks("main/index", "# Home\n", "", alice)
	for _, space := range []string{"main", "~/alice/home"} {
		if !strings.Contains(linked, "id: "+short+"@"+space+")") || !strings.Contains(linked, "task="+url.QueryEscape(task.ID+"@"+space)+"&") {
			t.Errorf("read_page's linked tasks: %s", linked)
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

// Of two copies of one id the tools' answers take the one meant: the next
// occurrence is the copy's that was done, search_tasks' updated lists only the
// one with news, and a page that shows one inline still lists the other.
func TestTheToolsAnswersTakeTheCopyMeant(t *testing.T) {
	wk, tl, task := underLockTask(t, `{"title": "Own [home](/page/main/index)", "due_date": "2026-01-05", "rec_type": "daily"}`)
	alice, short := access.AsUser("alice"), shortID(task.ID)
	copied := `[{"id":"` + task.ID + `","title":"Shared [home](/page/main/index)","created_by":"alice","created_at":"2026-01-01T00:00:00Z","due_date":"2026-01-05",
		"recurrence":{"type":"daily","interval":1},"comments":[{"id":"c1","at":"` + time.Now().Format("2006-01-02T15:04") + `","by":"bob","text":"Hi"}]}]`
	wikitest.ByHand(t, wk, "main/_tasks/tasks.json", &copied)
	news, err := tl.searchTasks(underLockObj(t, `{"status": "updated"}`), "", alice)
	if err != nil || !strings.Contains(news, "id: "+short+"@main\n") || strings.Contains(news, "@~/alice/home") {
		t.Errorf("updated: %v\n%s\nwant main's copy alone", err, news)
	}
	linked := tl.mcpLinkedTasks("main/index", "# Home\n\n[[task:"+short+"]]\n", "", alice)
	if strings.Contains(linked, "@main") == strings.Contains(linked, "@~/alice/home") {
		t.Errorf("linked beside one shown inline: %q, want the other copy alone", linked)
	}
	for _, c := range []struct{ space, title string }{{"main", "Shared "}, {"~/alice/home", "Own "}} {
		said, err := tl.updateTaskTool(underLockObj(t, `{"id": "`+short+`@`+c.space+`", "status": "done"}`), "", alice)
		_, next, ok := strings.Cut(said, "Next occurrence:")
		if err != nil || !ok || !strings.Contains(next, c.title) {
			t.Errorf("%s done: %v\n%s\nwant its own next one", c.space, err, said)
		}
	}
}

// While a file of alice's can't be read each task is shown with its space, and
// a file for it is still taken: nobody knows of another task of its id.
func TestTheToolsGoOnBesideAnUnreadArchive(t *testing.T) {
	wk, tl, task := underLockTask(t, `{"title": "Report"}`)
	alice, name := access.AsUser("alice"), shortID(task.ID)+"@~/alice/home"
	broken := "not json"
	wikitest.ByHand(t, wk, "main/_tasks/closed-2020-01.json", &broken)
	for what, tool := range map[string]func() (string, error){
		"search_tasks": func() (string, error) { return tl.searchTasks(underLockObj(t, `{}`), "", alice) },
		"update_task": func() (string, error) {
			return tl.updateTaskTool(underLockObj(t, `{"id": "`+shortID(task.ID)+`", "title": "New"}`), "", alice)
		},
		"create_task": func() (string, error) { return tl.createTaskTool(underLockObj(t, `{"title": "Made"}`), "", alice) },
	} {
		if said, err := tool(); err != nil || !strings.Contains(said, "@~/alice/home\n") {
			t.Errorf("%s: %v\n%s", what, err, said)
		}
	}
	if id, isTask, err := tl.uploadTaskRef(alice, name); err != nil || !isTask || id != task.ID {
		t.Errorf("a file for %s goes to %q: %v", name, id, err)
	}
}
