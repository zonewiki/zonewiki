package web

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/shared"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/tasksyntax"
	"zonewiki/internal/wiki"
)

// appViewMarks: which view the task app in h is, by the marks tasks.js goes
// by: what it shows (list=, mine, updates, headless; "every task" when
// nothing says less), where its settings go, and what it offers.
func appViewMarks(h string) string {
	if at := strings.Index(h, `<div class="tasks-no-list"`); at >= 0 {
		said, _, _ := strings.Cut(h[at:], "</p>")
		_, said, _ = strings.Cut(said, "<p>")
		if strings.Contains(h, "/tasks/new-list\"><input type=\"hidden\" name=\"name\"") {
			said += " [create]"
		}
		return said
	}
	at := strings.Index(h, `<div class="tasks-app"`)
	if at < 0 {
		return "no app"
	}
	h = h[at:]
	var marks []string
	list, _ := tabsViewAttr(h, "data-init-list")
	if list != "" {
		marks = append(marks, "list="+list)
	}
	for _, m := range [][2]string{{"data-init-mine", "mine"}, {"data-init-updates", "updates"}, {"data-headless", "headless"}} {
		if _, ok := tabsViewAttr(h, m[0]); ok {
			marks = append(marks, m[1])
		}
	}
	if len(marks) == 0 {
		marks = append(marks, "every task")
	}
	for _, m := range [][2]string{{"data-home", "home"}, {"data-settings-embed", "set:embed"}, {"data-settings-all", "set:all"}, {"data-settings-mine", "set:mine"},
		{"data-settings-inbox", "set:inbox"}, {"data-settings-list", "set:list"}, {"data-writes", "writes"}, {"data-new-list", "new:general"}} {
		if _, ok := tabsViewAttr(h, m[0]); ok {
			marks = append(marks, m[1])
		}
	}
	if strings.Contains(h, `class="btn tasks-more-btn"`) {
		marks = append(marks, "menu")
	}
	if whose, ok := tabsViewAttr(h, "data-tabs-whose"); ok {
		marks = append(marks, "tabs:"+strings.ReplaceAll(whose, " ", "+"))
	}
	return strings.Join(marks, " ")
}

// appViewDrawn: the task app with params as rq's user's page of its own
// (/tasks) draws it.
func appViewDrawn(sv *Server, rq *shared.Req, params wiki.TasksParams) string {
	return sv.buildTasksEmbed(rq, sv.appViewOf(rq, params, "", ""), "")
}

// Each kind of view as an embed on a page, in a preview of the page and in
// sharing mode: which tasks it says it shows, where its settings go and
// what it offers. A list the reader may not open and one that isn't there
// read alike, and are never every task.
func TestEachViewOfAnEmbed(t *testing.T) {
	t.Parallel()
	_, sv := listTabsViewSetup(t)
	const page = "main/notes"
	for _, c := range []struct{ who, embed, onPage, preview, sharing string }{
		{"alice", "", "every task set:embed writes new:general menu tabs:own", "every task tabs:own", "every task tabs:own"},
		{"bob", "", "every task set:embed writes new:general menu tabs:own+shared", "every task tabs:own+shared", "every task tabs:own+shared"},
		{"carol", "", "every task menu", "every task", "every task"},
		{"alice", "tag=work", "every task set:embed writes new:general menu tabs:own", "every task tabs:own", "every task tabs:own"},
		{"bob", "tag=work", "every task set:embed writes new:general menu tabs:own+shared", "every task tabs:own+shared", "every task tabs:own+shared"},
		{"carol", "tag=work", "every task menu", "every task", "every task"},
		{"alice", "list=all", "every task set:embed writes new:general menu tabs:own", "every task tabs:own", "every task tabs:own"},
		{"bob", "list=all", "every task set:embed writes new:general menu tabs:own+shared", "every task tabs:own+shared", "every task tabs:own+shared"},
		{"carol", "list=all", "every task menu", "every task", "every task"},
		{"alice", "list=mine", "mine home set:embed writes menu tabs:mine", "mine home tabs:mine", "mine home tabs:mine"},
		{"bob", "list=mine", "mine home set:embed writes menu tabs:mine", "mine home tabs:mine", "mine home tabs:mine"},
		{"carol", "list=mine", "every task menu", "every task", "every task"},
		{"alice", "list=inbox view=Gone", "list=inbox home set:embed writes menu tabs:inbox", "list=inbox home tabs:inbox", "list=inbox home tabs:inbox"},
		{"bob", "list=inbox view=Gone", "list=inbox home set:embed writes menu tabs:inbox", "list=inbox home tabs:inbox", "list=inbox home tabs:inbox"},
		{"carol", "list=inbox view=Gone", "list=inbox home menu", "list=inbox home", "list=inbox home"},
		{"alice", "list=none", "list=inbox home set:embed writes menu tabs:inbox", "list=inbox home tabs:inbox", "list=inbox home tabs:inbox"},
		{"bob", "list=none", "list=inbox home set:embed writes menu tabs:inbox", "list=inbox home tabs:inbox", "list=inbox home tabs:inbox"},
		{"carol", "list=none", "list=inbox home menu", "list=inbox home", "list=inbox home"},
		{"alice", "list=team", "list=team set:embed writes menu tabs:own", "list=team tabs:own", "list=team tabs:own"},
		{"bob", "list=team", "list=team set:embed set:list writes menu tabs:own+shared", "list=team set:list writes menu tabs:own+shared", "list=team tabs:own+shared"},
		{"carol", "list=team", "list=team menu", "list=team", "list=team"},
		{"alice", "list=team assignee=bob view=open", "list=team set:embed writes menu tabs:own", "list=team tabs:own", "list=team tabs:own"},
		{"bob", "list=team assignee=bob view=open", "list=team set:embed set:list writes menu tabs:own+shared", "list=team set:list writes menu tabs:own+shared", "list=team tabs:own+shared"},
		{"carol", "list=team assignee=bob view=open", "list=team menu", "list=team", "list=team"},
		{"alice", "list=private/journal", "list=private/journal set:embed set:list writes menu tabs:shared", "list=private/journal set:list writes menu tabs:shared", "list=private/journal tabs:shared"},
		{"bob", "list=private/journal", "There is no list <code>#private/journal</code>. [create]", "There is no list <code>#private/journal</code>. [create]", "There is no list <code>#private/journal</code>. A task list is made on the Tasks page (New list…)."},
		{"carol", "list=private/journal", "There is no list <code>#private/journal</code>. A task list is made on the Tasks page (New list…).", "There is no list <code>#private/journal</code>. A task list is made on the Tasks page (New list…).", "There is no list <code>#private/journal</code>. A task list is made on the Tasks page (New list…)."},
		{"alice", "list=nosuch", "There is no list <code>#nosuch</code>. [create]", "There is no list <code>#nosuch</code>. [create]", "There is no list <code>#nosuch</code>. A task list is made on the Tasks page (New list…)."},
		{"bob", "list=nosuch", "There is no list <code>#nosuch</code>. [create]", "There is no list <code>#nosuch</code>. [create]", "There is no list <code>#nosuch</code>. A task list is made on the Tasks page (New list…)."},
		{"carol", "list=nosuch", "There is no list <code>#nosuch</code>. A task list is made on the Tasks page (New list…).", "There is no list <code>#nosuch</code>. A task list is made on the Tasks page (New list…).", "There is no list <code>#nosuch</code>. A task list is made on the Tasks page (New list…)."},
		{"alice", "updates=1", "every task set:embed writes new:general menu tabs:own", "every task tabs:own", "every task tabs:own"},
		{"bob", "updates=1", "every task set:embed writes new:general menu tabs:own+shared", "every task tabs:own+shared", "every task tabs:own+shared"},
		{"carol", "updates=1", "every task menu", "every task", "every task"},
	} {
		for _, at := range []struct {
			name, want        string
			settings, sharing bool
		}{{"on the page", c.onPage, true, false}, {"in a preview", c.preview, false, false}, {"in sharing mode", c.sharing, true, true}} {
			_, embeds := sv.processTasksEmbeds(&shared.Req{User: access.AsUser(c.who), Sharing: at.sharing}, "[[tasks: "+c.embed+"]]", page, at.settings)
			if got := appViewMarks(embeds[0].html); got != at.want {
				t.Errorf("%s, %q %s: %q, want %q", c.who, c.embed, at.name, got, at.want)
			}
		}
	}
}

// Each kind of view on its own page: /tasks, /updates and the hidden app.
// New list… has spaces to offer a user, and nothing a visitor.
func TestEachViewOfTheTasksPage(t *testing.T) {
	t.Parallel()
	wk, sv := listTabsViewSetup(t)
	gitDoorSpaceFile(t, wk, "dev", "title = Dev\nmembers = bob:owns, alice:reads\n")
	storetest.StartStores(t, wk.Store, wk.Store.Settings()) // the file taken up
	wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
		if _, err := wk.Tasks.CreateListOp(ph, access.AsUser("bob"), "work", false, false, "dev", ""); err != nil {
			t.Fatal(err)
		}
	})
	for _, c := range []struct{ who, path, want, sharing string }{
		{"alice", "/tasks", "every task writes menu tabs:own", "every task tabs:own"},
		{"bob", "/tasks", "every task set:all writes menu tabs:own+shared", "every task tabs:own+shared"},
		{"carol", "/tasks", "every task menu", "every task"},
		{"alice", "/tasks?list=all", "every task writes menu tabs:own", "every task tabs:own"},
		{"bob", "/tasks?list=all", "every task set:all writes menu tabs:own+shared", "every task tabs:own+shared"},
		{"carol", "/tasks?list=all", "every task menu", "every task"},
		{"alice", "/tasks?list=mine", "mine home set:mine writes menu tabs:mine", "mine home tabs:mine"},
		{"bob", "/tasks?list=mine", "mine home set:mine writes menu tabs:mine", "mine home tabs:mine"},
		{"carol", "/tasks?list=mine", "Found /tasks: no app", "Found /tasks: no app"},
		{"alice", "/tasks?list=inbox", "list=inbox home set:inbox writes menu tabs:inbox", "Not Found : There is no list <code>#inbox</code>. A task list is made on the Tasks page (New list…)."},
		{"bob", "/tasks?list=inbox", "list=inbox home set:inbox writes menu tabs:inbox", "Not Found : There is no list <code>#inbox</code>. A task list is made on the Tasks page (New list…)."},
		{"carol", "/tasks?list=inbox", "Not Found : There is no list <code>#inbox</code>. A task list is made on the Tasks page (New list…).", "Not Found : There is no list <code>#inbox</code>. A task list is made on the Tasks page (New list…)."},
		{"alice", "/tasks?list=team", "list=team writes menu tabs:own", "list=team tabs:own"},
		{"bob", "/tasks?list=team", "list=team set:list writes menu tabs:own+shared", "list=team tabs:own+shared"},
		{"carol", "/tasks?list=team", "list=team menu", "list=team"},
		{"alice", "/tasks?list=dev/work", "list=dev/work menu tabs:own", "list=dev/work tabs:own"}, // she only reads dev: no Import…
		{"bob", "/tasks?list=dev/work", "list=dev/work set:list writes menu tabs:own+shared", "list=dev/work tabs:own+shared"},
		{"alice", "/tasks?list=private/journal", "list=private/journal set:list writes menu tabs:shared", "list=private/journal tabs:shared"},
		{"bob", "/tasks?list=private/journal", "Not Found : There is no list <code>#private/journal</code>. [create]", "Not Found : There is no list <code>#private/journal</code>. A task list is made on the Tasks page (New list…)."},
		{"carol", "/tasks?list=private/journal", "Not Found : There is no list <code>#private/journal</code>. A task list is made on the Tasks page (New list…).", "Not Found : There is no list <code>#private/journal</code>. A task list is made on the Tasks page (New list…)."},
		{"alice", "/tasks?list=nosuch", "Not Found : There is no list <code>#nosuch</code>. [create]", "Not Found : There is no list <code>#nosuch</code>. A task list is made on the Tasks page (New list…)."},
		{"bob", "/tasks?list=nosuch", "Not Found : There is no list <code>#nosuch</code>. [create]", "Not Found : There is no list <code>#nosuch</code>. A task list is made on the Tasks page (New list…)."},
		{"carol", "/tasks?list=nosuch", "Not Found : There is no list <code>#nosuch</code>. A task list is made on the Tasks page (New list…).", "Not Found : There is no list <code>#nosuch</code>. A task list is made on the Tasks page (New list…)."},
		{"alice", "/updates", "updates writes", "Found /: no app"},
		{"bob", "/updates", "updates writes", "Found /: no app"},
		{"carol", "/updates", "updates", "Found /: no app"},
		{"alice", "/api/tasks/headless", "headless", "headless"},
		{"bob", "/api/tasks/headless", "headless", "headless"},
		{"carol", "/api/tasks/headless", "headless", "headless"},
	} {
		for _, at := range []struct{ cookie, want string }{{"", c.want}, {"zone-sharing=1", c.sharing}} {
			r := withUser(httptest.NewRequest("GET", c.path, nil), c.who)
			r.Header.Set("Cookie", at.cookie)
			route := sv.tasksPage
			switch {
			case strings.HasPrefix(c.path, "/updates"):
				route = sv.updatesPage
			case strings.HasPrefix(c.path, "/api/"):
				route = sv.apiHeadless
			}
			w := httptest.NewRecorder()
			route(w, r)
			got := appViewMarks(w.Body.String())
			if w.Code != http.StatusOK {
				got = strings.TrimSpace(http.StatusText(w.Code) + " " + w.Header().Get("Location") + ": " + got)
			}
			if got != at.want {
				t.Errorf("%s, %s (%s): %q, want %q", c.who, c.path, at.cookie, got, at.want)
			}
		}
	}
	for who, want := range map[string]bool{"alice": true, store.Visitor: false} {
		h := appViewDrawn(sv, &shared.Req{User: access.AsUser(who)}, tasksyntax.ParseTasksParams(""))
		if got := strings.Contains(h, "data-list-places"); got != want {
			t.Errorf("%s: New list… has its spaces: %v, want %v", who, got, want)
		}
	}
}

// A list the reader doesn't see is never drawn as every task, whoever asks
// for the app: it is the line that there is none.
func TestAViewOfNoListIsNeverEveryTask(t *testing.T) {
	t.Parallel()
	_, sv := listTabsViewSetup(t)
	for _, c := range []struct{ who, params, want string }{
		{"bob", "list=private/journal", "There is no list <code>#private/journal</code>. [create]"},
		{"carol", "list=nosuch", "There is no list <code>#nosuch</code>. A task list is made on the Tasks page (New list…)."},
	} {
		if got := appViewMarks(appViewDrawn(sv, &shared.Req{User: access.AsUser(c.who)}, tasksyntax.ParseTasksParams(c.params))); got != c.want {
			t.Errorf("%s, %s: %q, want %q", c.who, c.params, got, c.want)
		}
	}
}
